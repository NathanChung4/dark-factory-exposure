package api_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"exposure/internal/store"
)

func TestRequires(t *testing.T) {
	s := start(t)
	release := func(body string) string { return s.post(201, "/releases", "feed", body) }

	// The record always lists what it requires, and keeps the text of ranges.
	if got := release(`{"ecosystem":"wren","package":"libz","version":"1.0.0","day":0}`); !strings.Contains(got, `"requires":[]`) {
		t.Errorf("release without requirements: %s", got)
	}
	got := release(`{"ecosystem":"wren","package":"app","version":"1.0.0","day":0,"requires":[{"package":"libz","range":{"introduced":"1.0.0+a","fixed":null}},{"package":"later","range":{"introduced":null,"fixed":"2.0.0"}}]}`)
	if !strings.Contains(got, `"requires":[{"package":"libz","range":{"introduced":"1.0.0+a","fixed":null}},{"package":"later","range":{"introduced":null,"fixed":"2.0.0"}}]`) {
		t.Errorf("release with requirements: %s", got)
	}

	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = `{"package":"p` + string(rune('a'+i)) + `","range":{"introduced":null,"fixed":null}}`
	}
	before := s.get(200, "/_test/export", "")
	for _, requires := range []string{
		`null`, `{}`, `[null]`, `[{}]`,
		`[` + strings.Join(eleven, ",") + `]`,
		`[{"package":"bad","range":{"introduced":null,"fixed":null}}]`, // its own package
		`[{"package":"x","range":{"introduced":null,"fixed":null}},{"package":"x","range":{"introduced":"1.0.0","fixed":null}}]`,
		`[{"package":"x","ecosystem":"wren","range":{"introduced":null,"fixed":null}}]`,
		`[{"package":"x"}]`,
		`[{"package":"x","range":{"introduced":null}}]`,
		`[{"package":"x","range":{"introduced":"2.0.0","fixed":"2.0.0"}}]`,
		`[{"package":"x","range":{"introduced":"not a version","fixed":null}}]`,
		`[{"package":"X","range":{"introduced":null,"fixed":null}}]`,
	} {
		body := `{"ecosystem":"wren","package":"bad","version":"1.0.0","day":1,"requires":` + requires + `}`
		s.refused(422, "validation_failed", "POST", "/releases", "feed", "bad"+requires, body)
	}
	// Refusals are remembered, but release nothing and move no day.
	if after := s.get(200, "/summary", "ops"); !strings.Contains(after, `"day":0`) {
		t.Errorf("a refusal moved the day: %s, was %s", after, before)
	}
	s.refused(422, "validation_failed", "POST", "/yanks", "feed", "y", `{"ecosystem":"wren","package":"libz","version":"1.0.0","day":0,"requires":[]}`)
}

func via(t *testing.T, s *service, query string) map[string][]string {
	t.Helper()
	var page struct{ Exposures []store.Exposure }
	if err := json.Unmarshal([]byte(s.get(200, "/exposures"+query, "ops")), &page); err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, e := range page.Exposures {
		got[e.DeploymentID+" "+e.Package] = e.Via
	}
	return got
}

func TestVia(t *testing.T) {
	s := start(t)
	release := func(pkg, version, requires string) {
		s.post(201, "/releases", "feed", `{"package":"`+pkg+`","version":"`+version+`","day":0,"requires":[`+requires+`]}`)
	}
	needs := func(pkg, fixed string) string {
		return `{"package":"` + pkg + `","range":{"introduced":null,"fixed":` + fixed + `}}`
	}
	release("libz", "1.0.0", "")
	// api's range does not hold for the libz it runs, and counts all the same.
	release("mid", "1.0.0", needs("libz", `null`))
	release("web", "1.0.0", needs("mid", `null`))
	release("api", "1.0.0", needs("mid", `null`)+","+needs("libz", `"0.5.0"`))
	// ring-a and ring-b require each other with nothing above them.
	release("ring-a", "1.0.0", needs("ring-b", `null`))
	release("ring-b", "1.0.0", needs("ring-a", `null`))
	release("alone", "1.0.0", needs("absent", `null`))
	for i, pkg := range []string{"libz", "mid", "web", "api", "ring-a", "ring-b", "alone"} {
		s.post(201, "/advisories", "feed", `{"advisory_id":"A`+string(rune('1'+i))+`","package":"`+pkg+`","ranges":[{"introduced":null,"fixed":null}],"severity":50,"likelihood":0,"day":1}`)
	}
	var packages []string
	for _, pkg := range []string{"web", "libz", "mid", "api", "ring-a", "ring-b", "alone"} {
		packages = append(packages, `{"package":"`+pkg+`","version":"1.0.0"}`)
	}
	s.post(200, "/deployments/d1/scans", "scan", `{"day":2,"packages":[`+strings.Join(packages, ",")+`]}`)
	s.post(200, "/deployments/d2/scans", "scan", `{"day":2,"packages":[{"package":"libz","version":"1.0.0"}]}`)

	want := map[string][]string{
		"d1 libz":   {"api", "web"},
		"d1 mid":    {"api", "web"},
		"d1 web":    {"web"},
		"d1 api":    {"api"},
		"d1 ring-a": {},
		"d1 ring-b": {},
		"d1 alone":  {"alone"},
		"d2 libz":   {"libz"},
	}
	if got := via(t, s, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("via %v, want %v", got, want)
	}
	other := start(t)
	other.expect(204, "POST", "/_test/import", "", "", s.get(200, "/_test/export", ""))
	s.restart()
	for _, service := range []*service{s, other} {
		if got := via(t, service, ""); !reflect.DeepEqual(got, want) {
			t.Errorf("after a restart or import: via %v, want %v", got, want)
		}
	}
}
