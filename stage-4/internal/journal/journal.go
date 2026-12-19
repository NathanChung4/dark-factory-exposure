// Package journal keeps an append-only file of opaque records that survives the
// process being killed at any byte.
//
// Each record is framed as a 4-byte length, a 4-byte CRC-32C of the length and
// the payload, and the payload. Append hands the frame to the kernel before it
// returns, which is what surviving a killed process needs; flushing to disk runs
// in the background so that a slow disk does not delay a response. The kernel may
// still hold back a write while the same file is being flushed, so flushes are
// spaced out to keep that rare.
package journal

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	fileName   = "journal.log"
	tempName   = "journal.tmp"
	headerSize = 8
	// readSize is how much of the journal is read from the file at a time.
	readSize = 1 << 20
	// flushPause is the least time between background flushes.
	flushPause = 200 * time.Millisecond
)

var (
	castagnoli = crc32.MakeTable(crc32.Castagnoli)
	errClosed  = errors.New("journal: closed")
)

// Journal is an open journal. It is safe for concurrent use.
type Journal struct {
	dir string

	mu     sync.Mutex // guards file, size and broken
	file   *os.File
	size   int64
	broken error // set once the file can no longer be appended to safely

	dirty   chan struct{} // has room for one pending flush request
	closing chan struct{} // closed to stop the flusher
	done    chan struct{} // closed when the flusher has stopped
}

// Open opens the journal in dir, creating both if needed, and hands replay
// every record in the order it was appended. A torn tail is cut off. Records are
// read one at a time, so that a long journal need not fit in memory: a record is
// replay's only until it returns. An error from replay ends the reading and is
// returned, with the file left as it was.
func Open(dir string, replay func(record []byte) error) (*Journal, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("journal: %w", err)
	}
	// A temporary file left by an interrupted Replace was never made current.
	if err := os.Remove(filepath.Join(dir, tempName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("journal: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(dir, fileName), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("journal: %w", err)
	}
	size, err := recoverRecords(file, replay)
	if err == nil {
		err = syncDir(dir)
	}
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("journal: %w", err)
	}
	j := &Journal{
		dir:     dir,
		file:    file,
		size:    size,
		dirty:   make(chan struct{}, 1),
		closing: make(chan struct{}),
		done:    make(chan struct{}),
	}
	go j.flush()
	return j, nil
}

// recoverRecords replays the intact records, truncates whatever follows them
// and returns the length they occupy.
func recoverRecords(file *os.File, replay func([]byte) error) (int64, error) {
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	var (
		size   = info.Size()
		in     = bufio.NewReaderSize(file, readSize)
		header [headerSize]byte
		buffer []byte // holds one record after another
		good   int64
	)
	for n := 0; size-good >= headerSize; n++ {
		if _, err := io.ReadFull(in, header[:]); err != nil {
			return 0, err
		}
		length := int64(binary.LittleEndian.Uint32(header[:]))
		if length > size-good-headerSize {
			break
		}
		if int64(cap(buffer)) < length {
			buffer = make([]byte, max(length, 2*int64(cap(buffer))))
		}
		payload := buffer[:length]
		if _, err := io.ReadFull(in, payload); err != nil {
			return 0, err
		}
		if checksum(header[:4], payload) != binary.LittleEndian.Uint32(header[4:]) {
			break
		}
		if err := replay(payload); err != nil {
			return 0, fmt.Errorf("record %d: %w", n, err)
		}
		good += headerSize + length
	}
	if good < size {
		if err := file.Truncate(good); err != nil {
			return 0, err
		}
	}
	return good, nil
}

func checksum(length, payload []byte) uint32 {
	return crc32.Update(crc32.Checksum(length, castagnoli), castagnoli, payload)
}

func appendFrame(dst, record []byte) ([]byte, error) {
	if uint64(len(record)) > math.MaxUint32 {
		return nil, errors.New("journal: record too large")
	}
	start := len(dst)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(record)))
	dst = binary.LittleEndian.AppendUint32(dst, checksum(dst[start:], record))
	return append(dst, record...), nil
}

// Append adds a record. When it returns nil the record is in the kernel and will
// be returned by a later Open even if the process is killed.
func (j *Journal) Append(record []byte) error {
	frame, err := appendFrame(make([]byte, 0, headerSize+len(record)), record)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.broken != nil {
		return j.broken
	}
	if _, err := j.file.Write(frame); err != nil {
		// Cut off a partial frame, or later records would be unreachable.
		if truncErr := j.file.Truncate(j.size); truncErr != nil {
			j.broken = fmt.Errorf("journal: unusable after failed write: %w", truncErr)
		}
		return fmt.Errorf("journal: %w", err)
	}
	j.size += int64(len(frame))
	j.requestFlush()
	return nil
}

// Replace swaps the whole journal for records. After a crash, Open returns
// either all the old records or all the new ones.
func (j *Journal) Replace(records [][]byte) error {
	var data []byte
	for _, record := range records {
		var err error
		if data, err = appendFrame(data, record); err != nil {
			return err
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if errors.Is(j.broken, errClosed) {
		return j.broken
	}
	file, err := j.writeReplacement(data)
	if err != nil {
		return fmt.Errorf("journal: %w", err)
	}
	j.file.Close()
	j.file, j.size, j.broken = file, int64(len(data)), nil
	if err := syncDir(j.dir); err != nil {
		return fmt.Errorf("journal: %w", err)
	}
	return nil
}

// writeReplacement makes a file holding data the current journal and returns it.
func (j *Journal) writeReplacement(data []byte) (*os.File, error) {
	temp := filepath.Join(j.dir, tempName)
	file, err := os.OpenFile(temp, os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if err == nil {
		err = os.Rename(temp, filepath.Join(j.dir, fileName))
	}
	if err != nil {
		file.Close()
		os.Remove(temp)
		return nil, err
	}
	return file, nil
}

// Close flushes the journal and releases it.
func (j *Journal) Close() error {
	j.mu.Lock()
	if errors.Is(j.broken, errClosed) {
		j.mu.Unlock()
		return nil
	}
	j.broken = errClosed
	close(j.closing)
	file := j.file
	j.mu.Unlock()

	<-j.done
	return errors.Join(file.Sync(), file.Close())
}

// requestFlush must be called with j.mu held.
func (j *Journal) requestFlush() {
	select {
	case j.dirty <- struct{}{}:
	default: // a flush that will cover this write is already pending
	}
}

// flush syncs after writes without holding the lock that Append takes.
func (j *Journal) flush() {
	defer close(j.done)
	for {
		select {
		case <-j.dirty:
		case <-j.closing:
			return
		}
		j.mu.Lock()
		file := j.file
		j.mu.Unlock()
		// A failure leaves the data in the kernel, which is all a response
		// promises; Close reports a disk that still cannot be written.
		_ = file.Sync()
		select {
		case <-time.After(flushPause):
		case <-j.closing:
			return
		}
	}
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
