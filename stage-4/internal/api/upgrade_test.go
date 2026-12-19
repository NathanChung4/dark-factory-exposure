package api_test

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// testdata holds exports taken from stage-1 and stage-2 containers and from the
// stage-3 service, and what each answered to the requests that made it.
type recording struct {
	Calls []struct {
		Path, Token, Key, Body, Response string
		Status                           int
	}
	Reads []struct{ Path, Token, Response string }
}

func load(t *testing.T, stage string) (document string, answers recording) {
	t.Helper()
	exported, err := os.ReadFile("testdata/" + stage + "-export.json")
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := os.ReadFile("testdata/" + stage + "-answers.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(recorded, &answers); err != nil {
		t.Fatal(err)
	}
	return string(exported), answers
}

// asBefore removes what stage 4 adds to an exposure, which for a document of an
// earlier stage has nothing to say.
func asBefore(t *testing.T, exposure map[string]any) {
	t.Helper()
	if until := exposure["accepted_until"]; until != nil {
		t.Errorf("accepted_until %v in %v", until, exposure)
	}
	delete(exposure, "accepted_until")
}

// asBeforeAmendments removes what stage 4 adds to an advisory's record, if the
// object is one.
func asBeforeAmendments(t *testing.T, record map[string]any) {
	t.Helper()
	if _, advisory := record["published_day"]; !advisory {
		return
	}
	if record["amended_day"] != nil || record["withdrawn_day"] != nil {
		t.Errorf("an advisory changed by no one: %v", record)
	}
	delete(record, "amended_day")
	delete(record, "withdrawn_day")
}

// plain parses an answer and removes each "ecosystem": "plain" from it, and
// each member that later stages add to what stage 1 said. Stage 1 releases require nothing, so every package is its own
// top level.
func plain(t *testing.T, text string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}
	var strip func(any)
	strip = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if _, named := v["package"]; named {
				if v["ecosystem"] != "plain" {
					t.Errorf("a package without its ecosystem: %s", text)
				}
				delete(v, "ecosystem")
				asBeforeAmendments(t, v)
				if via, exposure := v["via"]; exposure {
					if !reflect.DeepEqual(via, []any{v["package"]}) {
						t.Errorf("via %v for a package nothing requires: %s", via, text)
					}
					delete(v, "via")
					asBefore(t, v)
				}
			}
			for _, member := range v {
				strip(member)
			}
		case []any:
			for _, item := range v {
				strip(item)
			}
		}
	}
	strip(value)
	return value
}

func TestImportOfStage1(t *testing.T) {
	document, answers := load(t, "stage1")
	s := start(t)
	s.expect(204, "POST", "/_test/import", "", "", document)

	check := func() {
		t.Helper()
		for _, read := range answers.Reads {
			var want any
			if err := json.Unmarshal([]byte(read.Response), &want); err != nil {
				t.Fatal(err)
			}
			if got := s.get(200, read.Path, read.Token); !reflect.DeepEqual(plain(t, got), want) {
				t.Errorf("%s answers %s, stage 1 said %s", read.Path, got, read.Response)
			}
		}
		// Completed requests are answered byte for byte, refusals too. A token
		// that was replaced is no longer known.
		for _, call := range answers.Calls {
			token := map[string]string{"feed": "feed-2"}[call.Token]
			if token == "" {
				token = call.Token
			}
			status, got := s.call("POST", call.Path, token, call.Key, call.Body)
			if status != call.Status || got != call.Response {
				t.Errorf("%s key %s answers %d %s, stage 1 said %d %s", call.Path, call.Key, status, got, call.Status, call.Response)
			}
		}
	}
	check()

	s.refused(409, "already_planned", "POST", "/plans", "ops", "n1", `{"day":9,"slots":1}`)
	s.refused(409, "stale_time", "POST", "/plans", "ops", "n2", `{"day":8,"slots":1}`)
	s.refused(409, "token_taken", "POST", "/tokens", "ops", "n3", `{"role":"feed","token":"feed","day":9}`)
	s.refused(409, "token_taken", "POST", "/tokens", "ops", "n4", `{"team_id":"t2","token":"team-1","day":9}`)
	s.refused(409, "already_released", "POST", "/releases", "feed-2", "n5", `{"package":"libz","version":"1.0.0","day":9}`)
	s.refused(409, "already_exploited", "POST", "/advisories/A1/exploited", "feed-2", "n6", `{"day":9}`)
	s.post(401, "/releases", "feed", `{"package":"libz","version":"9.0.0","day":9}`)

	s.restart()
	check()
	again := s.get(200, "/_test/export", "")
	other := start(t)
	other.expect(204, "POST", "/_test/import", "", "", again)
	if got := other.get(200, "/_test/export", ""); got != again {
		t.Errorf("export of the imported stage 1 state differs:\n%s\n%s", got, again)
	}

	// The quarter goes on: exposures keep their fix-by days.
	before := s.exposures("", "ops")
	s.post(201, "/plans", "ops", `{"day":10,"slots":5}`)
	s.post(200, "/deployments/d1/scans", "scan", `{"day":10,"packages":[{"package":"libz","version":"1.0.0"},{"package":"abc","version":"1.0.0"}]}`)
	if after := s.exposures("", "ops"); !reflect.DeepEqual(after, before) {
		t.Errorf("exposures changed: %+v, were %+v", after, before)
	}
}

func TestAlteredStage1DocumentIsRefused(t *testing.T) {
	document, _ := load(t, "stage1")
	s := start(t)
	for _, altered := range []string{
		strings.Replace(document, `"criticality":5`, `"criticality":4`, 1),
		strings.Replace(document, `"package":"libz"`, `"package":"libz","ecosystem":"heron"`, 1),
		strings.Replace(document, `"status":409`, `"status":201`, 1),
		strings.Replace(document, `"day":`, `"freezes":[{"from":1,"until":2}],"day":`, 1),
		document[:len(document)/2],
	} {
		if altered == document {
			t.Fatal("alteration did not apply")
		}
		s.refused(422, "validation_failed", "POST", "/_test/import", "", "", altered)
	}
}

// withoutVia parses an answer and removes each member that later stages add to
// an answer stage 2 gave.
func withoutVia(t *testing.T, text string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}
	if answer, ok := value.(map[string]any); ok {
		if record, ok := answer["advisory"].(map[string]any); ok {
			asBeforeAmendments(t, record)
		}
		exposures, _ := answer["exposures"].([]any)
		for _, e := range exposures {
			delete(e.(map[string]any), "via")
			asBefore(t, e.(map[string]any))
		}
	}
	return value
}

func TestImportOfStage2(t *testing.T) {
	document, answers := load(t, "stage2")
	s := start(t)
	s.expect(204, "POST", "/_test/import", "", "", document)

	// The past can be read from the last day the document records.
	const last = 9
	check := func(s *service, suffix string) {
		t.Helper()
		for _, read := range answers.Reads {
			path := read.Path
			if suffix != "" {
				if strings.HasPrefix(path, "/advisories") {
					continue
				}
				path += suffix
			}
			want := withoutVia(t, read.Response)
			if got := s.get(200, path, read.Token); !reflect.DeepEqual(withoutVia(t, got), want) {
				t.Errorf("%s answers %s, stage 2 said %s", path, got, read.Response)
			}
		}
		s.refused(422, "validation_failed", "GET", "/summary?as_of=8", "ops", "", "")
		for _, call := range answers.Calls {
			token := map[string]string{"feed": "feed-2"}[call.Token]
			if token == "" {
				token = call.Token
			}
			status, got := s.call("POST", call.Path, token, call.Key, call.Body)
			if status != call.Status || got != call.Response {
				t.Errorf("%s key %s answers %d %s, stage 2 said %d %s", call.Path, call.Key, status, got, call.Status, call.Response)
			}
		}
	}
	check(s, "")
	check(s, fmt.Sprint("?as_of=", last))

	// Later days do not change what the import's last day looked like, also
	// after a restart, and after moving the state on once more.
	s.post(200, "/deployments/d1/scans", "scan", `{"day":15,"packages":[]}`)
	s.post(200, "/deployments/d3/changes", "ops", `{"day":15,"criticality":5,"windows":[6]}`)
	check(s, fmt.Sprint("?as_of=", last))
	s.restart()
	check(s, fmt.Sprint("?as_of=", last))
	other := start(t)
	other.expect(204, "POST", "/_test/import", "", "", s.get(200, "/_test/export", ""))
	check(other, fmt.Sprint("?as_of=", last))
}

func TestAlteredStage2DocumentIsRefused(t *testing.T) {
	document, _ := load(t, "stage2")
	s := start(t)
	for _, altered := range []string{
		strings.Replace(document, `"criticality":5`, `"criticality":4`, 1),
		strings.Replace(document, `"day":`, `"since":3,"day":`, 1),
		strings.Replace(document, `"day":`, `"lists":[],"day":`, 1),
		strings.Replace(document, `"exposures":`, `"history":"","exposures":`, 1),
		strings.Replace(document, `"format":"exposure-state-2"`, `"format":"exposure-state-3"`, 1),
	} {
		if altered == document {
			t.Fatal("alteration did not apply")
		}
		s.refused(422, "validation_failed", "POST", "/_test/import", "", "", altered)
	}
}

// asStage3 parses an answer and removes what stage 4 adds to it.
func asStage3(t *testing.T, text string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}
	if answer, ok := value.(map[string]any); ok {
		if record, ok := answer["advisory"].(map[string]any); ok {
			asBeforeAmendments(t, record)
		}
		exposures, _ := answer["exposures"].([]any)
		for _, e := range exposures {
			asBefore(t, e.(map[string]any))
		}
	}
	return value
}

func TestImportOfStage3(t *testing.T) {
	document, answers := load(t, "stage3")
	s := start(t)
	s.expect(204, "POST", "/_test/import", "", "", document)

	// What stage 3 answered, asked now with a suffix for the reads it fits.
	check := func(s *service, suffix string) {
		t.Helper()
		for _, read := range answers.Reads {
			path := read.Path
			if suffix != "" {
				if !strings.Contains(path, "as_of") {
					continue
				}
				path += suffix
			}
			if got := s.get(200, path, read.Token); !reflect.DeepEqual(asStage3(t, got), asStage3(t, read.Response)) {
				t.Errorf("%s answers %s, stage 3 said %s", path, got, read.Response)
			}
		}
		for _, call := range answers.Calls {
			status, got := s.call("POST", call.Path, call.Token, call.Key, call.Body)
			if status != call.Status || got != call.Response {
				t.Errorf("%s key %s answers %d %s, stage 3 said %d %s", call.Path, call.Key, status, got, call.Status, call.Response)
			}
		}
	}
	check(s, "")

	// The document records day 10: no scan can be dated before it, and nothing
	// can be asked for as known before it.
	bounds := func(s *service) {
		t.Helper()
		s.refused(409, "stale_time", "POST", "/deployments/d2/scans", "scan", "early", `{"day":9,"packages":[]}`)
		s.refused(422, "validation_failed", "GET", "/summary?as_of=9&known=9", "ops", "", "")
		s.get(200, "/summary?as_of=9&known=10", "ops")
	}
	bounds(s)

	// Later days, one with a late scan of the import's last day, do not change
	// what was known by then.
	s.post(200, "/deployments/d2/scans", "scan", `{"day":16,"packages":[{"package":"libz","version":"1.2.0"}]}`)
	s.post(200, "/deployments/d2/scans", "scan", `{"day":10,"packages":[{"package":"libz","version":"2.0.0"}]}`)
	bounds(s)
	check(s, "&known=10")
	if got := s.get(200, "/deployments/d2?as_of=10", "ops"); !strings.Contains(got, `"version":"2.0.0"`) {
		t.Errorf("the late scan of day 10 is not there: %s", got)
	}
	s.restart()
	bounds(s)
	check(s, "&known=10")
	other := start(t)
	other.expect(204, "POST", "/_test/import", "", "", s.get(200, "/_test/export", ""))
	bounds(other)
	check(other, "&known=10")
}

func TestAlteredStage3DocumentIsRefused(t *testing.T) {
	document, _ := load(t, "stage3")
	s := start(t)
	for _, altered := range []string{
		strings.Replace(document, `"criticality":5`, `"criticality":4`, 1),
		strings.Replace(document, `"day":`, `"floor":3,"day":`, 1),
		strings.Replace(document, `"day":`, `"acceptances":[],"day":`, 1),
		strings.Replace(document, `"severity":75`, `"severity":75,"event":1`, 1),
		strings.Replace(document, `"fix_by":`, `"fix_by":1`, 1),
		strings.Replace(document, `"format":"exposure-state-3"`, `"format":"exposure-state-4"`, 1),
	} {
		if altered == document {
			t.Fatal("alteration did not apply")
		}
		s.refused(422, "validation_failed", "POST", "/_test/import", "", "", altered)
	}
}
