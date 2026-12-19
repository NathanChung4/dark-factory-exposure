package api_test

import (
	"strings"
	"sync"
	"testing"
)

const release = `{"package":"libz","version":"1.0.0","day":2}`

func TestHealthAndRoutes(t *testing.T) {
	s := start(t)
	s.get(200, "/health", "")
	s.refused(404, "not_found", "GET", "/nowhere", "", "", "")
	s.refused(405, "method_not_allowed", "GET", "/releases", "feed", "", "")
}

func TestCheckOrder(t *testing.T) {
	s := start(t)
	// Token, then permission, then the key and body, then the day, then state.
	s.refused(401, "unauthenticated", "POST", "/releases", "", "", "{")
	s.refused(401, "unauthenticated", "POST", "/releases", "nobody", "a", release)
	s.refused(403, "forbidden", "POST", "/releases", "ops", "", "{")
	s.refused(422, "validation_failed", "POST", "/releases", "feed", "", release)
	s.refused(422, "validation_failed", "POST", "/releases", "feed", strings.Repeat("k", 201), release)
	s.post(201, "/releases", "feed", release)
	s.post(422, "/releases", "feed", `{"package":"libz","version":"1.0","day":1}`)
	s.refused(409, "stale_time", "POST", "/releases", "feed", "b", `{"package":"libz","version":"1.0.0","day":1}`)
	s.refused(409, "already_released", "POST", "/releases", "feed", "c", release)
}

func TestStrictBodies(t *testing.T) {
	s := start(t)
	for _, body := range []string{
		``, `null`, `[]`, `{`, release + `{}`,
		`{"package":"libz","version":"1.0.0"}`,
		`{"package":"libz","version":"1.0.0","day":2,"extra":1}`,
		`{"package":"libz","version":"1.0.0","Day":2}`,
		`{"package":"libz","version":"1.0.0","day":2,"day":2}`,
		`{"package":"libz","version":"1.0.0","day":-1}`,
		`{"package":"libz","version":"1.0.0","day":2.0}`,
		`{"package":"libz","version":"1.0.0","day":2e0}`,
		`{"package":"libz","version":"1.0.0","day":"2"}`,
		`{"package":"libz","version":"1.0.0","day":true}`,
		`{"package":"libz","version":"1.0.0","day":99999999999999999999}`,
		`{"package":"Libz","version":"1.0.0","day":2}`,
		`{"package":"libz","version":"01.0.0","day":2}`,
		`{"package":"libz","version":null,"day":2}`,
	} {
		s.post(422, "/releases", "feed", body)
	}
	// Nothing above was accepted, and the accepted day did not move.
	s.post(201, "/releases", "feed", `{"package":"libz","version":"1.0.0","day":0}`)
}

func TestResetIsValidatedAndReplacesEverything(t *testing.T) {
	s := start(t)
	s.post(201, "/releases", "feed", release)
	for _, body := range []string{
		`{}`,
		strings.Replace(fleet, `"criticality": 3`, `"criticality": 6`, 1),
		strings.Replace(fleet, `[0, 3]`, `[0, 0]`, 1),
		strings.Replace(fleet, `[0, 3]`, `[]`, 1),
		strings.Replace(fleet, `[0, 3]`, `[7]`, 1),
		strings.Replace(fleet, `"team_id": "t2", "criticality"`, `"team_id": "t9", "criticality"`, 1),
		strings.Replace(fleet, `"deployment_id": "d2"`, `"deployment_id": "d1"`, 1),
		strings.Replace(fleet, `"team-2"`, `"team-1"`, 1),
		strings.Replace(fleet, `"team-2"`, `"feed"`, 1),
		strings.Replace(fleet, `"team-2"`, `""`, 1),
	} {
		s.refused(422, "validation_failed", "POST", "/_test/reset", "", "", body)
	}
	s.refused(409, "already_released", "POST", "/releases", "feed", "a", release)
	s.expect(204, "POST", "/_test/reset", "", "", fleet)
	// The day, the releases and the keys are all gone.
	s.expect(201, "POST", "/releases", "feed", "a", `{"package":"libz","version":"1.0.0","day":0}`)
}

func TestRetries(t *testing.T) {
	s := start(t)
	first := s.expect(201, "POST", "/releases", "feed", "a", release)
	s.post(201, "/releases", "feed", `{"package":"libz","version":"1.1.0","day":9}`)
	// A repeat is recognised before the day check, however the body is spelled.
	again := s.expect(201, "POST", "/releases", "feed", "a", ` {"day":2, "version":"1.0.0","package":"libz"} `)
	if again != first {
		t.Fatalf("repeat answered %s, first %s", again, first)
	}
	s.refused(409, "idempotency_key_reuse", "POST", "/releases", "feed", "a", `{"package":"libz","version":"2.0.0","day":9}`)
	s.refused(422, "validation_failed", "POST", "/releases", "feed", "a", `{}`)
	s.refused(409, "idempotency_key_reuse", "POST", "/releases", "feed", "a", `{"package":"libz","version":"2.0.0","day":1}`)

	// A refusal is remembered too.
	refusal := s.expect(422, "POST", "/releases", "feed", "bad", `{}`)
	s.expect(422, "POST", "/releases", "feed", "bad", `{}`)
	s.restart()
	if got := s.expect(201, "POST", "/releases", "feed", "a", release); got != first {
		t.Fatalf("after restart answered %s, first %s", got, first)
	}
	if got := s.expect(422, "POST", "/releases", "feed", "bad", `{}`); got != refusal {
		t.Fatalf("after restart answered %s, first %s", got, refusal)
	}
	s.refused(409, "already_released", "POST", "/releases", "feed", "new", `{"package":"libz","version":"1.1.0","day":9}`)
}

func TestConcurrentCopiesHaveOneEffect(t *testing.T) {
	s := start(t)
	var wg sync.WaitGroup
	answers := make([]string, 50)
	for i := range answers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, answers[i] = s.call("POST", "/releases", "feed", "same", release)
		}()
	}
	wg.Wait()
	for _, answer := range answers {
		if answer != answers[0] || !strings.Contains(answer, `"release"`) {
			t.Fatalf("answers differ: %s / %s", answer, answers[0])
		}
	}
}

func TestTokens(t *testing.T) {
	s := start(t)
	s.expect(201, "POST", "/releases", "feed", "a", release)
	s.post(403, "/tokens", "feed", `{"role":"feed","token":"feed-2","day":3}`)
	for _, body := range []string{
		`{"token":"x","day":3}`,
		`{"role":"feed","team_id":"t1","token":"x","day":3}`,
		`{"role":"ops","token":"x","day":3}`,
		`{"role":"feed","token":"","day":3}`,
	} {
		s.post(422, "/tokens", "ops", body)
	}
	s.refused(404, "not_found", "POST", "/tokens", "ops", "t", `{"team_id":"t9","token":"feed","day":3}`)
	s.refused(409, "token_taken", "POST", "/tokens", "ops", "u", `{"role":"feed","token":"team-1","day":3}`)
	s.post(200, "/tokens", "ops", `{"role":"feed","token":"feed-2","day":3}`)
	s.post(401, "/releases", "feed", release)
	// The caller keeps its keys under the new token.
	s.expect(201, "POST", "/releases", "feed-2", "a", release)
	s.refused(409, "token_taken", "POST", "/tokens", "ops", "v", `{"role":"feed","token":"feed","day":3}`)
	s.restart()
	s.post(401, "/releases", "feed", release)
	s.refused(409, "token_taken", "POST", "/tokens", "ops", "w", `{"team_id":"t1","token":"feed","day":3}`)
}

// Header bytes and percent-encoded paths need not be UTF-8, which the journal is.
func TestRetriesOutsideUTF8SurviveRestart(t *testing.T) {
	s := start(t)
	first := s.expect(201, "POST", "/releases", "feed", "caf\xe9", release)
	missing := s.expect(404, "POST", "/deployments/%ff/scans", "scan", "k\xff", `{}`)
	s.restart()
	if got := s.expect(201, "POST", "/releases", "feed", "caf\xe9", release); got != first {
		t.Fatalf("repeat answered %s", got)
	}
	if got := s.expect(404, "POST", "/deployments/%ff/scans", "scan", "k\xff", `{}`); got != missing {
		t.Fatalf("repeat answered %s", got)
	}
}
