// Copyright Envoy AI Gateway Authors
// SPDX-License-Identifier: Apache-2.0
// The full text of the Apache license is available in the LICENSE file at
// the root of the repo.

package json // nolint: revive

import (
	stdjson "encoding/json" // nolint: depguard
	"testing"

	sonicjson "github.com/bytedance/sonic" // nolint: depguard
)

var (
	config = sonicjson.Config{
		CaseSensitive: true,
	}.Froze()

	// Unmarshal is equivalent to encoding/json.Unmarshal.
	Unmarshal = config.Unmarshal
	// Marshal is equivalent to encoding/json.Marshal.
	Marshal = config.Marshal
	// MarshalSorted is like Marshal but writes map keys in sorted order.
	MarshalSorted = sonicjson.ConfigStd.Marshal
	// NewEncoder is equivalent to encoding/json.NewEncoder.
	NewEncoder = config.NewEncoder
	// NewDecoder is equivalent to encoding/json.NewDecoder.
	NewDecoder = config.NewDecoder
	// MarshalForDeterministicTesting marshals a value to JSON in a deterministic way for testing.
	// The normal sonic configuration does not guarantee deterministic output in terms of field order.
	// It panics if called outside of tests.
	MarshalForDeterministicTesting = func(v interface{}) ([]byte, error) {
		if !testing.Testing() {
			panic("MarshalForDeterministicTesting can only be called from tests")
		}
		return sonicjson.ConfigStd.Marshal(v)
	}
)

type (
	// Number is the type returned by a decoder with UseNumber enabled.
	Number = stdjson.Number
	// RawMessage is equivalent to encoding/json.RawMessage.
	RawMessage = sonicjson.NoCopyRawMessage
	// Marshaler is the function signature of encoding/json.Marshal.
	Marshaler = func(interface{}) ([]byte, error)
)
