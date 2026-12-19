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

// replies keeps each reply in its encoded form, which is what both the journal
// and an export need, and there can be tens of thousands of them.
type replies struct {
	encoded [][]byte
	byKey   map[replyKey]int
}

type replyKey struct{ caller, key string }

func (r *replies) find(caller Caller, key string) (Reply, bool) {
	i, ok := r.byKey[replyKey{caller.String(), key}]
	if !ok {
		return Reply{}, false
	}
	var reply Reply
	if err := json.Unmarshal(r.encoded[i], &reply); err != nil {
		panic(fmt.Sprintf("store: stored reply unreadable: %v", err))
	}
	return reply, true
}

func (r *replies) add(reply Reply) []byte {
	data, err := json.Marshal(reply)
	if err != nil {
		panic(fmt.Sprintf("store: reply cannot be encoded: %v", err))
	}
	r.index(replyKey{reply.Caller, reply.Key}, data)
	return data
}

// load adds a reply that is already encoded.
func (r *replies) load(data []byte) error {
	var reply Reply
	if err := json.Unmarshal(data, &reply); err != nil {
		return err
	}
	r.index(replyKey{reply.Caller, reply.Key}, data)
	return nil
}

func (r *replies) index(key replyKey, data []byte) {
	if r.byKey == nil {
		r.byKey = make(map[replyKey]int)
	}
	r.byKey[key] = len(r.encoded)
	r.encoded = append(r.encoded, data)
}
