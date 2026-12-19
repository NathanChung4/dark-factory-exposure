package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

// maxDepth is well beyond the deepest body any endpoint takes.
const maxDepth = 16

var errMalformed = errors.New("malformed JSON")

// parseJSON reads one JSON value, keeping numbers as written. Invalid UTF-8,
// repeated member names and trailing text are malformed.
func parseJSON(data []byte) (any, error) {
	if !utf8.Valid(data) || !json.Valid(data) {
		return nil, errMalformed
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return parseValue(decoder, 0)
}

func parseValue(decoder *json.Decoder, depth int) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, errMalformed
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	if depth >= maxDepth {
		return nil, errMalformed
	}
	var value any
	if delim == '{' {
		members := map[string]any{}
		for decoder.More() {
			name, err := decoder.Token()
			if err != nil {
				return nil, errMalformed
			}
			key, _ := name.(string)
			if _, repeated := members[key]; repeated {
				return nil, errMalformed
			}
			if members[key], err = parseValue(decoder, depth+1); err != nil {
				return nil, err
			}
		}
		value = members
	} else {
		items := []any{}
		for decoder.More() {
			item, err := parseValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		value = items
	}
	if _, err := decoder.Token(); err != nil { // the closing delimiter
		return nil, errMalformed
	}
	return value, nil
}

// fingerprint identifies a request body. Bodies that are equal as JSON values
// share one; a body that does not parse is identified by its bytes.
func fingerprint(data []byte) string {
	kind, form := "raw:", data
	if value, err := parseJSON(data); err == nil {
		// Marshalling sorts member names, which makes the form canonical.
		if canonical, err := json.Marshal(value); err == nil {
			kind, form = "json:", canonical
		}
	}
	sum := sha256.Sum256(form)
	return kind + hex.EncodeToString(sum[:])
}
