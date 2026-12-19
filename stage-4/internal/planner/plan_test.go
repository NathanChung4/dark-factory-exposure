package planner

import (
	"reflect"
	"testing"

	"exposure/internal/version"
)

func expect(t *testing.T, in Input, want ...Upgrade) {
	t.Helper()
	in.Exposures = opened(in)
	if got := Plan(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// oneAdvisory is a fleet where every release of name before fixed is exposed.
func oneAdvisory(name string, severity int64, releaseList ...string) (map[version.Package][]Release, []Advisory) {
	return map[version.Package][]Release{pkg(name): releases(name, releaseList...)},
		[]Advisory{{ID: "A", Package: pkg(name), Ranges: between(name, "", releaseList[len(releaseList)-1]), Severity: severity}}
}

func TestPlanClosesEverythingItCanAtOnce(t *testing.T) {
	expect(t, Input{
		Slots:    1,
		Releases: map[version.Package][]Release{pkg("a"): releases("a", "1.0.0", "1.0.1", "1.0.2", "1.0.3")},
		Advisories: []Advisory{
			{ID: "A1", Package: pkg("a"), Ranges: between("a", "", "1.0.1"), Severity: 90},
			{ID: "A2", Package: pkg("a"), Ranges: between("a", "", "1.0.2"), Severity: 50},
		},
		Deployments: []Deployment{{ID: "d", Criticality: 3, Windows: everyDay, Packages: running("a", "1.0.0")}},
	}, upgrade("d", "a", "1.0.3"))
}

func TestPlanDoesNotMoveIntoAnotherAdvisoryOrAYankedRelease(t *testing.T) {
	expect(t, Input{
		Slots:    1,
		Releases: map[version.Package][]Release{pkg("a"): yanked(releases("a", "1.0.0", "1.0.1", "1.0.2", "2.0.0"), "1.0.2")},
		Advisories: []Advisory{
			{ID: "A1", Package: pkg("a"), Ranges: between("a", "", "1.0.1"), Severity: 90},
			{ID: "A2", Package: pkg("a"), Ranges: between("a", "2.0.0", ""), Severity: 90},
		},
		Deployments: []Deployment{{ID: "d", Criticality: 3, Windows: everyDay, Packages: running("a", "1.0.0")}},
	}, upgrade("d", "a", "1.0.1"))
}

func TestPlanSkipsFrozenDeployments(t *testing.T) {
	releases, advisories := oneAdvisory("a", 50, "1.0.0", "1.0.1")
	expect(t, Input{
		Day: 3, Slots: 5, Releases: releases, Advisories: advisories,
		Deployments: []Deployment{
			{ID: "frozen", Criticality: 5, Windows: everyDay, Freezes: []Freeze{{3, 3}}, Packages: running("a", "1.0.0")},
			{ID: "thawed", Criticality: 1, Windows: everyDay, Freezes: []Freeze{{4, 9}, {0, 2}}, Packages: running("a", "1.0.0")},
		},
	}, upgrade("thawed", "a", "1.0.1"))
}

func TestPlanServesTheLongerWaitFirst(t *testing.T) {
	releases, advisories := oneAdvisory("a", 50, "1.0.0", "1.0.1")
	expect(t, Input{
		Slots: 1, Releases: releases, Advisories: advisories,
		Deployments: []Deployment{
			{ID: "daily", Criticality: 3, Windows: everyDay, Packages: running("a", "1.0.0")},
			{ID: "weekly", Criticality: 3, Windows: []int64{0}, Packages: running("a", "1.0.0")},
		},
	}, upgrade("weekly", "a", "1.0.1"))
}

func TestPlanGivesASlotToWhatItServesAltogether(t *testing.T) {
	list, advisories := oneAdvisory("wren/shared", 30, "1.0.0", "1.0.1")
	list[pkg("big")] = releases("big", "1.0.0", "1.0.1")
	advisories = append(advisories, Advisory{ID: "B", Package: pkg("big"), Ranges: between("big", "", "1.0.1"), Severity: 70})
	in := Input{Slots: 1, Releases: list, Advisories: advisories, Deployments: []Deployment{
		{ID: "a", Criticality: 3, Windows: everyDay, Packages: running("big", "1.0.0")},
		{ID: "b", Criticality: 3, Windows: everyDay, Packages: running("wren/shared", "1.0.0")},
		{ID: "c", Criticality: 3, Windows: everyDay, Packages: running("wren/shared", "1.0.0")},
		{ID: "d", Criticality: 3, Windows: everyDay, Packages: running("wren/shared", "1.0.0")},
	}}
	expect(t, in, upgrade("b", "wren/shared", "1.0.1"), upgrade("c", "wren/shared", "1.0.1"), upgrade("d", "wren/shared", "1.0.1"))
}

func TestPlanUsesOneVersionForTheFleetAndTakesAlongTheRest(t *testing.T) {
	name := "crane/a"
	list, advisories := oneAdvisory(name, 50, "1.0-1", "1.1-1")
	list[pkg(name)] = releases(name, "1.0-1", "1.1-1", "1.2-1")
	expect(t, Input{
		Slots: 1, Releases: list, Advisories: advisories,
		Deployments: []Deployment{
			{ID: "exposed", Criticality: 3, Windows: everyDay, Packages: running(name, "1.0-1")},
			// Nothing open, but the slot moves it off an old release for free.
			{ID: "idle", Criticality: 3, Windows: everyDay, Packages: running(name, "1.1-1")},
		},
	}, upgrade("exposed", name, "1.2-1"), upgrade("idle", name, "1.2-1"))
}

func TestPlanPutsSpareSlotsToUse(t *testing.T) {
	expect(t, Input{
		Slots:       5,
		Releases:    map[version.Package][]Release{pkg("a"): releases("a", "1.0.0", "1.0.1"), pkg("b"): releases("b", "1.0.0")},
		Deployments: []Deployment{{ID: "d", Criticality: 1, Windows: everyDay, Packages: running("a", "1.0.0", "b", "1.0.0")}},
	}, upgrade("d", "a", "1.0.1"))
}

func TestPlanWaitsForAnAnnouncedFix(t *testing.T) {
	expect(t, Input{
		Day: 10, Slots: 1,
		Releases: map[version.Package][]Release{pkg("a"): releases("a", "1.0.0", "1.0.1"), pkg("b"): releases("b", "1.0.0", "1.0.1")},
		Advisories: []Advisory{
			{ID: "A1", Package: pkg("a"), Ranges: between("a", "", "1.0.1"), Severity: 60, PublishedDay: 9},
			// 1.0.2 is not out yet, so a would have to be upgraded again.
			{ID: "A2", Package: pkg("a"), Ranges: between("a", "", "1.0.2"), Severity: 90, PublishedDay: 9},
			{ID: "B1", Package: pkg("b"), Ranges: between("b", "", "1.0.1"), Severity: 40, PublishedDay: 9},
		},
		Deployments: []Deployment{{ID: "d", Criticality: 3, Windows: everyDay, Packages: running("a", "1.0.0", "b", "1.0.0")}},
	}, upgrade("d", "b", "1.0.1"))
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

func TestPendingDaysFollowTheFixesSeen(t *testing.T) {
	in := Input{Releases: map[version.Package][]Release{pkg("a"): releases("a", "1.0.0", "1.0.1")}}
	if got := pendingDays(catalogOf(&in)); got != 4 {
		t.Errorf("with no history: %d days, want twice the prior", got)
	}
	// Three fixes each released ten days after their advisory.
	in.Releases[pkg("a")][1].Day = 10
	for _, id := range []string{"A1", "A2", "A3"} {
		in.Advisories = append(in.Advisories, Advisory{ID: id, Package: pkg("a"), Ranges: between("a", "", "1.0.1")})
	}
	in.Day = 10
	if got := pendingDays(catalogOf(&in)); got != 12 {
		t.Errorf("after slow fixes: %d days, want 12", got)
	}
}

func catalogOf(in *Input) map[version.Package]*packageState {
	catalog, _ := newCatalog(in)
	return catalog
}
