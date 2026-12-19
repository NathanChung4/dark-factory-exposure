package api_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// advised has libz at three versions, A1 published on day 3 over [1.0.0, 1.2.0)
// with severity 75, and d1 running 1.0.0 since day 4.
func advised(t *testing.T) *service {
	s := start(t)
	for _, v := range []string{"1.0.0", "1.2.0", "2.0.0"} {
		s.post(201, "/releases", "feed", `{"package":"libz","version":"`+v+`","day":0}`)
	}
	s.post(201, "/advisories", "feed", advisory)
	s.scanned(4, "1.0.0")
	return s
}

func (s *service) scanned(day int, version string) string {
	s.t.Helper()
	body := `{"day":` + strconv.Itoa(day) + `,"packages":[{"package":"libz","version":"` + version + `"}]}`
	return s.post(200, "/deployments/d1/scans", "scan", body)
}

// opened returns "advisory@opened_day/fix_by" for each exposure a read lists.
func (s *service) opened(query string) string {
	s.t.Helper()
	var listed []string
	for _, e := range s.exposures(query, "ops").Exposures {
		listed = append(listed, e.AdvisoryID+"@"+strconv.Itoa(e.OpenedDay)+"/"+strconv.Itoa(e.FixBy))
	}
	return strings.Join(listed, " ")
}

func (s *service) wants(query, listed string) {
	s.t.Helper()
	if got := s.opened(query); got != listed {
		s.t.Errorf("/exposures%s lists %q, want %q", query, got, listed)
	}
}

func TestAmendmentsAndWithdrawals(t *testing.T) {
	s := advised(t)
	const path = "/advisories/A1/amendments"
	for _, body := range []string{
		`{"day":6}`, `{"day":6,"ranges":null}`, `{"day":6,"severity":null}`, `{"day":6,"ranges":[]}`,
		`{"day":6,"severity":101}`, `{"day":6,"severity":50,"likelihood":1}`, `{"ranges":[{"introduced":null,"fixed":null}]}`,
		`{"day":6,"ranges":[{"introduced":"2","fixed":"1"}]}`,
	} {
		s.post(422, path, "feed", body)
	}
	s.post(403, path, "ops", `{"day":6,"severity":50}`)
	s.post(404, "/advisories/none/amendments", "feed", `{"day":6,"severity":50}`)
	s.refused(409, "stale_time", "POST", path, "feed", "a", `{"day":3,"severity":50}`)

	// A new severity moves the fix-by day of an exposure that stays open, on the
	// days from the amendment on.
	got := s.post(200, path, "feed", `{"day":6,"severity":95}`)
	want := `{"advisory":{"advisory_id":"A1","ecosystem":"plain","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"1.2.0"}],"severity":95,"likelihood":120,"published_day":3,"exploited_day":null,"amended_day":6,"withdrawn_day":null}}`
	if got != want {
		t.Fatalf("amended %s", got)
	}
	s.wants("", "A1@4/11")
	s.wants("?as_of=5", "A1@4/34")

	// One that stops covering closes the exposure; covering again reopens it.
	s.post(200, path, "feed", `{"day":8,"ranges":[{"introduced":"1.2.0","fixed":null}]}`)
	s.wants("", "")
	s.post(200, path, "feed", `{"day":9,"ranges":[{"introduced":null,"fixed":null}]}`)
	s.wants("", "A1@9/16")
	s.wants("?as_of=8", "")
	s.wants("?as_of=7", "A1@4/11")

	const withdrawal = "/advisories/A1/withdrawal"
	s.post(422, withdrawal, "feed", `{"day":10,"severity":1}`)
	s.post(403, withdrawal, "scan", `{"day":10}`)
	got = s.post(200, withdrawal, "feed", `{"day":10}`)
	if !strings.Contains(got, `"withdrawn_day":10`) || !strings.Contains(got, `"severity":95`) || s.get(200, "/advisories/A1", "ops") != got {
		t.Fatalf("withdrawn %s", got)
	}
	s.wants("", "")
	s.wants("?as_of=9", "A1@9/16")
	s.refused(409, "withdrawn", "POST", withdrawal, "feed", "b", `{"day":10}`)
	s.refused(409, "withdrawn", "POST", path, "feed", "c", `{"day":10,"severity":1}`)
	s.refused(409, "withdrawn", "POST", "/advisories/A1/exploited", "feed", "d", `{"day":10}`)
	s.refused(409, "already_exists", "POST", "/advisories", "feed", "e", strings.Replace(advisory, `"day":3`, `"day":10`, 1))
	s.scanned(11, "1.0.0")
	s.wants("", "")
}

func TestExploitedSince(t *testing.T) {
	s := advised(t)
	const path = "/advisories/A1/exploited"
	s.scanned(9, "1.0.0")
	for _, body := range []string{`{"day":9,"since":null}`, `{"day":9,"since":10}`, `{"day":9,"since":-1}`, `{"day":9,"since":"4"}`} {
		s.post(422, path, "feed", body)
	}
	s.refused(409, "before_publication", "POST", path, "feed", "a", `{"day":9,"since":2}`)
	exploited := func(query string) bool {
		return s.exposures(query, "ops").Exposures[0].Exploited
	}
	if exploited("?as_of=7") {
		t.Fatal("exploited before the flag")
	}
	got := s.post(200, path, "feed", `{"day":9,"since":5}`)
	if !strings.Contains(got, `"exploited_day":5`) {
		t.Fatalf("flagged %s", got)
	}
	if !exploited("") || !exploited("?as_of=5") || exploited("?as_of=4") || exploited("?as_of=7&known=8") || !exploited("?as_of=7&known=9") {
		t.Fatal("exploited on the wrong days")
	}
	// Flagged already comes before too early (D39).
	s.refused(409, "already_exploited", "POST", path, "feed", "b", `{"day":9,"since":2}`)
}

func TestLateScans(t *testing.T) {
	s := advised(t)
	s.scanned(30, "1.0.0")
	s.wants("", "A1@4/34")

	s.refused(409, "stale_time", "POST", "/deployments/d1/scans", "scan", "a", `{"day":15,"packages":[]}`)
	s.refused(409, "stale_time", "POST", "/deployments/d1/changes", "ops", "b", `{"day":29,"criticality":2}`)

	// A scan of day 16 changes what d1 ran only until the scan of day 30, and
	// the exposure reopens then.
	answer := s.scanned(16, "1.2.0")
	if !strings.Contains(answer, `"version":"1.0.0"`) || !strings.Contains(answer, `"last_scan_day":30`) {
		t.Fatalf("a late scan answers %s", answer)
	}
	s.wants("", "A1@30/60")
	s.wants("?as_of=29", "")
	s.wants("?as_of=15", "A1@4/34")
	// The late scan arrived on day 30: at the end of day 29 nothing was known of
	// it.
	s.wants("?as_of=29&known=29", "A1@4/34")
	s.wants("?as_of=29&known=30", "")
	if got := s.get(200, "/deployments/d1?as_of=20", "ops"); !strings.Contains(got, `"version":"1.2.0"`) || !strings.Contains(got, `"last_scan_day":16`) {
		t.Fatalf("day 20 %s", got)
	}

	s.scanned(31, "1.0.0")
	s.scanned(17, "1.0.0") // late, and known from day 31 on
	s.wants("?as_of=16", "")
	s.wants("?as_of=17", "A1@17/47")
	s.wants("?as_of=17&known=30", "")
	s.wants("?as_of=17&known=31", "A1@17/47")

	var sum struct {
		Open int `json:"open_exposures"`
	}
	for query, open := range map[string]int{"?as_of=17&known=30": 0, "?as_of=17": 1} {
		if err := json.Unmarshal([]byte(s.get(200, "/summary"+query, "ops")), &sum); err != nil || sum.Open != open {
			t.Errorf("/summary%s counts %d open, want %d (%v)", query, sum.Open, open, err)
		}
	}
}

func TestKnownIsRefused(t *testing.T) {
	s := advised(t)
	s.scanned(9, "1.0.0")
	for _, query := range []string{
		"?known=5", "?as_of=5&known=4", "?as_of=5&known=10", "?as_of=5&known=", "?as_of=5&known=x",
		"?as_of=5&known=-6", "?as_of=99&known=5",
	} {
		s.refused(422, "validation_failed", "GET", "/exposures"+query, "ops", "", "")
		s.refused(422, "validation_failed", "GET", "/summary"+query, "ops", "", "")
	}
	s.get(200, "/exposures?as_of=5&known=5", "team-1")
	s.get(200, "/exposures?as_of=9&known=9", "ops")
	s.get(200, "/deployments/d1?known=x", "ops")
}
