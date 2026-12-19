package api_test

import (
	"fmt"
	"strings"
	"testing"
)

func (s *service) release(ecosystem, name, version string, day int) string {
	s.t.Helper()
	return s.post(201, "/releases", "feed",
		fmt.Sprintf(`{"ecosystem":%q,"package":%q,"version":%q,"day":%d}`, ecosystem, name, version, day))
}

func TestEcosystemsKeepPackagesApart(t *testing.T) {
	s := start(t)
	s.release("heron", "libz", "2.0", 0)
	s.release("crane", "libz", "2.0", 0)
	s.release("wren", "libz", "2.0.0", 0)
	for _, body := range []string{
		`{"ecosystem":null,"package":"libz","version":"1.0.0","day":0}`,
		`{"ecosystem":"","package":"libz","version":"1.0.0","day":0}`,
		`{"ecosystem":"Plain","package":"libz","version":"1.0.0","day":0}`,
		`{"ecosystem":"plain","package":"libz","version":"2.0","day":0}`,
		`{"ecosystem":"heron","package":"libz","version":"` + strings.Repeat("1", 65) + `","day":0}`,
	} {
		s.post(422, "/releases", "feed", body)
	}
	// The same version written another way is already released.
	s.refused(409, "already_released", "POST", "/releases", "feed", "a", `{"ecosystem":"heron","package":"libz","version":"2.0.0","day":0}`)

	s.post(201, "/advisories", "feed", `{"advisory_id":"H1","ecosystem":"heron","package":"libz","ranges":[{"introduced":"1.0","fixed":"2.1"}],"severity":50,"likelihood":0,"day":1}`)
	s.post(422, "/advisories", "feed", `{"advisory_id":"H2","ecosystem":"heron","package":"libz","ranges":[{"introduced":"2.0","fixed":"2.0.0"}],"severity":50,"likelihood":0,"day":1}`)
	// A scan lists each package of an ecosystem once, and keeps the text it wrote.
	s.post(422, "/deployments/d1/scans", "scan", `{"day":2,"packages":[{"package":"libz","version":"1.0.0"},{"ecosystem":"plain","package":"libz","version":"1.0.0"}]}`)
	got := s.post(200, "/deployments/d1/scans", "scan", `{"day":2,"packages":[{"ecosystem":"wren","package":"libz","version":"2.0.0+b"},{"ecosystem":"heron","package":"libz","version":"2.0.0.0"},{"ecosystem":"crane","package":"libz","version":"0:2.0-0"}]}`)
	want := `"packages":[{"ecosystem":"crane","package":"libz","version":"0:2.0-0"},{"ecosystem":"heron","package":"libz","version":"2.0.0.0"},{"ecosystem":"wren","package":"libz","version":"2.0.0+b"}]`
	if !strings.Contains(got, want) {
		t.Fatalf("scanned %s", got)
	}
	all := s.exposures("", "ops")
	if all.names() != "d1/H1" || all.Exposures[0].Version != "2.0.0.0" {
		t.Fatalf("exposures %+v", all)
	}
	for query, want := range map[string]string{
		"?ecosystem=heron": "d1/H1", "?ecosystem=crane": "", "?ecosystem=plain&deployment_id=d1": "",
		"?ecosystem=heron&after=d1/H0&limit=1": "d1/H1", "?ecosystem=heron&after=d1/H1": "",
	} {
		if got := s.exposures(query, "ops"); got.names() != want || got.HasMore {
			t.Errorf("%s: %s", query, got.names())
		}
	}
	for _, query := range []string{"?ecosystem=", "?ecosystem=Heron", "?ecosystem=npm&deployment_id=d9"} {
		s.get(422, "/exposures"+query, "ops")
	}
}

func TestYanks(t *testing.T) {
	s := start(t)
	s.release("heron", "libz", "2.0", 0)
	yank := `{"ecosystem":"heron","package":"libz","version":"2.0.0","day":9}`
	s.post(403, "/yanks", "ops", yank)
	s.refused(422, "validation_failed", "POST", "/yanks", "feed", "", yank)
	s.post(422, "/yanks", "feed", `{"ecosystem":"heron","package":"libz","day":9}`)
	s.refused(409, "unknown_release", "POST", "/yanks", "feed", "a", `{"package":"libz","version":"2.0.0","day":9}`)
	got := s.expect(200, "POST", "/yanks", "feed", "y", yank)
	if got != `{"yank":{"ecosystem":"heron","package":"libz","version":"2.0","day":9}}` {
		t.Fatalf("yanked %s", got)
	}
	s.refused(409, "stale_time", "POST", "/yanks", "feed", "b", strings.Replace(yank, `"day":9`, `"day":8`, 1))
	s.refused(409, "already_yanked", "POST", "/yanks", "feed", "c", yank)
	s.refused(409, "already_released", "POST", "/releases", "feed", "d", `{"ecosystem":"heron","package":"libz","version":"2","day":9}`)
	s.post(200, "/deployments/d1/scans", "scan", `{"day":9,"packages":[{"ecosystem":"heron","package":"libz","version":"2"}]}`)
	s.restart()
	if again := s.expect(200, "POST", "/yanks", "feed", "y", yank); again != got {
		t.Fatalf("repeat %s", again)
	}
	s.refused(409, "already_yanked", "POST", "/yanks", "feed", "e", yank)
	exported := s.get(200, "/_test/export", "")
	other := start(t)
	other.expect(204, "POST", "/_test/import", "", "", exported)
	other.refused(409, "already_yanked", "POST", "/yanks", "feed", "e2", yank)
}

func TestFreezes(t *testing.T) {
	s := start(t)
	freeze := `{"deployment_id":"d1","from":12,"until":15,"day":10}`
	s.post(403, "/freezes", "feed", freeze)
	s.post(403, "/freezes", "scan", freeze)
	s.refused(422, "validation_failed", "POST", "/freezes", "team-1", "", freeze)
	for _, body := range []string{
		`{"deployment_id":"d1","from":9,"until":15,"day":10}`,
		`{"deployment_id":"d1","from":12,"until":11,"day":10}`,
		`{"deployment_id":"d1","from":12,"day":10}`,
		`{"deployment_id":"d/1","from":12,"until":15,"day":10}`,
	} {
		s.post(422, "/freezes", "team-1", body)
	}
	s.refused(404, "not_found", "POST", "/freezes", "team-2", "a", freeze)
	s.refused(404, "not_found", "POST", "/freezes", "ops", "a", strings.Replace(freeze, "d1", "d9", 1))
	got := s.expect(201, "POST", "/freezes", "team-1", "f", freeze)
	if got != `{"freeze":{"deployment_id":"d1","from":12,"until":15,"day":10}}` {
		t.Fatalf("frozen %s", got)
	}
	s.post(201, "/freezes", "ops", `{"deployment_id":"d1","from":14,"until":20,"day":10}`)
	s.refused(409, "stale_time", "POST", "/freezes", "team-1", "b", `{"deployment_id":"d1","from":12,"until":15,"day":9}`)
	s.restart()
	if again := s.expect(201, "POST", "/freezes", "team-1", "f", freeze); again != got {
		t.Fatalf("repeat %s", again)
	}
	// Another caller's key of the same name is its own.
	s.expect(201, "POST", "/freezes", "team-2", "f", `{"deployment_id":"d2","from":10,"until":10,"day":10}`)
	exported := s.get(200, "/_test/export", "")
	if !strings.Contains(exported, `"freezes":[{"from":12,"until":15},{"from":14,"until":20}]`) {
		t.Fatalf("export lacks freezes: %s", exported)
	}
	other := start(t)
	other.expect(204, "POST", "/_test/import", "", "", exported)
	if again := other.get(200, "/_test/export", ""); again != exported {
		t.Fatalf("export differs:\n%s\n%s", again, exported)
	}
}
