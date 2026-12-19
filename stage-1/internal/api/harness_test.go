package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"exposure/internal/api"
	"exposure/internal/planner"
	"exposure/internal/store"
)

const fleet = `{
  "teams": [{"team_id": "t1", "token": "team-1"}, {"team_id": "t2", "token": "team-2"}],
  "deployments": [
    {"deployment_id": "d1", "team_id": "t1", "criticality": 3, "windows": [0, 3]},
    {"deployment_id": "d2", "team_id": "t2", "criticality": 5, "windows": [1]}],
  "feed_token": "feed", "scanner_token": "scan", "ops_token": "ops"
}`

// service is a server over a data directory, which restart reopens.
type service struct {
	t     *testing.T
	dir   string
	store *store.Store
	http  *httptest.Server
	keys  atomic.Int64
}

func start(t *testing.T) *service {
	t.Helper()
	s := &service{t: t, dir: t.TempDir()}
	s.open()
	s.expect(204, "POST", "/_test/reset", "", "", fleet)
	return s
}

func (s *service) open() {
	s.t.Helper()
	state, err := store.Open(s.dir)
	if err != nil {
		s.t.Fatal(err)
	}
	s.store = state
	s.http = httptest.NewServer(api.New(state, planner.Plan))
	s.t.Cleanup(s.stop)
}

func (s *service) stop() {
	s.http.Close()
	_ = s.store.Close()
}

// restart drops everything in memory and reads the journal again.
func (s *service) restart() {
	s.stop()
	s.open()
}

func (s *service) call(method, path, token, key, body string) (int, string) {
	s.t.Helper()
	request, err := http.NewRequest(method, s.http.URL+path, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		s.t.Error(err)
		return 0, ""
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		s.t.Error(err)
	}
	return response.StatusCode, string(data)
}

func (s *service) expect(status int, method, path, token, key, body string) string {
	s.t.Helper()
	got, answer := s.call(method, path, token, key, body)
	if got != status {
		s.t.Fatalf("%s %s %s: status %d, want %d: %s", method, path, body, got, status, answer)
	}
	return answer
}

// post sends a change under a new key.
func (s *service) post(status int, path, token, body string) string {
	s.t.Helper()
	return s.expect(status, "POST", path, token, fmt.Sprint("k", s.keys.Add(1)), body)
}

func (s *service) get(status int, path, token string) string {
	s.t.Helper()
	return s.expect(status, "GET", path, token, "", "")
}

func (s *service) refused(status int, code, method, path, token, key, body string) {
	s.t.Helper()
	answer := s.expect(status, method, path, token, key, body)
	var envelope struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal([]byte(answer), &envelope); err != nil || envelope.Error.Code != code {
		s.t.Fatalf("%s %s %s: answer %s, want code %s", method, path, body, answer, code)
	}
}
