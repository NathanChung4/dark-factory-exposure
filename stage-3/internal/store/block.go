package store

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"sync"
)

// A block is some JSON values, one a line, deflated and written in base64, so
// that a JSON string carries it unchanged.

var newline = []byte{'\n'}

var compressors = sync.Pool{New: func() any {
	w, err := flate.NewWriter(nil, flate.BestSpeed)
	if err != nil {
		panic(err) // only for a level that flate does not have
	}
	return w
}}

// pack makes a block of values that have no newline in them.
func pack(values [][]byte) string {
	var out strings.Builder
	text := base64.NewEncoder(base64.StdEncoding, &out)
	w := compressors.Get().(*flate.Writer)
	defer compressors.Put(w)
	w.Reset(text)
	// A strings.Builder takes every write, so only closing is worth asking.
	for _, value := range values {
		_, _ = w.Write(value)
		_, _ = w.Write(newline)
	}
	if err := w.Close(); err != nil {
		panic(fmt.Sprintf("store: cannot compress: %v", err))
	}
	_ = text.Close()
	return out.String()
}

// unpack returns the values of a block.
func unpack(block string) ([][]byte, error) {
	compressed := base64.NewDecoder(base64.StdEncoding, strings.NewReader(block))
	data, err := io.ReadAll(flate.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	return bytes.Split(bytes.TrimSuffix(data, newline), newline), nil
}
