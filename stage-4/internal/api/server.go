// Package api serves the HTTP interface of the specification.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"exposure/internal/dashboard"
	"exposure/internal/planner"
	"exposure/internal/store"
)

// Policy decides the upgrades of a plan.
type Policy func(planner.Input) []planner.Upgrade

// Server answers the API from a store.
type Server struct {
	store  *store.Store
	policy Policy
	reads  *turns
}

// New returns a server over s that plans with policy.
func New(s *store.Store, policy Policy) *Server {
	return &Server{store: s, policy: policy, reads: newTurns()}
}

// route is a method on a path. A segment "*" in the path matches one id.
type route struct {
	method, path string
	serve        func(w http.ResponseWriter, r *http.Request, id string)
}

func (s *Server) routes() []route {
	return []route{
		{"GET", "/health", s.health},
		{"GET", "/dashboard", file("index.html", "text/html; charset=utf-8")},
		{"GET", "/dashboard/app.css", file("app.css", "text/css; charset=utf-8")},
		{"GET", "/dashboard/app.js", file("app.js", "text/javascript; charset=utf-8")},
		{"POST", "/_test/reset", s.reset},
		{"GET", "/_test/export", s.export},
		{"POST", "/_test/import", s.restore},
		{"POST", "/tokens", s.post(s.tokens())},
		{"POST", "/releases", s.post(s.releases())},
		{"POST", "/advisories", s.post(s.advisories())},
		{"GET", "/advisories/*", s.get(store.Ops, readAdvisory)},
		{"POST", "/advisories/*/exploited", s.post(s.exploited())},
		{"POST", "/advisories/*/amendments", s.post(s.advisoryAmendments())},
		{"POST", "/advisories/*/withdrawal", s.post(s.withdrawals())},
		{"GET", "/deployments/*", s.get(store.Team|store.Ops, readDeployment)},
		{"POST", "/deployments/*/scans", s.post(s.scans())},
		{"POST", "/deployments/*/changes", s.post(s.amendments())},
		{"GET", "/exposures", s.get(store.Team|store.Ops, readExposures)},
		{"GET", "/summary", s.get(store.Ops, readSummary)},
		{"POST", "/plans", s.post(s.plans())},
		{"POST", "/yanks", s.post(s.yanks())},
		{"POST", "/freezes", s.post(s.freezes())},
		{"POST", "/acceptances", s.post(s.acceptances())},
	}
}

// ServeHTTP dispatches by hand: ids may be "." or "..", which the standard
// mux would rewrite, and its refusals are not in the error envelope.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	refusal := errNotFound
	for _, candidate := range s.routes() {
		id, ok := match(candidate.path, r.URL.Path)
		if !ok {
			continue
		}
		if candidate.method == r.Method {
			candidate.serve(w, r, id)
			return
		}
		refusal = errMethod
	}
	writeError(w, refusal)
}

func match(pattern, path string) (id string, ok bool) {
	want, got := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(want) != len(got) {
		return "", false
	}
	for i := range want {
		switch {
		case want[i] == "*" && got[i] != "":
			id = got[i]
		case want[i] != got[i]:
			return "", false
		}
	}
	return id, true
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request, _ string) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// readBody reads at most limit bytes; a longer body is refused as invalid.
func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, *apiError) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return data, invalid("body is too large")
		}
		return data, invalid("body could not be read")
	}
	return data, nil
}

func encode(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		log.Panicf("api: response cannot be encoded: %v", err)
	}
	return data
}

func send(w http.ResponseWriter, status int, data []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data) // a client that has gone away can retry
}

func writeJSON(w http.ResponseWriter, status int, value any) { send(w, status, encode(value)) }

func writeError(w http.ResponseWriter, e *apiError) { writeJSON(w, e.status, e.body()) }

// file serves one of the dashboard's files, which need no token.
func file(name, contentType string) func(http.ResponseWriter, *http.Request, string) {
	serve := dashboard.File(name, contentType)
	return func(w http.ResponseWriter, r *http.Request, _ string) { serve(w, r) }
}
