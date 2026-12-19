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

const maxRequires = 10

// releaseRecord is a release as callers see it, which always lists what it
// requires.
type releaseRecord struct {
	store.Release
	Requires []store.Requirement `json:"requires"`
}

// releaseBody reads the members that a release and a yank share. names lists
// any others the body may have.
func releaseBody(c *check, value any, names ...string) (body object, r release, day int64) {
	body = c.object(value, append(names, "ecosystem", "package", "version", "day")...)
	r.pkg = body.pkg()
	r.version = body.version("version", r.pkg.Ecosystem)
	return body, r, body.day()
}

// requirements reads what a release of pkg requires: up to ten other packages
// of its ecosystem, each once.
func requirements(body object, pkg version.Package) []store.Requirement {
	if !body.has("requires") {
		return nil
	}
	list := body.list("requires")
	if len(list) > maxRequires {
		body.check.fail("requires must hold at most 10 requirements")
		return nil
	}
	named := unique{c: body.check, what: "a required package"}
	var requires []store.Requirement
	for _, item := range list {
		entry := body.check.object(item, "package", "range")
		name := entry.matching("package", packageName)
		if name == pkg.Name {
			body.check.fail("a release cannot require its own package")
		}
		named.add(name)
		requires = append(requires, store.Requirement{Package: name, Range: versionRange(entry.check, entry.value("range"), pkg.Ecosystem)})
	}
	return requires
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
			body, r, day := releaseBody(&c, value, "requires")
			requires := requirements(body, r.pkg)
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				if _, _, ok := tx.State.Released(r.pkg, r.version); ok {
					return nil, conflict("already_released", "that version is already released")
				}
				release := r.record(r.version, day)
				release.Requires = requires
				tx.Apply(store.Change{Day: day, Release: &release})
				record := releaseRecord{release, requires}
				if record.Requires == nil {
					record.Requires = []store.Requirement{}
				}
				return map[string]releaseRecord{"release": record}, nil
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
			_, r, day := releaseBody(&c, value)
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
