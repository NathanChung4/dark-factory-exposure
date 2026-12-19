package store

import (
	"encoding/json"
	"fmt"
	"slices"
)

// Reply is a completed response, kept so that a repeated request gets it again.
type Reply struct {
	Caller   string `json:"caller"`
	Key      string `json:"key"`
	Path     string `json:"path"`
	Body     string `json:"body"` // fingerprint of the request body
	Status   int    `json:"status"`
	Response string `json:"response"`
}

// blockSize is how many bytes of encoded replies are compressed together:
// enough to find what they share, little enough to unpack for one retry.
const blockSize = 64 << 10

// replies keeps every reply in its encoded form. There are tens of thousands of
// them, much alike and by far the bulk of an export, so they are held
// compressed, in the blocks an export carries.
type replies struct {
	blocks []string // packed, never changed
	open   [][]byte // the replies since the last block
	size   int      // bytes in open
	byKey  map[replyKey]place
}

type replyKey struct{ caller, key string }

// place is where a reply is: its block, len(blocks) meaning open, and its
// position there.
type place struct{ block, index int }

func (r *replies) find(caller Caller, key string) (Reply, bool) {
	at, ok := r.byKey[replyKey{caller.String(), key}]
	if !ok {
		return Reply{}, false
	}
	encoded := r.open
	var err error
	if at.block < len(r.blocks) {
		encoded, err = unpack(r.blocks[at.block])
	}
	var reply Reply
	if err == nil {
		err = json.Unmarshal(encoded[at.index], &reply)
	}
	if err != nil {
		panic(fmt.Sprintf("store: stored reply unreadable: %v", err))
	}
	return reply, true
}

// add keeps a new reply and returns its encoded form, for the journal.
func (r *replies) add(reply Reply) []byte {
	data, err := json.Marshal(reply)
	if err != nil {
		panic(fmt.Sprintf("store: reply cannot be encoded: %v", err))
	}
	r.keep(replyKey{reply.Caller, reply.Key}, data)
	return data
}

// load adds a reply that is already encoded.
func (r *replies) load(data []byte) error {
	var reply Reply
	if err := json.Unmarshal(data, &reply); err != nil {
		return err
	}
	r.keep(replyKey{reply.Caller, reply.Key}, data)
	return nil
}

func (r *replies) keep(key replyKey, data []byte) {
	r.index(key, place{len(r.blocks), len(r.open)})
	r.open = append(r.open, data)
	r.size += len(data)
	if r.size >= blockSize {
		r.blocks = append(r.blocks, pack(r.open))
		// A new slice: an export may still be reading the old one.
		r.open, r.size = nil, 0
	}
}

// loadBlock adds a whole block of an export. It must come before any reply that
// is added on its own.
func (r *replies) loadBlock(block string) error {
	encoded, err := unpack(block)
	if err != nil {
		return err
	}
	for i, data := range encoded {
		var reply Reply
		if err := json.Unmarshal(data, &reply); err != nil {
			return err
		}
		r.index(replyKey{reply.Caller, reply.Key}, place{len(r.blocks), i})
	}
	r.blocks = append(r.blocks, block)
	return nil
}

func (r *replies) index(key replyKey, at place) {
	if r.byKey == nil {
		r.byKey = make(map[replyKey]place)
	}
	r.byKey[key] = at
}

// current returns a function that gives every reply held now, in blocks. It
// must be made under the store's lock and may be called without it.
func (r *replies) current() func() []string {
	blocks, open := r.blocks, r.open
	return func() []string {
		if len(open) == 0 {
			return blocks
		}
		return append(slices.Clip(blocks), pack(open))
	}
}
