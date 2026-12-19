package api_test

import (
	"strings"
	"testing"
)

const advisory = `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"1.2.0"}],"severity":75,"likelihood":120,"day":3}`

func TestAdvisories(t *testing.T) {
	s := start(t)
	for _, body := range []string{
		strings.Replace(advisory, `[{"introduced":"1.0.0","fixed":"1.2.0"}]`, `[]`, 1),
		strings.Replace(advisory, `[{"introduced":"1.0.0","fixed":"1.2.0"}]`, `[{"introduced":"1.0.0"}]`, 1),
		strings.Replace(advisory, `[{"introduced":"1.0.0","fixed":"1.2.0"}]`, `[{"introduced":"1.2.0","fixed":"1.2.0"}]`, 1),
		strings.Replace(advisory, `[{"introduced":"1.0.0","fixed":"1.2.0"}]`, `[{"introduced":null,"fixed":null,"x":1}]`, 1),
		strings.Replace(advisory, `"severity":75`, `"severity":101`, 1),
		strings.Replace(advisory, `"likelihood":120`, `"likelihood":1001`, 1),
		strings.Replace(advisory, `"A1"`, `"A/1"`, 1),
	} {
		s.post(422, "/advisories", "feed", body)
	}
	want := `{"advisory":{"advisory_id":"A1","ecosystem":"plain","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"1.2.0"}],"severity":75,"likelihood":120,"published_day":3,"exploited_day":null,"amended_day":null,"withdrawn_day":null}}`
	if got := s.post(201, "/advisories", "feed", advisory); got != want {
		t.Fatalf("published %s", got)
	}
	s.refused(409, "already_exists", "POST", "/advisories", "feed", "x", advisory)
	s.refused(404, "not_found", "POST", "/advisories/A2/exploited", "feed", "y", `{"day":1}`)
	s.refused(404, "not_found", "GET", "/advisories/A2", "ops", "", "")
	s.get(403, "/advisories/A1", "feed")
	got := s.post(200, "/advisories/A1/exploited", "feed", `{"day":9}`)
	if !strings.Contains(got, `"exploited_day":9`) || s.get(200, "/advisories/A1", "ops") != got {
		t.Fatalf("flagged %s", got)
	}
	s.refused(409, "already_exploited", "POST", "/advisories/A1/exploited", "feed", "z", `{"day":9}`)
	s.restart()
	if s.get(200, "/advisories/A1", "ops") != got {
		t.Fatal("advisory lost in restart")
	}
}

func TestScansAndChanges(t *testing.T) {
	s := start(t)
	s.post(201, "/releases", "feed", `{"package":"zlib","version":"1.0.0","day":0}`)
	s.post(201, "/releases", "feed", `{"package":"abc","version":"2.0.0","day":0}`)
	before := `{"deployment":{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0,3],"packages":[],"last_scan_day":null}}`
	if got := s.get(200, "/deployments/d1", "team-1"); got != before {
		t.Fatalf("new deployment %s", got)
	}
	s.get(404, "/deployments/d1", "team-2")
	s.get(404, "/deployments/d9", "ops")
	s.get(403, "/deployments/d1", "scan")

	scan := `{"day":4,"packages":[{"package":"zlib","version":"1.0.0"},{"package":"abc","version":"2.0.0"}]}`
	s.post(404, "/deployments/d9/scans", "scan", scan)
	s.post(422, "/deployments/d1/scans", "scan", `{"day":4,"packages":[{"package":"abc","version":"2.0.0"},{"package":"abc","version":"2.0.0"}]}`)
	s.refused(409, "unknown_release", "POST", "/deployments/d1/scans", "scan", "a", `{"day":4,"packages":[{"package":"abc","version":"9.0.0"}]}`)
	got := s.post(200, "/deployments/d1/scans", "scan", scan)
	if !strings.Contains(got, `"packages":[{"ecosystem":"plain","package":"abc","version":"2.0.0"},{"ecosystem":"plain","package":"zlib","version":"1.0.0"}],"last_scan_day":4`) {
		t.Fatalf("scanned %s", got)
	}

	for _, body := range []string{`{"day":5}`, `{"day":5,"criticality":0}`, `{"day":5,"windows":null}`, `{"day":5,"team_id":"t2","criticality":1}`} {
		s.post(422, "/deployments/d1/changes", "ops", body)
	}
	s.post(403, "/deployments/d1/changes", "team-1", `{"day":5,"criticality":5}`)
	s.post(200, "/deployments/d1/changes", "ops", `{"day":5,"criticality":5}`)
	got = s.post(200, "/deployments/d1/changes", "ops", `{"day":5,"windows":[4,1]}`)
	if !strings.Contains(got, `"criticality":5,"windows":[4,1]`) {
		t.Fatalf("changed %s", got)
	}
	s.restart()
	if s.get(200, "/deployments/d1", "ops") != got {
		t.Fatal("deployment lost in restart")
	}
	got = s.post(200, "/deployments/d1/scans", "scan", `{"day":6,"packages":[]}`)
	if !strings.Contains(got, `"packages":[],"last_scan_day":6`) {
		t.Fatalf("emptied %s", got)
	}
}
