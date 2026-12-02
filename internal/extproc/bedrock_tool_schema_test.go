// Copyright Envoy AI Gateway Authors
// SPDX-License-Identifier: Apache-2.0
// The full text of the Apache license is available in the LICENSE file at
// the root of the repo.

package extproc

import (
	"context"
	"log/slog"
	"testing"

	extprocv3 "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/envoyproxy/ai-gateway/internal/endpointspec"
	"github.com/envoyproxy/ai-gateway/internal/filterapi"
	"github.com/envoyproxy/ai-gateway/internal/internalapi"
	"github.com/envoyproxy/ai-gateway/internal/tracing/tracingapi"
)

func TestNormalizeBedrockToolSchemas(t *testing.T) {
	body := []byte(`{
  "input": { "maxLength": 14000000 },
  "text": {"format":{"schema":{"maxLength":14000000}}},
  "tools": [
    {"type":"function","name":"upload","parameters":{
      "type":"object",
      "properties":{
        "content":{"anyOf":[{"type":"string","maxLength":14000000},{"type":"null"}]},
        "maxLength":{"type":"string","maxLength":1000000},
        "refs":{"type":"array","prefixItems":[{"maxLength":1000001},{"maxLength":999999}]}
      },
      "$defs":{"upload":{"maxLength":5592408}},
      "default":{"maxLength":14000000,"id":9007199254740993},
      "examples":[{"maxLength":14000000}]
    }},
    {"type":"function","name":"strict_upload","strict":true,"parameters":{"maxLength":5592408}},
    {"type":"custom","parameters":{"maxLength":5592408}}
  ]
}`)
	normalized, err := normalizeBedrockToolSchemas(body, "/openai/v1/responses")
	require.NoError(t, err)
	require.NotNil(t, normalized)
	require.Contains(t, string(normalized), `"input": { "maxLength": 14000000 }`)
	require.Contains(t, string(normalized), `"text": {"format":{"schema":{"maxLength":14000000}}}`)
	require.Equal(t, gjson.GetBytes(body, "tools.1").Raw, gjson.GetBytes(normalized, "tools.1").Raw)
	require.JSONEq(t, `[
    {"type":"function","name":"upload","parameters":{
      "type":"object",
      "properties":{
        "content":{"anyOf":[{"type":"string"},{"type":"null"}]},
        "maxLength":{"type":"string","maxLength":1000000},
        "refs":{"type":"array","prefixItems":[{},{"maxLength":999999}]}
      },
      "$defs":{"upload":{}},
      "default":{"maxLength":14000000,"id":9007199254740993},
      "examples":[{"maxLength":14000000}]
    }},
    {"type":"function","name":"strict_upload","strict":true,"parameters":{"maxLength":5592408}},
    {"type":"custom","parameters":{"maxLength":5592408}}
  ]`, gjson.GetBytes(normalized, "tools").Raw)
	require.Contains(t, string(normalized), `9007199254740993`)

	unchanged, err := normalizeBedrockToolSchemas(normalized, "/openai/v1/responses")
	require.NoError(t, err)
	require.Nil(t, unchanged)
}

type recordingBedrockAuth struct {
	body []byte
}

func (a *recordingBedrockAuth) Do(_ context.Context, _ map[string]string, body []byte) ([]internalapi.Header, error) {
	a.body = body
	return nil, nil
}

func TestBedrockToolSchemasBeforeBackendAuth(t *testing.T) {
	const parameters = `{"type":"object","properties":{"text":{"type":"string","maxLength":1000001}}}`
	const chat = `{"model":"example","service_tier":"priority","messages":[{"role":"user","content":"Hi"}],"tools":[{"type":"function","function":{"name":"echo","parameters":` + parameters + `}}]}`
	const messages = `{"model":"example","max_tokens":100,"messages":[{"role":"user","content":"Hi"}],"tools":[{"name":"echo","input_schema":` + parameters + `}]}`
	const responses = `{"model":"example","input":"Hi","tools":[{"type":"function","name":"echo","strict":false,"parameters":` + parameters + `}]}`
	chatFactory := NewFactory(&mockMetricsFactory{}, tracingapi.NoopChatCompletionTracer{}, endpointspec.ChatCompletionsEndpointSpec{})
	for _, tc := range []struct {
		name, host, path, body, toolPath string
		factory                          ProcessorFactory
		schema                           filterapi.APISchemaName
		wantOversizedBound               bool
	}{
		{name: "Runtime Chat Completions", host: "bedrock-runtime.us-east-1.amazonaws.com", path: "/v1/chat/completions", body: chat, toolPath: "tools.0.function.parameters", factory: chatFactory},
		{name: "Runtime explicit schema without host metadata", path: "/v1/chat/completions", body: chat, toolPath: "tools.0.function.parameters", factory: chatFactory, schema: filterapi.APISchemaAWSOpenAI},
		{name: "Runtime translated Messages", host: "bedrock-runtime.us-east-1.amazonaws.com", path: "/v1/messages", body: messages, toolPath: "tools.0.function.parameters", factory: NewFactory(&mockMetricsFactory{}, tracingapi.NoopMessageTracer{}, endpointspec.MessagesEndpointSpec{})},
		{name: "Mantle Responses", host: "bedrock-mantle.us-east-1.api.aws", path: "/v1/responses", body: responses, toolPath: "tools.0.parameters", factory: NewFactory(&mockMetricsFactory{}, tracingapi.NoopResponsesTracer{}, endpointspec.ResponsesEndpointSpec{})},
		{name: "unrelated OpenAI backend", host: "example.com", path: "/v1/chat/completions", body: chat, toolPath: "tools.0.function.parameters", factory: chatFactory, wantOversizedBound: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &filterapi.RuntimeConfig{}
			headers := map[string]string{":path": tc.path, ":method": "POST", "content-type": "application/json"}
			router, err := tc.factory(cfg, headers, slog.Default(), false, false)
			require.NoError(t, err)
			resp, err := router.ProcessRequestBody(t.Context(), &extprocv3.HttpBody{Body: []byte(tc.body), EndOfStream: true})
			require.NoError(t, err)
			require.Nil(t, resp.GetImmediateResponse())

			upstreamHeaders := map[string]string{":path": tc.path, ":method": "POST", internalapi.UpstreamHostHeader: tc.host}
			upstream, err := tc.factory(cfg, upstreamHeaders, slog.Default(), true, false)
			require.NoError(t, err)
			auth := &recordingBedrockAuth{}
			schema := tc.schema
			if schema == "" {
				schema = filterapi.APISchemaOpenAI
			}
			backend := &filterapi.RuntimeBackend{Handler: auth, Backend: &filterapi.Backend{
				Name:              "upstream",
				Schema:            filterapi.VersionedAPISchema{Name: schema, Prefix: "/openai/v1"},
				ModelNameOverride: "upstream-model",
				BodyMutation:      &filterapi.HTTPBodyMutation{Remove: []string{"service_tier"}},
			}}
			require.NoError(t, upstream.SetBackend(t.Context(), backend, "route", router))
			resp, err = upstream.ProcessRequestHeaders(t.Context(), nil)
			require.NoError(t, err)
			out := resp.GetRequestHeaders().GetResponse().GetBodyMutation().GetBody()
			require.Equal(t, out, auth.body)
			require.Equal(t, "upstream-model", gjson.GetBytes(out, "model").String())
			require.False(t, gjson.GetBytes(out, "service_tier").Exists())
			require.Equal(t, "string", gjson.GetBytes(out, tc.toolPath+".properties.text.type").String())
			require.Equal(t, tc.wantOversizedBound, gjson.GetBytes(out, tc.toolPath+".properties.text.maxLength").Exists())
		})
	}
}
