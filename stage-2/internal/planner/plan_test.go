package planner

import (
	"reflect"
	"testing"

	"exposure/internal/version"
)

var everyDay = []int64{0, 1, 2, 3, 4, 5, 6}

func running(pairs ...string) map[string]version.Version {
	packages := map[string]version.Version{}
	for i := 0; i < len(pairs); i += 2 {
		packages[pairs[i]] = v(pairs[i+1])
	}
	return packages
}

func expect(t *testing.T, in Input, want ...Upgrade) {
	t.Helper()
	in.Exposures = opened(in)
	if got := Plan(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPlanClosesEverythingItCanAtOnce(t *testing.T) {
	expect(t, Input{
		Slots:    1,
		Releases: map[string][]Release{"a": releases("1.0.0", "1.0.1", "1.0.2", "1.0.3")},
		Advisories: []Advisory{
			{ID: "A1", Package: "a", Ranges: between("", "1.0.1"), Severity: 90},
			{ID: "A2", Package: "a", Ranges: between("", "1.0.2"), Severity: 50},
		},
		Deployments: []Deployment{{ID: "d", Criticality: 3, Windows: everyDay, Packages: running("a", "1.0.0")}},
	}, Upgrade{"d", "a", v("1.0.3")})
}

func TestPlanDoesNotMoveIntoAnotherAdvisory(t *testing.T) {
	expect(t, Input{
		Slots:    1,
		Releases: map[string][]Release{"a": releases("1.0.0", "1.0.1", "2.0.0")},
		Advisories: []Advisory{
			{ID: "A1", Package: "a", Ranges: between("", "1.0.1"), Severity: 90},
			{ID: "A2", Package: "a", Ranges: between("2.0.0", ""), Severity: 90},
		},
		Deployments: []Deployment{{ID: "d", Criticality: 3, Windows: everyDay, Packages: running("a", "1.0.0")}},
	}, Upgrade{"d", "a", v("1.0.1")})
}

func TestPlanServesTheLongerWaitFirst(t *testing.T) {
	in := Input{
		Slots:      1,
		Releases:   map[string][]Release{"a": releases("1.0.0", "1.0.1")},
		Advisories: []Advisory{{ID: "A1", Package: "a", Ranges: between("", "1.0.1"), Severity: 50}},
		Deployments: []Deployment{
			{ID: "daily", Criticality: 3, Windows: everyDay, Packages: running("a", "1.0.0")},
			{ID: "weekly", Criticality: 3, Windows: []int64{0}, Packages: running("a", "1.0.0")},
		},
	}
	expect(t, in, Upgrade{"weekly", "a", v("1.0.1")})
}

func TestPlanPutsSpareSlotsToUse(t *testing.T) {
	expect(t, Input{
		Slots:       5,
		Releases:    map[string][]Release{"a": releases("1.0.0", "1.0.1"), "b": releases("1.0.0")},
		Deployments: []Deployment{{ID: "d", Criticality: 1, Windows: everyDay, Packages: running("a", "1.0.0", "b", "1.0.0")}},
	}, Upgrade{"d", "a", v("1.0.1")})
}

func TestPlanWaitsForAnAnnouncedFix(t *testing.T) {
	in := Input{
		Day: 10, Slots: 1,
		Releases: map[string][]Release{"a": releases("1.0.0", "1.0.1"), "b": releases("1.0.0", "1.0.1")},
		Advisories: []Advisory{
			{ID: "A1", Package: "a", Ranges: between("", "1.0.1"), Severity: 60, PublishedDay: 9},
			// 1.0.2 is not out yet, so a would have to be upgraded again.
			{ID: "A2", Package: "a", Ranges: between("", "1.0.2"), Severity: 90, PublishedDay: 9},
			{ID: "B1", Package: "b", Ranges: between("", "1.0.1"), Severity: 40, PublishedDay: 9},
		},
		Deployments: []Deployment{{ID: "d", Criticality: 3, Windows: everyDay, Packages: running("a", "1.0.0", "b", "1.0.0")}},
	}
	expect(t, in, Upgrade{"d", "b", v("1.0.1")})
}

func TestExpectedWeight(t *testing.T) {
	flagged := int64(5)
	calm := Advisory{Severity: 10}
	likely := Advisory{Severity: 10, Likelihood: 900, PublishedDay: 4}
	known := Advisory{Severity: 10, ExploitedDay: &flagged}
	fresh, stale := expectedWeight(&likely, 4, 10), expectedWeight(&likely, 60, 10)
	if !(expectedWeight(&calm, 5, 10) < stale && stale < fresh && fresh < expectedWeight(&known, 5, 10)) {
		t.Errorf("fresh %v, stale %v", fresh, stale)
	}
}
