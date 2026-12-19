package api

import (
	"net/http"

	"exposure/internal/store"
	"exposure/internal/version"
)

// release names a version of a package.
type release struct {
	name    string
	version version.Version
}

func (s *Server) releases() endpoint {
	return endpoint{
		allow:  store.Feed,
		status: http.StatusCreated,
		parse: func(value any, _ string) (command, *apiError) {
			var c check
			body := c.object(value, "package", "version", "day")
			name, v, day := body.matching("package", packageName), body.version("version"), body.day()
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				if tx.State.Released(name, v) {
					return nil, conflict("already_released", "that version is already released")
				}
				release := store.Release{Package: name, Version: v.String(), Day: day}
				tx.Apply(store.Change{Day: day, Release: &release})
				return map[string]store.Release{"release": release}, nil
			}}, c.problem
		},
	}
}
