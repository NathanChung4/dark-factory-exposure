package api_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The paths whose answer at the end of a day is read again later.
var pastReads = []string{
	"/summary", "/exposures", "/exposures?limit=1", "/exposures?limit=1&after=d1/A1",
	"/exposures?deployment_id=d2", "/exposures?ecosystem=plain", "/exposures?ecosystem=wren",
	"/deployments/d1", "/deployments/d2",
}

func asOf(path string, day int) string {
	join := "?"
	if strings.Contains(path, "?") {
		join = "&"
	}
	return fmt.Sprint(path, join, "as_of=", day)
}

// TestPastAnswersStay plays days with several changes each, notes what every
// read says at the end of each day, and reads all of them again later.
func TestPastAnswersStay(t *testing.T) {
	s := start(t)
	for _, v := range []string{"1.0.0", "2.0.0"} {
		s.post(201, "/releases", "feed", `{"package":"libz","version":"`+v+`","day":0}`)
		s.post(201, "/releases", "feed", `{"package":"app","version":"`+v+`","day":0,"requires":[{"package":"libz","range":{"introduced":null,"fixed":null}}]}`)
	}
	advisory := func(id, pkg string, severity, day int) {
		s.post(201, "/advisories", "feed", fmt.Sprintf(`{"advisory_id":%q,"package":%q,"ranges":[{"introduced":null,"fixed":"2.0.0"}],"severity":%d,"likelihood":0,"day":%d}`, id, pkg, severity, day))
	}
	scan := func(deployment string, day int, running ...string) {
		var list []string
		for _, entry := range running {
			pkg, version, _ := strings.Cut(entry, "@")
			list = append(list, `{"package":"`+pkg+`","version":"`+version+`"}`)
		}
		s.post(200, "/deployments/"+deployment+"/scans", "scan", fmt.Sprintf(`{"day":%d,"packages":[%s]}`, day, strings.Join(list, ",")))
	}

	var ends []map[string]string
	endDay := func(day int) {
		// Days without requests look like the one before, but for the day.
		for len(ends) <= day {
			ends = append(ends, nil)
		}
		ends[day] = map[string]string{}
		for _, path := range pastReads {
			ends[day][path] = s.get(200, path, "ops")
		}
	}

	endDay(0)
	advisory("A1", "libz", 95, 1)
	scan("d1", 1, "libz@1.0.0", "app@1.0.0")
	scan("d2", 1, "libz@1.0.0")
	endDay(1)
	// Closed and opened again on one day: a new opened_day from that day on.
	scan("d1", 3, "libz@2.0.0", "app@1.0.0")
	scan("d1", 3, "libz@1.0.0", "app@1.0.0")
	// Opened and closed on one day: never shows.
	scan("d2", 3)
	advisory("A2", "app", 40, 3)
	scan("d2", 3, "app@1.0.0")
	scan("d2", 3, "libz@2.0.0")
	s.post(200, "/deployments/d1/changes", "ops", `{"day":3,"criticality":1}`)
	s.post(200, "/deployments/d1/changes", "ops", `{"day":3,"criticality":5,"windows":[2,4]}`)
	endDay(3)
	s.post(200, "/advisories/A1/exploited", "feed", `{"day":12}`)
	s.post(200, "/deployments/d2/changes", "ops", `{"day":12,"criticality":2}`)
	endDay(12)
	scan("d1", 40, "libz@2.0.0")
	scan("d2", 40, "libz@1.0.0")
	endDay(40)
	s.post(200, "/deployments/d1/changes", "ops", `{"day":41,"criticality":4}`)
	endDay(41)

	check := func(s *service, label string) {
		t.Helper()
		for day, reads := range ends {
			if reads == nil {
				continue
			}
			for path, want := range reads {
				if got := s.get(200, asOf(path, day), "ops"); got != want {
					t.Errorf("%s: %s\n got %s\nwant %s", label, asOf(path, day), got, want)
				}
			}
		}
		// A day without requests: as the last one, with its own figures.
		var summary struct{ Day, Overdue int }
		if err := json.Unmarshal([]byte(s.get(200, "/summary?as_of=20", "ops")), &summary); err != nil {
			t.Fatal(err)
		}
		if summary.Day != 20 || summary.Overdue == 0 {
			t.Errorf("%s: day 20 is %+v", label, summary)
		}
	}
	check(s, "as played")
	exported := s.get(200, "/_test/export", "")
	s.restart()
	check(s, "after a restart")
	other := start(t)
	other.expect(204, "POST", "/_test/import", "", "", exported)
	check(other, "after an import")
	if got := other.get(200, "/_test/export", ""); got != exported {
		t.Error("the export of the imported state differs")
	}
}

func TestAsOfRefusals(t *testing.T) {
	s := exposed(t)
	s.post(200, "/tokens", "ops", `{"role":"scanner","token":"scan-2","day":6}`)
	for _, value := range []string{"", "-1", "-0", "+1", "1.0", "a", "7", "99999999999999999999"} {
		for _, path := range []string{"/summary", "/exposures", "/deployments/d1"} {
			s.refused(422, "validation_failed", "GET", path+"?as_of="+strings.ReplaceAll(value, "+", "%2B"), "ops", "", "")
		}
	}
	for _, path := range []string{"/summary?as_of=0", "/summary?as_of=6", "/exposures?as_of=06", "/deployments/d1?as_of=0"} {
		s.get(200, path, "ops")
	}
	// Query refusals come before a deployment_id that names nothing; an unknown
	// deployment in the path comes before them.
	s.refused(422, "validation_failed", "GET", "/exposures?deployment_id=nope&as_of=99", "ops", "", "")
	s.refused(404, "not_found", "GET", "/exposures?deployment_id=nope&as_of=1", "ops", "", "")
	s.refused(404, "not_found", "GET", "/deployments/nope?as_of=99", "ops", "", "")
	// A team reads the past of what it may read now.
	s.get(200, "/deployments/d2?as_of=3", "team-2")
	s.refused(404, "not_found", "GET", "/deployments/d1?as_of=3", "team-2", "", "")
}
