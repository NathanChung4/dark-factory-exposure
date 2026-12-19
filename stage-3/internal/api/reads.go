package api

import (
	"net/http"

	"exposure/internal/store"
)

// view answers a read from the state, which it must not change.
type view func(state *store.State, caller store.Caller, r *http.Request, id string) (any, *apiError)

// get serves a read, checking the token and permission before the view.
func (s *Server) get(allow store.Role, answer view) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, id string) {
		defer s.reads.take()()
		var result any
		var refusal *apiError
		s.store.Read(func(state *store.State) {
			var caller store.Caller
			if caller, refusal = authorize(state, r, allow); refusal == nil {
				result, refusal = answer(state, caller, r, id)
			}
		})
		if refusal != nil {
			writeError(w, refusal)
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}
