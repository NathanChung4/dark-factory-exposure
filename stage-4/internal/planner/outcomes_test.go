package planner

import (
	"reflect"
	"testing"

	"exposure/internal/version"
)

// fleetOf is deployments of the given teams, each exposed to one advisory that
// the next release closes.
func fleetOf(teams ...string) Input {
	in := Input{
		Day:        10,
		Slots:      1,
		Releases:   map[version.Package][]Release{pkg("a"): releases("a", "1.0.0", "1.1.0")},
		Advisories: []Advisory{{ID: "A1", Package: pkg("a"), Ranges: between("a", "", "1.1.0"), Severity: 50}},
	}
	for i, team := range teams {
		id := string(rune('a' + i))
		in.Deployments = append(in.Deployments, Deployment{ID: id, Team: team, Criticality: 1, Windows: everyDay, Packages: running("a", "1.0.0")})
		in.Exposures = append(in.Exposures, Exposure{DeploymentID: id, AdvisoryID: "A1", Package: pkg("a"), OpenedDay: 1, FixBy: 30})
	}
	return in
}

func asked(day int64, deploymentID string) Attempt {
	return Attempt{Day: day, DeploymentID: deploymentID, Package: pkg("a"), Version: ver("a", "1.1.0")}
}

func TestAnUpgradeUnheardOfMayHaveRun(t *testing.T) {
	scanned := func(day int64) *int64 { return &day }
	for name, c := range map[string]struct {
		lastScan *int64
		runs     string
		pending  bool
	}{
		"never scanned since":      {scanned(5), "1.0.0", true},
		"scanned on the day of it": {scanned(9), "1.0.0", true},
		"a later scan without it":  {scanned(10), "1.0.0", false},
		"reported":                 {scanned(10), "1.1.0", false},
	} {
		in := fleetOf("t1")
		in.Deployments[0].LastScan = c.lastScan
		in.Deployments[0].Packages = running("a", c.runs)
		in.Attempts = []Attempt{asked(9, "a")}
		got, found := newOutcomes(&in).pending[pair{"a", pkg("a")}]
		if found != c.pending || found && (got.chance <= 0 || got.chance >= 1) {
			t.Errorf("%s: %v %+v", name, found, got)
		}
	}
}

// The longer nothing is heard, the less likely a report is still to come, and
// none can once reports are as old as they can be.
func TestAnOldUpgradeUnheardOfFailed(t *testing.T) {
	chance := func(day int64) float64 {
		in := fleetOf("t1")
		in.Day = day
		in.Attempts = []Attempt{asked(9, "a")}
		return newOutcomes(&in).pending[pair{"a", pkg("a")}].chance
	}
	if soon, later, never := chance(10), chance(18), chance(9+reportDays+1); !(soon > later && later > never && never == 0) {
		t.Errorf("chances %v, %v and %v", soon, later, never)
	}
}

func TestAnUpgradeThatMayHaveRunGivesWayToOneThatHasNot(t *testing.T) {
	in := fleetOf("t1", "t2")
	in.Deployments[0].Criticality = 2
	in.Attempts = []Attempt{asked(9, "a")}
	if got, want := Plan(in), []Upgrade{upgrade("b", "a", "1.1.0")}; !reflect.DeepEqual(got, want) {
		t.Errorf("unheard of: got %v, want %v", got, want)
	}
	// Once a later scan shows it failed, the weightier one is asked again.
	day := int64(10)
	in.Deployments[0].LastScan = &day
	if got, want := Plan(in), []Upgrade{upgrade("a", "a", "1.1.0")}; !reflect.DeepEqual(got, want) {
		t.Errorf("failed: got %v, want %v", got, want)
	}
}

// Nothing heard from any upgrade of a team says that its next ones will not be
// carried out either, for a while.
func TestASilentTeamGivesWay(t *testing.T) {
	in := fleetOf("t1", "t1", "t1", "t1", "t2")
	in.Deployments[3].Criticality = 2
	// Weeks in which what was asked for has been heard of at once.
	for day := int64(1); day < 9; day++ {
		for _, id := range []string{"a", "b", "c"} {
			in.Attempts = append(in.Attempts, Attempt{Day: day, DeploymentID: id, Package: pkg("a"), Version: ver("a", "1.0.0")})
		}
	}
	in.Attempts = append(in.Attempts, asked(9, "a"), asked(9, "b"), asked(9, "c"))
	if got, want := Plan(in), []Upgrade{upgrade("e", "a", "1.1.0")}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	blocked := func(day int64) float64 {
		later := in
		later.Day = day
		return newOutcomes(&later).blocked["t1"]
	}
	if now, after := blocked(10), blocked(13); !(now > 0.5 && after < now/2) {
		t.Errorf("chances %v and %v", now, after)
	}
}
