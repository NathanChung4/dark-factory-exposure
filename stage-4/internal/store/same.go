package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
)

// sameValue reports whether two valid JSON texts hold the same value: the same
// members under the very same names, whatever their order, spacing and escapes.
// A text that gives a name twice in one object holds no value.
func sameValue(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true // as exported, with no need to take both apart
	}
	x, errA := value(a)
	y, errB := value(b)
	return errA == nil && errB == nil && reflect.DeepEqual(x, y)
}

var errNameTwice = errors.New("store: a member name is given twice")

// value reads a JSON text into maps, slices, strings, numbers as written,
// booleans and nils.
func value(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return next(decoder)
}

func next(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := map[string]any{}
		for decoder.More() {
			name, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key := name.(string) // the decoder allows nothing else here
			if _, twice := object[key]; twice {
				return nil, errNameTwice
			}
			if object[key], err = next(decoder); err != nil {
				return nil, err
			}
		}
		_, err = decoder.Token() // the closing brace
		return object, err
	case json.Delim('['):
		list := []any{}
		for decoder.More() {
			item, err := next(decoder)
			if err != nil {
				return nil, err
			}
			list = append(list, item)
		}
		_, err = decoder.Token() // the closing bracket
		return list, err
	}
	return token, nil
}
