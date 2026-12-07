// Copyright Envoy AI Gateway Authors
// SPDX-License-Identifier: Apache-2.0
// The full text of the Apache license is available in the LICENSE file at
// the root of the repo.

package extproc

import (
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func omitAdaptiveBedrockThinking(body []byte, path string) ([]byte, error) {
	path, _, _ = strings.Cut(path, "?")
	if !strings.HasSuffix(path, "/chat/completions") || gjson.GetBytes(body, "thinking.type").String() != "adaptive" {
		return nil, nil
	}
	// Let the backend use its default. Bare enabled thinking has no token budget
	// and newer Claude models reject enabled even with a budget.
	// https://docs.aws.amazon.com/bedrock/latest/userguide/claude-messages-adaptive-thinking.html
	return sjson.DeleteBytes(body, "thinking")
}
