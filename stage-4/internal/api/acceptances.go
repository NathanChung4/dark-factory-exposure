package api

import (
	"net/http"

	"exposure/internal/store"
)

// acceptances serves POST /acceptances. It refuses every request until the
// endpoint is written.
func (s *Server) acceptances() endpoint {
	return endpoint{
		allow:  store.Team | store.Ops,
		status: http.StatusCreated,
		parse: func(any, request) (command, *apiError) {
			return command{}, errNotFound
		},
	}
}
