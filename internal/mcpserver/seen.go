// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// seen is a fresh copy of answer with every string in it as sanitize.AsSeen
// leaves it, so no text another person wrote reaches the model in characters
// the person reading it never saw. It works on the answer as the client will
// read it, its JSON, so every string the client is sent is covered, in a map
// or a field added to a shape next year among them, without anyone
// remembering to; and since it builds a copy, an answer a seam holds on to is
// never rewritten under it. Numbers are kept exactly as written. An answer
// that does not encode is a tool written wrongly, said as the steps' errors.
func seen[T any](answer T) (T, error) {
	encoded, encodeErr := json.Marshal(answer)

	var tree any

	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	treeErr := decoder.Decode(&tree)

	cleaned, cleanErr := json.Marshal(asSeen(tree))

	var fresh T

	freshErr := json.Unmarshal(cleaned, &fresh)

	return fresh, errors.Join(encodeErr, treeErr, cleanErr, freshErr)
}

// asSeen is value, decoded JSON, with each string in it, its objects' keys
// among them, passed through sanitize.AsSeen.
func asSeen(value any) any {
	switch typed := value.(type) {
	case string:
		return sanitize.AsSeen(typed)
	case []any:
		for index, item := range typed {
			typed[index] = asSeen(item)
		}

		return typed
	case map[string]any:
		cleaned := make(map[string]any, len(typed))
		for key, item := range typed {
			cleaned[sanitize.AsSeen(key)] = asSeen(item)
		}

		return cleaned
	default:
		return value
	}
}
