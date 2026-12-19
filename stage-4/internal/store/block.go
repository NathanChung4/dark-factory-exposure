package store

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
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

// blockSize is how many bytes of values are compressed together: enough to find
// what they share, little enough to unpack for one of them.
const blockSize = 64 << 10

// blockLog is a growing list of values, held compressed in the blocks an export
// carries. Only the values since the last full block are kept open.
type blockLog struct {
	blocks []string // packed, never changed
	open   [][]byte // the values since the last block
	size   int      // bytes in open
}

// place is where a value is: its block, len(blocks) meaning open, and its
// position there.
type place struct{ block, index int }

func (l *blockLog) append(value []byte) place {
	at := place{len(l.blocks), len(l.open)}
	l.open = append(l.open, value)
	l.size += len(value)
	if l.size >= blockSize {
		l.blocks = append(l.blocks, pack(l.open))
		// A new slice: an export may still be reading the old one.
		l.open, l.size = nil, 0
	}
	return at
}

// current returns a function that gives every value held now, in blocks. It
// must be made under the store's lock and may be called without it.
func (l *blockLog) current() func() []string {
	blocks, open := l.blocks, l.open
	return func() []string {
		if len(open) == 0 {
			return blocks
		}
		return append(slices.Clip(blocks), pack(open))
	}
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

// eachBlock unpacks the blocks, has decode take each apart and hands what it
// made to use, in the order of the blocks. Blocks do not depend on each other, so
// a few at a time are decoded on all processors.
func eachBlock[T any](blocks []string, decode func(values [][]byte) (T, error), use func(block string, decoded T)) error {
	for batch := range slices.Chunk(blocks, 4*runtime.GOMAXPROCS(0)) {
		decoded, errs := make([]T, len(batch)), make([]error, len(batch))
		var wg sync.WaitGroup
		for i, block := range batch {
			wg.Go(func() {
				values, err := unpack(block)
				if err == nil {
					decoded[i], err = decode(values)
				}
				errs[i] = err
			})
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			return err
		}
		for i, block := range batch {
			use(block, decoded[i])
		}
	}
	return nil
}
