// Copyright Envoy AI Gateway Authors
// SPDX-License-Identifier: Apache-2.0
// The full text of the Apache license is available in the LICENSE file at
// the root of the repo.

package extproc

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/envoyproxy/ai-gateway/internal/filterapi"
	"github.com/envoyproxy/ai-gateway/internal/internalapi"
	"github.com/envoyproxy/ai-gateway/internal/json"
)

const bedrockToolSchemaMaxLength = 1_000_000

var bedrockMantleHost = regexp.MustCompile(`^bedrock-mantle\.[a-z0-9-]+\.api\.aws$`)

func isBedrockOpenAIBackend(schema filterapi.APISchemaName, host string) bool {
	return schema == filterapi.APISchemaAWSOpenAI || schema == filterapi.APISchemaOpenAI &&
		(internalapi.AWSBedrockRegionFromHost(host) != "" || bedrockMantleHost.MatchString(host))
}

// normalizeBedrockToolSchemas returns nil when the request needs no changes.
func normalizeBedrockToolSchemas(body []byte, path string) ([]byte, error) {
	var functionPath string
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		functionPath = "function."
	case strings.HasSuffix(path, "/responses"):
	default:
		return nil, nil
	}
	tools := gjson.GetBytes(body, "tools")
	if !tools.IsArray() {
		return nil, nil
	}
	parameterPath := functionPath + "parameters"
	updatedTools := tools.Raw
	for i, tool := range tools.Array() {
		if tool.Get("type").String() != "function" || tool.Get(functionPath+"strict").Type == gjson.True {
			continue
		}
		parameters := tool.Get(parameterPath)
		if !parameters.IsObject() {
			continue
		}
		var schema map[string]any
		decoder := json.NewDecoder(strings.NewReader(parameters.Raw))
		decoder.UseNumber()
		if err := decoder.Decode(&schema); err != nil {
			return nil, err
		}
		if !stripBedrockMaxLength(schema) {
			continue
		}
		normalized, err := json.MarshalSorted(schema)
		if err != nil {
			return nil, err
		}
		updatedTools, err = sjson.SetRaw(updatedTools, strconv.Itoa(i)+"."+parameterPath, string(normalized))
		if err != nil {
			return nil, err
		}
	}
	if updatedTools == tools.Raw {
		return nil, nil
	}
	return sjson.SetRawBytes(body, "tools", []byte(updatedTools))
}

func stripBedrockMaxLength(node any) (changed bool) {
	switch value := node.(type) {
	case map[string]any:
		if bound, ok := value["maxLength"].(json.Number); ok {
			length, _ := bound.Float64()
			if length > bedrockToolSchemaMaxLength {
				delete(value, "maxLength")
				changed = true
			}
		}
		for key, child := range value {
			switch key {
			case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies":
				children, _ := child.(map[string]any)
				for _, schema := range children {
					changed = stripBedrockMaxLength(schema) || changed
				}
			case "items", "prefixItems", "additionalItems", "additionalProperties", "unevaluatedItems", "unevaluatedProperties",
				"contains", "propertyNames", "contentSchema", "allOf", "anyOf", "oneOf", "not", "if", "then", "else":
				changed = stripBedrockMaxLength(child) || changed
			}
		}
	case []any:
		for _, child := range value {
			changed = stripBedrockMaxLength(child) || changed
		}
	}
	return changed
}
