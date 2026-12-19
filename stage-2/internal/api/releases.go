package api

import (
	"net/http"

	"exposure/internal/store"
	"exposure/internal/version"
)

// release names a version of a package.
type release struct {
	pkg     version.Package
	version version.Version
}

// releaseBody reads the body shared by a release and a yank.
func releaseBody(c *check, value any) (r release, day int64) {
	body := c.object(value, "ecosystem", "package", "version", "day")
	r.pkg = body.pkg()
	r.version = body.version("version", r.pkg.Ecosystem)
	return r, body.day()
}

func (r release) record(as version.Version, day int64) store.Release {
	return store.Release{Ecosystem: string(r.pkg.Ecosystem), Package: r.pkg.Name, Version: as.String(), Day: day}
}

func (s *Server) releases() endpoint {
	return endpoint{
		allow:  store.Feed,
		status: http.StatusCreated,
		parse: func(value any, _ request) (command, *apiError) {
			var c check
			r, day := releaseBody(&c, value)
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				if _, _, ok := tx.State.Released(r.pkg, r.version); ok {
					return nil, conflict("already_released", "that version is already released")
				}
				release := r.record(r.version, day)
				tx.Apply(store.Change{Day: day, Release: &release})
				return map[string]store.Release{"release": release}, nil
			}}, c.problem
		},
	}
}

func (s *Server) yanks() endpoint {
	return endpoint{
		allow:  store.Feed,
		status: http.StatusOK,
		parse: func(value any, _ request) (command, *apiError) {
			var c check
			r, day := releaseBody(&c, value)
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				as, yanked, ok := tx.State.Released(r.pkg, r.version)
				switch {
				case !ok:
					return nil, conflict("unknown_release", "that package and version are not released")
				case yanked:
					return nil, conflict("already_yanked", "that release is already yanked")
				}
				yank := r.record(as, day)
				tx.Apply(store.Change{Day: day, Yank: &yank})
				return map[string]store.Release{"yank": yank}, nil
			}}, c.problem
		},
	}
}
