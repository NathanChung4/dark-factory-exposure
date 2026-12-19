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
			published := store.Publication{
				ID:           body.matching("advisory_id", identifier),
				Ecosystem:    string(pkg.Ecosystem),
				Package:      pkg.Name,
				Ranges:       ranges(body, pkg.Ecosystem),
				Severity:     body.integer("severity", 0, 100),
				Likelihood:   body.integer("likelihood", 0, 1000),
				PublishedDay: day,
			}
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				if _, ok := tx.State.Advisory(published.ID); ok {
					return nil, conflict("already_exists", "that advisory_id is already published")
				}
				tx.Apply(store.Change{Day: day, Advisory: &published})
				return advisoryNow(tx.State, published.ID), nil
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

func advisoryNow(state *store.State, id string) advisoryResponse {
	advisory, _ := state.Advisory(id)
	return advisoryResponse{advisory}
}

// standingAdvisory refuses a change to an advisory that has been withdrawn.
func standingAdvisory(state *store.State, id string) (store.Advisory, *apiError) {
	advisory, _ := state.Advisory(id)
	if advisory.WithdrawnDay != nil {
		return advisory, conflict("withdrawn", "that advisory is withdrawn")
	}
	return advisory, nil
}

// changeAdvisory applies a change to an advisory that is still standing and
// answers with its record.
func changeAdvisory(tx *store.Tx, id string, change store.Change) (any, *apiError) {
	if _, refusal := standingAdvisory(tx.State, id); refusal != nil {
		return nil, refusal
	}
	tx.Apply(change)
	return advisoryNow(tx.State, id), nil
}

func (s *Server) exploited() endpoint {
	return endpoint{
		allow:  store.Feed,
		status: http.StatusOK,
		find:   findAdvisory,
		parse: func(value any, req request) (command, *apiError) {
			id := req.id
			var c check
			body := c.object(value, "day", "since")
			day := body.day()
			var since *int64
			if body.has("since") {
				from := body.integer("since", 0, day)
				since = &from
			}
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				// Withdrawn, then flagged already, then too early (D39).
				advisory, refusal := standingAdvisory(tx.State, id)
				switch {
				case refusal != nil:
					return nil, refusal
				case advisory.ExploitedDay != nil:
					return nil, conflict("already_exploited", "that advisory is already flagged")
				case since != nil && *since < advisory.PublishedDay:
					return nil, conflict("before_publication", "since is before the advisory was published")
				}
				return changeAdvisory(tx, id, store.Change{Day: day, Exploited: id, Since: since})
			}}, c.problem
		},
	}
}

func (s *Server) advisoryAmendments() endpoint {
	return endpoint{
		allow:  store.Feed,
		status: http.StatusOK,
		find:   findAdvisory,
		parse: func(value any, req request) (command, *apiError) {
			id := req.id
			advisory, _ := req.state.Advisory(id)
			var c check
			body := c.object(value, "day", "ranges", "severity")
			day := body.day()
			revision := store.Revision{AdvisoryID: id}
			if body.has("ranges") {
				revision.Ranges = ranges(body, version.Ecosystem(advisory.Ecosystem))
			}
			if body.has("severity") {
				severity := body.integer("severity", 0, 100)
				revision.Severity = &severity
			}
			if !body.has("ranges") && !body.has("severity") {
				c.fail("name ranges, severity or both")
			}
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				return changeAdvisory(tx, id, store.Change{Day: day, Revision: &revision})
			}}, c.problem
		},
	}
}

func (s *Server) withdrawals() endpoint {
	return endpoint{
		allow:  store.Feed,
		status: http.StatusOK,
		find:   findAdvisory,
		parse: func(value any, req request) (command, *apiError) {
			id := req.id
			var c check
			day := c.object(value, "day").day()
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				revision := store.Revision{AdvisoryID: id, Withdrawn: true}
				return changeAdvisory(tx, id, store.Change{Day: day, Revision: &revision})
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
