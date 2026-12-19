package api

import (
	"net/http"
	"unicode/utf8"

	"exposure/internal/store"
)

const (
	maxBody = 1 << 20
	maxKey  = 200
)

// endpoint is a POST that changes state and is retried by key.
type endpoint struct {
	allow  store.Role
	status int // status of an accepted request
	// find refuses a path id that names nothing. It is nil when the path has none.
	find func(state *store.State, id string) *apiError
	// parse validates a body.
	parse func(body any, req request) (command, *apiError)
	// earliest is the lowest day accepted now; nil stands for the highest
	// accepted day.
	earliest func(state *store.State) int64
}

// request is what a body is read with: the path's id, who sent it and the state,
// which must not be changed.
type request struct {
	id     string
	caller store.Caller
	state  *store.State
}

// command is a validated request, waiting for the checks that need state.
type command struct {
	day int64
	// run checks the state the request needs, applies the change and returns
	// the response.
	run func(tx *store.Tx) (any, *apiError)
}

// lowest is the lowest day the endpoint accepts now.
func (e endpoint) lowest(state *store.State) int64 {
	if e.earliest == nil {
		return state.Day
	}
	return e.earliest(state)
}

// post serves an endpoint, checking in the order of the specification (§4):
// token, permission, path ids, body, repeated key, stale day, then state.
func (s *Server) post(e endpoint) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, id string) {
		body, unreadable := readBody(w, r, maxBody)
		key, keyed := idempotencyKey(r.Header)
		sum := fingerprint(body)
		path := r.URL.EscapedPath() // always ASCII

		var status int
		var response []byte
		s.store.Write(func(tx *store.Tx) {
			caller, refusal := authorize(tx.State, r, e.allow)
			if refusal != nil {
				status, response = refusal.status, encode(refusal.body())
				return
			}
			var prior store.Reply
			used := false
			if keyed {
				prior, used = tx.Reply(caller, key)
			}
			if used && prior.Path == path && prior.Body == sum {
				status, response = prior.Status, []byte(prior.Response)
				return
			}

			result, refusal := func() (any, *apiError) {
				if e.find != nil {
					if refusal := e.find(tx.State, id); refusal != nil {
						return nil, refusal
					}
				}
				if !keyed {
					return nil, errKey
				}
				if unreadable != nil {
					return nil, unreadable
				}
				value, err := parseJSON(body)
				if err != nil {
					return nil, invalid(err.Error())
				}
				cmd, refusal := e.parse(value, request{id, caller, tx.State})
				switch {
				case refusal != nil:
					return nil, refusal
				case used:
					return nil, errKeyReuse
				case cmd.day < e.lowest(tx.State):
					return nil, errStale
				}
				return cmd.run(tx)
			}()

			if refusal != nil {
				status, response = refusal.status, encode(refusal.body())
			} else {
				status, response = e.status, encode(result)
			}
			if keyed && !used {
				tx.Remember(store.Reply{
					Caller:   caller.String(),
					Key:      key,
					Path:     path,
					Body:     sum,
					Status:   status,
					Response: string(response),
				})
			}
		})
		send(w, status, response)
	}
}

// authorize returns the caller, if the token is known and its role allowed.
func authorize(state *store.State, r *http.Request, allow store.Role) (store.Caller, *apiError) {
	token, ok := bearer(r.Header.Get("Authorization"))
	if !ok {
		return store.Caller{}, errUnauthenticated
	}
	caller, ok := state.Authenticate(token)
	switch {
	case !ok:
		return caller, errUnauthenticated
	case caller.Role&allow == 0:
		return caller, errForbidden
	}
	return caller, nil
}

// idempotencyKey returns the request's key as text. Header bytes that are not
// UTF-8 are read as Latin-1, so that the key is kept exactly in the journal.
func idempotencyKey(header http.Header) (string, bool) {
	values := header.Values("Idempotency-Key")
	if len(values) != 1 {
		return "", false
	}
	key := values[0]
	if !utf8.ValidString(key) {
		wide := make([]rune, len(key))
		for i := range len(key) {
			wide[i] = rune(key[i])
		}
		key = string(wide)
	}
	n := utf8.RuneCountInString(key)
	return key, n >= 1 && n <= maxKey
}
