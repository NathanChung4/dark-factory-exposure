package store

import "errors"

func decodeDocument([]byte) (*State, replies, error) {
	return nil, replies{}, errors.New("store: import is not supported")
}
