package api_test

import (
	"strings"
	"testing"
)

// exposedService has d1 exposed to A1 (severity 75, so to be fixed by day 34)
// and d2 running the fixed release.
func exposedService(t *testing.T) *service {
	t.Helper()
	s := start(t)
	s.post(201, "/releases", "feed", `{"package":"libz","version":"1.0.0","day":0}`)
	s.post(201, "/releases", "feed", `{"package":"libz","version":"1.2.0","day":0}`)
	s.post(201, "/advisories", "feed", advisory)
	s.post(200, "/deployments/d1/scans", "scan", `{"day":4,"packages":[{"package":"libz","version":"1.0.0"}]}`)
	s.post(200, "/deployments/d2/scans", "scan", `{"day":4,"packages":[{"package":"libz","version":"1.2.0"}]}`)
	return s
}

const acceptance = `{"deployment_id":"d1","advisory_id":"A1","until":40,"day":12}`

func TestAcceptancesAreRefused(t *testing.T) {
	s := exposedService(t)
	s.post(401, "/acceptances", "nobody", acceptance)
	s.post(403, "/acceptances", "feed", acceptance)
	s.post(403, "/acceptances", "scan", acceptance)
	for _, body := range []string{
		`{"deployment_id":"d1","advisory_id":"A1","day":12}`,
		`{"deployment_id":"d1","advisory_id":"A1","until":40}`,
		`{"advisory_id":"A1","until":40,"day":12}`,
		`{"deployment_id":"d1","until":40,"day":12}`,
		strings.Replace(acceptance, `"until":40`, `"until":11`, 1),
		strings.Replace(acceptance, `"until":40`, `"until":40.5`, 1),
		strings.Replace(acceptance, `"day":12`, `"day":12,"from":12`, 1),
		strings.Replace(acceptance, `"A1"`, `7`, 1),
	} {
		s.post(422, "/acceptances", "ops", body)
	}
	s.refused(409, "stale_time", "POST", "/acceptances", "ops", "a", strings.Replace(acceptance, `"day":12`, `"day":3`, 1))
	s.refused(404, "not_found", "POST", "/acceptances", "ops", "b", strings.Replace(acceptance, `"d1"`, `"d9"`, 1))
	s.refused(404, "not_found", "POST", "/acceptances", "team-2", "c", acceptance)
	s.refused(409, "not_exposed", "POST", "/acceptances", "ops", "d", strings.Replace(acceptance, `"d1"`, `"d2"`, 1))
	s.refused(409, "not_exposed", "POST", "/acceptances", "ops", "e", strings.Replace(acceptance, `"A1"`, `"A9"`, 1))
}

func TestAnAcceptedExposure(t *testing.T) {
	s := exposedService(t)
	want := `{"acceptance":{"deployment_id":"d1","advisory_id":"A1","from":12,"until":40}}`
	if got := s.expect(201, "POST", "/acceptances", "team-1", "once", acceptance); got != want {
		t.Fatalf("accepted %s", got)
	}
	s.refused(409, "idempotency_key_reuse", "POST", "/acceptances", "team-1", "once", strings.Replace(acceptance, "40", "41", 1))
	// Move on past the fix-by day, while the acceptance still holds.
	s.post(201, "/releases", "feed", `{"package":"libz","version":"1.3.0","day":36}`)

	check := func(path, want string) {
		t.Helper()
		if got := s.get(200, path, "ops"); !strings.Contains(got, want) {
			t.Fatalf("%s: %s, want %s", path, got, want)
		}
	}
	reads := func() {
		t.Helper()
		check("/exposures", `"overdue":false,"via":["libz"],"accepted_until":40`)
		check("/exposures?as_of=11", `"accepted_until":null`)
		check("/exposures?as_of=12", `"accepted_until":40`)
		check("/summary", `"open_exposures":1`)
		check("/summary", `"overdue":0,"exploited_open":0,"risk":0`)
		check("/summary?as_of=11", `"risk":225`)
	}
	reads()
	s.restart()
	reads()
	if got := s.expect(201, "POST", "/acceptances", "team-1", "once", acceptance); got != want {
		t.Fatalf("repeated %s", got)
	}
	exported := s.get(200, "/_test/export", "")
	s.expect(204, "POST", "/_test/reset", "", "", fleet)
	s.expect(204, "POST", "/_test/import", "", "", exported)
	reads()

	// It belongs to the deployment and advisory, so it covers a reopening.
	s.post(200, "/deployments/d1/scans", "scan", `{"day":37,"packages":[{"package":"libz","version":"1.2.0"}]}`)
	s.refused(409, "not_exposed", "POST", "/acceptances", "ops", "gone", strings.Replace(acceptance, `"day":12`, `"day":37`, 1))
	s.post(200, "/deployments/d1/scans", "scan", `{"day":38,"packages":[{"package":"libz","version":"1.0.0"}]}`)
	check("/exposures", `"accepted_until":40`)

	// A shorter one made later does not cut it short; a longer one extends it.
	s.post(201, "/acceptances", "ops", `{"deployment_id":"d1","advisory_id":"A1","until":38,"day":38}`)
	check("/exposures", `"accepted_until":40`)
	s.post(201, "/acceptances", "ops", `{"deployment_id":"d1","advisory_id":"A1","until":41,"day":38}`)
	check("/exposures", `"accepted_until":41`)

	s.post(201, "/releases", "feed", `{"package":"libz","version":"1.4.0","day":80}`)
	check("/exposures", `"accepted_until":null`)
	check("/exposures?as_of=40", `"accepted_until":41`)
}
