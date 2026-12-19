// Package store holds the service state and its rules, and makes every change
// durable before the caller learns of it.
package store

import (
	"encoding/json"
	"fmt"
	"log"
	"sync"

	"exposure/internal/journal"
)

// Store guards the state with two locks and journals what changes it. Writers
// take turns on writing, so that nothing changes between what one of them reads
// and what it records; mu shuts readers out only while the state is changed, so
// that they go on while a writer works out what to change.
type Store struct {
	writing sync.Mutex // taken before mu
	mu      sync.RWMutex
	// exporting is held to take a snapshot, which packs histories and keeps them.
	exporting sync.Mutex
	state     *State
	replies   replies
	journal   *journal.Journal
}

// record is one journal entry: a reset, an imported document, or the effect of
// one request together with the response it must be answered with again.
type record struct {
	Reset  *Fleet          `json:"reset,omitempty"`
	Import json.RawMessage `json:"import,omitempty"`
	Change *Change         `json:"change,omitempty"`
	Reply  json.RawMessage `json:"reply,omitempty"`
}

// Open restores the store kept in dir, or starts an empty one.
func Open(dir string) (*Store, error) {
	file, records, err := journal.Open(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{state: newState(Fleet{}), journal: file}
	for i, data := range records {
		if err := s.replay(data); err != nil {
			file.Close()
			return nil, fmt.Errorf("store: journal record %d: %w", i, err)
		}
	}
	return s, nil
}

func (s *Store) replay(data []byte) error {
	var entry record
	if err := json.Unmarshal(data, &entry); err != nil {
		return err
	}
	switch {
	case entry.Reset != nil:
		s.state, s.replies = newState(*entry.Reset), replies{}
	case entry.Import != nil:
		state, kept, err := decodeDocument(entry.Import)
		if err != nil {
			return err
		}
		s.state, s.replies = state, kept
	default:
		if entry.Change != nil {
			s.state.apply(*entry.Change)
		}
		if entry.Reply != nil {
			return s.replies.load(entry.Reply)
		}
	}
	return nil
}

// Close flushes the journal.
func (s *Store) Close() error {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.journal.Close()
}

// Reset replaces all state with a new fleet.
func (s *Store) Reset(fleet Fleet) error {
	data, err := json.Marshal(record{Reset: &fleet})
	if err != nil {
		return err
	}
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.journal.Replace([][]byte{data}); err != nil {
		return err
	}
	s.state, s.replies = newState(fleet), replies{}
	return nil
}

// Read calls fn with the state, which fn must not retain or change.
func (s *Store) Read(fn func(*State)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.state)
}

// Tx is one request's turn to write. No other writer runs until it is over;
// readers go on until it changes something.
type Tx struct {
	State *State

	replies *replies
	entry   record

	mu    *sync.RWMutex
	alone bool // holds mu to itself, and not only along with the readers
}

// exclude shuts readers out. It must come before the first change to anything
// they read, and they stay out until the change is in the journal.
func (tx *Tx) exclude() {
	if !tx.alone {
		tx.mu.RUnlock()
		tx.mu.Lock()
		tx.alone = true
	}
}

// release gives up whichever hold on mu the Tx has.
func (tx *Tx) release() {
	if tx.alone {
		tx.mu.Unlock()
	} else {
		tx.mu.RUnlock()
	}
}

// Apply changes the state.
func (tx *Tx) Apply(change Change) {
	tx.exclude()
	tx.State.apply(change)
	tx.entry.Change = &change
}

// Reply returns the response remembered for a caller's idempotency key.
func (tx *Tx) Reply(caller Caller, key string) (Reply, bool) {
	return tx.replies.find(caller, key)
}

// Remember keeps the response to give when the request is repeated.
func (tx *Tx) Remember(reply Reply) {
	tx.exclude()
	tx.entry.Reply = tx.replies.add(reply)
}

// Write runs fn while no other writer does. Reads are answered until fn applies
// or remembers something; what it did is in the journal when Write returns, and
// before any read can see it.
func (s *Store) Write(fn func(*Tx)) {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.RLock()
	tx := &Tx{State: s.state, replies: &s.replies, mu: &s.mu}
	defer tx.release()
	fn(tx)
	if tx.entry.Change == nil && tx.entry.Reply == nil {
		return
	}
	data, err := json.Marshal(tx.entry)
	if err == nil {
		err = s.journal.Append(data)
	}
	if err != nil {
		// Memory is now ahead of the disk. Restarting from the journal is the
		// only way not to answer from state that would be lost.
		log.Fatalf("store: cannot journal: %v", err)
	}
}
