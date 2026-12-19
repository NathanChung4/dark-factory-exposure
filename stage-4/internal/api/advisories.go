package api

import (
	"net/http"

	"exposure/internal/store"
	"exposure/internal/version"
)

const maxRanges = 10

type advisoryResponse struct {
	Advisory store.Advisory `json:"advisory"`
}

func (s *Server) advisories() endpoint {
	return endpoint{
		allow:  store.Feed,
		status: http.StatusCreated,
		parse: func(value any, _ request) (command, *apiError) {
			var c check
			body := c.object(value, "advisory_id", "ecosystem", "package", "ranges", "severity", "likelihood", "day")
			day := body.day()
			pkg := body.pkg()
			advisory := store.Advisory{
				ID:           body.matching("advisory_id", identifier),
				Ecosystem:    string(pkg.Ecosystem),
				Package:      pkg.Name,
				Ranges:       ranges(body, pkg.Ecosystem),
				Severity:     body.integer("severity", 0, 100),
				Likelihood:   body.integer("likelihood", 0, 1000),
				PublishedDay: day,
			}
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				if _, ok := tx.State.Advisory(advisory.ID); ok {
					return nil, conflict("already_exists", "that advisory_id is already published")
				}
				tx.Apply(store.Change{Day: day, Advisory: &advisory})
				return advisoryResponse{advisory}, nil
			}}, c.problem
		},
	}
}

func ranges(body object, ecosystem version.Ecosystem) []store.Range {
	list := body.list("ranges")
	if len(list) < 1 || len(list) > maxRanges {
		body.check.fail("ranges must hold 1 to 10 ranges")
		return nil
	}
	ranges := make([]store.Range, len(list))
	for i, item := range list {
		ranges[i] = versionRange(body.check, item, ecosystem)
	}
	return ranges
}

// versionRange reads {"introduced": v|null, "fixed": v|null}, keeping the
// versions as written.
func versionRange(c *check, value any, ecosystem version.Ecosystem) store.Range {
	entry := c.object(value, "introduced", "fixed")
	introduced, fixed := entry.bound("introduced", ecosystem), entry.bound("fixed", ecosystem)
	if introduced != nil && fixed != nil && introduced.Compare(*fixed) >= 0 {
		c.fail("introduced must be older than fixed")
	}
	var r store.Range
	if introduced != nil {
		text := introduced.String()
		r.Introduced = &text
	}
	if fixed != nil {
		text := fixed.String()
		r.Fixed = &text
	}
	return r
}

func findAdvisory(state *store.State, id string) *apiError {
	if _, ok := state.Advisory(id); !ok {
		return errNotFound
	}
	return nil
}

func (s *Server) exploited() endpoint {
	return endpoint{
		allow:  store.Feed,
		status: http.StatusOK,
		find:   findAdvisory,
		parse: func(value any, req request) (command, *apiError) {
			id := req.id
			var c check
			day := c.object(value, "day").day()
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				if advisory, _ := tx.State.Advisory(id); advisory.ExploitedDay != nil {
					return nil, conflict("already_exploited", "that advisory is already flagged")
				}
				tx.Apply(store.Change{Day: day, Exploited: id})
				advisory, _ := tx.State.Advisory(id)
				return advisoryResponse{advisory}, nil
			}}, c.problem
		},
	}
}

func readAdvisory(state *store.State, _ store.Caller, _ *http.Request, id string) (any, *apiError) {
	advisory, ok := state.Advisory(id)
	if !ok {
		return nil, errNotFound
	}
	return advisoryResponse{advisory}, nil
}
