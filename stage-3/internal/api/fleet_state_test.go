package api_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// exposed leaves both deployments running libz 1.0.0, exposed to A1 and A2,
// with 1.2.0 and 2.0.0 released.
func exposed(t *testing.T) *service {
	s := start(t)
	for _, v := range []string{"1.0.0", "1.2.0", "2.0.0"} {
		s.post(201, "/releases", "feed", `{"package":"libz","version":"`+v+`","day":0}`)
	}
	s.post(201, "/advisories", "feed", advisory)
	for _, d := range []string{"d1", "d2"} {
		s.post(200, "/deployments/"+d+"/scans", "scan", `{"day":4,"packages":[{"package":"libz","version":"1.0.0"}]}`)
	}
	s.post(201, "/advisories", "feed", `{"advisory_id":"A2","package":"libz","ranges":[{"introduced":null,"fixed":"2.0.0"}],"severity":95,"likelihood":0,"day":5}`)
	return s
}

type page struct {
	Exposures []struct {
		DeploymentID string `json:"deployment_id"`
		AdvisoryID   string `json:"advisory_id"`
		Version      string `json:"version"`
		OpenedDay    int    `json:"opened_day"`
		FixBy        int    `json:"fix_by"`
		Exploited    bool   `json:"exploited"`
		Overdue      bool   `json:"overdue"`
	} `json:"exposures"`
	HasMore bool `json:"has_more"`
}

func (s *service) exposures(query, token string) page {
	s.t.Helper()
	var p page
	if err := json.Unmarshal([]byte(s.get(200, "/exposures"+query, token)), &p); err != nil {
		s.t.Fatal(err)
	}
	return p
}

func (p page) names() string {
	var names []string
	for _, e := range p.Exposures {
		names = append(names, e.DeploymentID+"/"+e.AdvisoryID)
	}
	return strings.Join(names, " ")
}

func TestExposureListing(t *testing.T) {
	s := exposed(t)
	all := s.exposures("", "ops")
	if all.names() != "d1/A1 d1/A2 d2/A1 d2/A2" || all.HasMore {
		t.Fatalf("all: %s %v", all.names(), all.HasMore)
	}
	if first := all.Exposures[0]; first.OpenedDay != 4 || first.FixBy != 34 || first.Version != "1.0.0" || first.Exploited || first.Overdue {
		t.Fatalf("first: %+v", first)
	}
	for query, want := range map[string]struct {
		names string
		more  bool
	}{
		"?limit=1":                  {"d1/A1", true},
		"?limit=3&after=d1/A1":      {"d1/A2 d2/A1 d2/A2", false},
		"?limit=2&after=d1/A15":     {"d1/A2 d2/A1", true},
		"?after=d2/A2":              {"", false},
		"?after=d0/zz&limit=500":    {"d1/A1 d1/A2 d2/A1 d2/A2", false},
		"?deployment_id=d2":         {"d2/A1 d2/A2", false},
		"?deployment_id=d1&limit=2": {"d1/A1 d1/A2", false},
	} {
		if got := s.exposures(query, "ops"); got.names() != want.names || got.HasMore != want.more {
			t.Errorf("%s: %s %v", query, got.names(), got.HasMore)
		}
	}
	if got := s.exposures("", "team-2"); got.names() != "d2/A1 d2/A2" {
		t.Fatalf("team sees %s", got.names())
	}
	s.get(404, "/exposures?deployment_id=d1", "team-2")
	s.get(404, "/exposures?deployment_id=d9", "ops")
	s.get(422, "/exposures?deployment_id=d9&limit=0", "ops")
	for _, query := range []string{"?limit=501", "?limit=", "?limit=+1", "?after=d1", "?after=d1/A1/x", "?after=/A1"} {
		s.get(422, "/exposures"+query, "ops")
	}
	s.get(403, "/exposures", "feed")
}

func TestExposureLifeAndSummary(t *testing.T) {
	s := exposed(t)
	// d1 is weight 3*75 + 3*95, d2 is 5*75 + 5*95.
	want := `{"day":5,"open_exposures":4,"overdue":0,"exploited_open":0,"risk":1360}`
	if got := s.get(200, "/summary", "ops"); got != want {
		t.Fatalf("summary %s", got)
	}
	// Moving inside both ranges keeps the exposures and their days.
	s.post(201, "/releases", "feed", `{"package":"libz","version":"1.1.0","day":6}`)
	s.post(200, "/deployments/d1/scans", "scan", `{"day":20,"packages":[{"package":"libz","version":"1.1.0"}]}`)
	got := s.exposures("?deployment_id=d1", "ops")
	if got.Exposures[0].OpenedDay != 4 || got.Exposures[0].FixBy != 34 || got.Exposures[0].Version != "1.1.0" {
		t.Fatalf("kept: %+v", got.Exposures[0])
	}
	if !got.Exposures[1].Overdue { // A2's fix-by day is 12
		t.Fatalf("not overdue: %+v", got.Exposures[1])
	}
	// Leaving A1's range closes it; returning opens a new exposure.
	s.post(200, "/deployments/d1/scans", "scan", `{"day":21,"packages":[{"package":"libz","version":"1.2.0"}]}`)
	s.post(200, "/deployments/d1/scans", "scan", `{"day":22,"packages":[{"package":"libz","version":"1.0.0"}]}`)
	s.post(200, "/advisories/A1/exploited", "feed", `{"day":40}`)
	got = s.exposures("?deployment_id=d1", "ops")
	if got.Exposures[0].OpenedDay != 22 || got.Exposures[0].FixBy != 52 || !got.Exposures[0].Exploited {
		t.Fatalf("reopened: %+v", got.Exposures[0])
	}
	// d1: A1 3*75*10, A2 3*95*5. d2: A1 5*75*10*5, A2 5*95*5.
	want = `{"day":40,"open_exposures":4,"overdue":3,"exploited_open":2,"risk":24800}`
	if got := s.get(200, "/summary", "ops"); got != want {
		t.Fatalf("summary %s", got)
	}
}

func TestPlans(t *testing.T) {
	s := exposed(t)
	s.post(403, "/plans", "scan", `{"day":7,"slots":1}`)
	s.post(422, "/plans", "ops", `{"day":7,"slots":1001}`)
	// Day 7 is a Monday of the fleet's week: only d1's windows include day 7 (0).
	first := s.expect(201, "POST", "/plans", "ops", "p", `{"day":7,"slots":12}`)
	want := `{"plan":{"day":7,"slots":12,"upgrades":[{"deployment_id":"d1","ecosystem":"plain","package":"libz","version":"2.0.0"}]}}`
	if first != want {
		t.Fatalf("plan %s", first)
	}
	s.refused(409, "already_planned", "POST", "/plans", "ops", "q", `{"day":7,"slots":0}`)
	empty := s.post(201, "/plans", "ops", `{"day":9,"slots":12}`)
	if empty != `{"plan":{"day":9,"slots":12,"upgrades":[]}}` {
		t.Fatalf("plan %s", empty)
	}
	// A plan changes nothing a deployment runs.
	if s.exposures("", "ops").names() != "d1/A1 d1/A2 d2/A1 d2/A2" {
		t.Fatal("plan closed exposures")
	}
	s.restart()
	if got := s.expect(201, "POST", "/plans", "ops", "p", `{"day":7,"slots":12}`); got != first {
		t.Fatalf("repeat %s", got)
	}
	s.refused(409, "already_planned", "POST", "/plans", "ops", "r", `{"day":9,"slots":1}`)
}

// observe collects what every kind of read answers.
func (s *service) observe() []string {
	return []string{
		s.get(200, "/summary", "ops"),
		s.get(200, "/exposures", "ops"),
		s.get(200, "/deployments/d1", "ops"),
		s.get(200, "/deployments/d2", "team-2"),
		s.get(200, "/advisories/A1", "ops"),
		s.expect(201, "POST", "/plans", "ops", "p", `{"day":7,"slots":12}`),
		s.expect(201, "POST", "/releases", "feed", "r", `{"package":"abc","version":"1.0.0","day":7}`),
	}
}

func TestExportImportAndRestart(t *testing.T) {
	s := exposed(t)
	s.post(200, "/tokens", "ops", `{"role":"scanner","token":"scan-2","day":6}`)
	s.observe() // makes the plan and release that before and after repeat
	before := s.observe()
	exported := s.get(200, "/_test/export", "")

	// A client that parses and writes the document again changes its layout.
	var parsed any
	if err := json.Unmarshal([]byte(exported), &parsed); err != nil {
		t.Fatal(err)
	}
	rewritten, err := json.MarshalIndent(parsed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	other := start(t)
	for _, document := range []string{
		``, `{}`, `[]`, exported[:len(exported)-1], exported + `{}`,
		strings.Replace(exported, `"risk"`, `"r"`, 1) + " x",
		strings.Replace(exported, `"criticality":3`, `"criticality":4`, 1),
		strings.Replace(exported, `"format"`, `"extra":1,"format"`, 1),
		strings.Replace(exported, `"replies":["`, `"replies":["A`, 1),
		strings.Replace(exported, `"planned_days":[7]`, `"planned_days":[8]`, 1),
		strings.Replace(exported, "exposure-state-3", "exposure-state-2", 1),
	} {
		other.refused(422, "validation_failed", "POST", "/_test/import", "", "", document)
	}
	other.get(200, "/summary", "ops")

	for _, document := range []string{exported, string(rewritten)} {
		other.expect(204, "POST", "/_test/import", "", "", document)
		if got := other.observe(); !reflect.DeepEqual(got, before) {
			t.Fatalf("imported service differs:\n%v\n%v", got, before)
		}
		if again := other.get(200, "/_test/export", ""); again != exported {
			t.Fatalf("export differs:\n%s\n%s", again, exported)
		}
		other.post(401, "/deployments/d1/scans", "scan", `{"day":7,"packages":[]}`)
		other.refused(409, "token_taken", "POST", "/tokens", "ops", "t", `{"role":"feed","token":"scan","day":7}`)
		other.restart()
		if got := other.observe(); !reflect.DeepEqual(got, before) {
			t.Fatalf("restarted import differs:\n%v\n%v", got, before)
		}
	}
	s.restart()
	if again := s.get(200, "/_test/export", ""); again != exported {
		t.Fatalf("export differs after restart:\n%s\n%s", again, exported)
	}
}

// Replies are kept compressed, many to a block: a retry must get its own bytes
// back from a finished block and from the one still being filled.
func TestRetriesFromManyBlocksOfReplies(t *testing.T) {
	s := exposed(t)
	const releases = 1500 // several blocks, and part of another
	answers := make([]string, releases)
	release := func(s *service, i int) string {
		body := fmt.Sprintf(`{"package":"p%d","version":"1.0.0","day":6}`, i)
		return s.expect(201, "POST", "/releases", "feed", fmt.Sprintf("many-%d", i), body)
	}
	for i := range answers {
		answers[i] = release(s, i)
	}
	check := func(what string, s *service) {
		t.Helper()
		for i, want := range answers {
			if got := release(s, i); got != want {
				t.Fatalf("%s: retry %d got %s, want %s", what, i, got, want)
			}
		}
	}
	check("running", s)
	exported := s.get(200, "/_test/export", "")
	if got := strings.Count(exported[strings.Index(exported, `"replies":`):], `","`); got < 2 {
		t.Fatalf("%d blocks after the first, want several", got)
	}

	other := start(t)
	other.expect(204, "POST", "/_test/import", "", "", exported)
	check("imported", other)
	if again := other.get(200, "/_test/export", ""); again != exported {
		t.Fatal("an imported service exports something else")
	}
	other.restart()
	check("imported and restarted", other)
	s.restart()
	check("restarted", s)
}

// The package lists a past is read from are kept in blocks too: each day must
// find its own list again after an import.
func TestPastListsFromManyBlocks(t *testing.T) {
	s := exposed(t)
	const packages, days = 10, 600 // some 8 blocks of lists
	name := func(i int) string { return strings.Repeat("p", 63) + fmt.Sprint(i) }
	for i := range packages {
		for _, version := range []string{"1.0.0", "2.0.0"} {
			s.post(201, "/releases", "feed", fmt.Sprintf(`{"package":%q,"version":%q,"day":6}`, name(i), version))
		}
	}
	for day := range days {
		var list []string
		for i := range packages {
			// The day, in binary, picks the versions, so that no two days agree.
			list = append(list, fmt.Sprintf(`{"package":%q,"version":"%d.0.0"}`, name(i), 1+day>>i&1))
		}
		s.post(200, "/deployments/d1/scans", "scan", fmt.Sprintf(`{"day":%d,"packages":[%s]}`, 7+day, strings.Join(list, ",")))
	}
	on := func(s *service, day int) string {
		return s.get(200, fmt.Sprintf("/deployments/d1?as_of=%d", day), "ops")
	}
	answers := make([]string, days)
	for day := range answers {
		answers[day] = on(s, 7+day)
	}

	exported := s.get(200, "/_test/export", "")
	other := start(t)
	other.expect(204, "POST", "/_test/import", "", "", exported)
	for day, want := range answers {
		if got := on(other, 7+day); got != want {
			t.Fatalf("day %d after an import: got %s, want %s", 7+day, got, want)
		}
	}
	if again := other.get(200, "/_test/export", ""); again != exported {
		t.Fatal("an imported service exports something else")
	}
}

// An edit that a decoder would overlook still makes a document one this service
// did not produce.
func TestImportRefusesEditsADecoderOverlooks(t *testing.T) {
	s := exposed(t)
	s.post(200, "/tokens", "ops", `{"role":"scanner","token":"scan-2","day":6}`)
	exported := s.get(200, "/_test/export", "")
	fresh := start(t)
	empty := fresh.get(200, "/_test/export", "")

	edit := func(document, old, new string) string {
		t.Helper()
		if !strings.Contains(document, old) {
			t.Fatalf("no %s in %s", old, document)
		}
		return strings.Replace(document, old, new, 1)
	}
	for _, document := range []string{
		edit(exported, `"day":`, `"Day":`),
		edit(exported, `"day":`, `"day":6,"day":`),
		edit(exported, `"format":`, `"format":"exposure-state-2","format":`),
		edit(exported, `,"exploited_day":null`, ``),
		edit(exported, `"criticality":`, `"freezes":[],"criticality":`),
		edit(exported, `"criticality":`, `"yanked_day":null,"criticality":`),
		edit(exported, `"state":{`, `"state":{"planned_days":[],`),
		edit(empty, `"replies":[]`, `"replies":null`),
		edit(empty, `,"replies":[]`, ``),
	} {
		s.refused(422, "validation_failed", "POST", "/_test/import", "", "", document)
	}
	// Other escapes and another order of members say the same.
	s.expect(204, "POST", "/_test/import", "", "", edit(exported, `"day":`, `"\u0064ay":`))
}
