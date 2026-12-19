package store

import (
	"encoding/json"
	"fmt"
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

// replies keeps every reply in its encoded form. There are tens of thousands of
// them, much alike and by far the bulk of an export, so they are held
// compressed.
type replies struct {
	blockLog
	byKey map[replyKey]place
}

type replyKey struct{ caller, key string }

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

// load adds a reply that is already encoded, and returns it.
func (r *replies) load(data []byte) (Reply, error) {
	var reply Reply
	if err := json.Unmarshal(data, &reply); err != nil {
		return Reply{}, err
	}
	r.keep(replyKey{reply.Caller, reply.Key}, data)
	return reply, nil
}

func (r *replies) keep(key replyKey, data []byte) {
	r.index(key, r.append(data))
}

// loadBlocks adds the blocks of an export. It must come before any reply that is
// added on its own.
func (r *replies) loadBlocks(blocks []string) error {
	return eachBlock(blocks, replyKeys, func(block string, keys []replyKey) {
		for i, key := range keys {
			r.index(key, place{len(r.blocks), i})
		}
		r.blocks = append(r.blocks, block)
	})
}

// replyKeys reads whose each of the replies is.
func replyKeys(encoded [][]byte) ([]replyKey, error) {
	keys := make([]replyKey, len(encoded))
	for i, data := range encoded {
		var reply Reply
		if err := json.Unmarshal(data, &reply); err != nil {
			return nil, err
		}
		keys[i] = replyKey{reply.Caller, reply.Key}
	}
	return keys, nil
}

func (r *replies) index(key replyKey, at place) {
	if r.byKey == nil {
		r.byKey = make(map[replyKey]place)
	}
	r.byKey[key] = at
}
