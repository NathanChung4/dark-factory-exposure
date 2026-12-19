package planner

import (
	"reflect"
	"testing"

	"exposure/internal/version"
)

// one is a deployment exposed to one advisory on one package, with a release
// that closes it.
func one(accepted *int64) Input {
	in := Input{
		Day:         10,
		Slots:       5,
		Releases:    map[version.Package][]Release{pkg("a"): releases("a", "1.0.0", "1.1.0")},
		Advisories:  []Advisory{{ID: "A1", Package: pkg("a"), Ranges: between("a", "", "1.1.0"), Severity: 50}},
		Deployments: []Deployment{{ID: "d", Criticality: 1, Windows: everyDay, Packages: running("a", "1.0.0")}},
		Exposures:   []Exposure{{DeploymentID: "d", AdvisoryID: "A1", Package: pkg("a"), OpenedDay: 1, FixBy: 30, AcceptedUntil: accepted}},
	}
	return in
}

// The starting policy leaves accepted exposures off its list, and only those
// accepted on the plan's day.
func TestStartingPolicyLeavesAcceptedExposuresOff(t *testing.T) {
	today, yesterday := int64(10), int64(9)
	closing := []Upgrade{upgrade("d", "a", "1.1.0")}
	for _, c := range []struct {
		accepted *int64
		want     []Upgrade
	}{{nil, closing}, {&yesterday, closing}, {&today, []Upgrade{}}} {
		if got := StartingPolicy(one(c.accepted)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("accepted until %v: %v", c.accepted, got)
		}
	}
}

// With one slot, an accepted exposure waits for one that is not.
func TestAnAcceptedExposureWaits(t *testing.T) {
	until := int64(40)
	in := one(&until)
	in.Slots = 1
	in.Advisories[0].Severity = 100
	in.Deployments = append(in.Deployments, Deployment{ID: "e", Criticality: 1, Windows: everyDay, Packages: running("a", "1.0.0")})
	in.Exposures = append(in.Exposures, Exposure{DeploymentID: "e", AdvisoryID: "A1", Package: pkg("a"), OpenedDay: 1, FixBy: 30})
	if got, want := Plan(in), []Upgrade{upgrade("e", "a", "1.1.0")}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
