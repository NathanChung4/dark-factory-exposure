package planner

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime"
	"testing"
	"time"

	"exposure/internal/version"
)

func v(s string) version.Version {
	parsed, err := version.Parse(s)
	if err != nil {
		panic(err)
	}
	return parsed
}

func releases(list ...string) []Release {
	var rs []Release
	for _, s := range list {
		rs = append(rs, Release{Version: v(s)})
	}
	return rs
}

func between(introduced, fixed string) []version.Range {
	var r version.Range
	if introduced != "" {
		low := v(introduced)
		r.Introduced = &low
	}
	if fixed != "" {
		high := v(fixed)
		r.Fixed = &high
	}
	return []version.Range{r}
}

// opened lists the exposures rule 2 gives the fleet, all opened on the input's day.
func opened(in Input) []Exposure {
	var exposures []Exposure
	for _, d := range in.Deployments {
		for _, a := range in.Advisories {
			if running, ok := d.Packages[a.Package]; ok && version.Inside(running, a.Ranges) {
				exposures = append(exposures, Exposure{d.ID, a.ID, a.Package, in.Day, in.Day + 30})
			}
		}
	}
	return exposures
}

func TestStartingPolicy(t *testing.T) {
	exploited := int64(3)
	in := Input{
		Day: 7, Slots: 3,
		Releases: map[string][]Release{
			"libz": releases("1.3.0", "1.0.0", "1.2.0", "1.1.0"),
			"tls":  releases("2.0.0", "2.0.1"),
			"none": releases("1.0.0"),
		},
		Advisories: []Advisory{
			{ID: "A1", Package: "libz", Ranges: between("1.0.0", "1.2.0"), Severity: 40},
			{ID: "A2", Package: "libz", Ranges: between("1.0.0", "1.3.0"), Severity: 30},
			{ID: "A3", Package: "tls", Ranges: between("", "2.0.1"), Severity: 10, ExploitedDay: &exploited},
			{ID: "A4", Package: "none", Ranges: between("", ""), Severity: 100},
		},
		Deployments: []Deployment{
			// d1 and d2 tie on weight, so d1 goes first.
			{ID: "d2", Criticality: 2, Windows: []int64{0}, Packages: map[string]version.Version{"libz": v("1.0.0")}},
			{ID: "d1", Criticality: 2, Windows: []int64{0}, Packages: map[string]version.Version{"libz": v("1.0.0"), "tls": v("2.0.0"), "none": v("1.0.0")}},
			// Out of window: day 7 is weekday 0.
			{ID: "d0", Criticality: 5, Windows: []int64{1}, Packages: map[string]version.Version{"libz": v("1.0.0")}},
		},
	}
	in.Exposures = opened(in)
	// Weights: d1/A3 = 2*10*10 = 200; d1/A1 = d2/A1 = 80; d1/A2 = d2/A2 = 60.
	// A1 takes libz to 1.2.0, the oldest release outside it, although A2 stays.
	want := []Upgrade{{"d1", "tls", v("2.0.1")}, {"d1", "libz", v("1.2.0")}, {"d2", "libz", v("1.2.0")}}
	if got := StartingPolicy(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	in.Slots = 1
	if got := StartingPolicy(in); !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("one slot: got %v", got)
	}
}

func TestStartingPolicyRanksOverdueHigher(t *testing.T) {
	in := Input{
		Day: 40, Slots: 1,
		Releases: map[string][]Release{"a": releases("1.0.0", "1.0.1"), "b": releases("1.0.0", "1.0.1")},
		Advisories: []Advisory{
			{ID: "A1", Package: "a", Ranges: between("", "1.0.1"), Severity: 80},
			{ID: "A2", Package: "b", Ranges: between("", "1.0.1"), Severity: 20},
		},
		Deployments: []Deployment{{ID: "d", Criticality: 1, Windows: []int64{5},
			Packages: map[string]version.Version{"a": v("1.0.0"), "b": v("1.0.0")}}},
		Exposures: []Exposure{{"d", "A1", "a", 30, 60}, {"d", "A2", "b", 0, 39}},
	}
	if got := StartingPolicy(in); len(got) != 1 || got[0].Package != "b" {
		t.Errorf("got %v, want the overdue exposure of b (20*5 > 80)", got)
	}
}

// fleet is a random input, with advisories that have no fix and several ranges.
func fleet(r *rand.Rand, size, packages, releaseCount, advisories int) Input {
	in := Input{Day: r.Int64N(100), Slots: r.Int64N(40), Releases: map[string][]Release{}}
	random := func() version.Version { return version.Version{Major: 1, Minor: r.Int64N(int64(releaseCount))} }
	names := make([]string, packages)
	for i := range names {
		names[i] = fmt.Sprintf("p%d", i)
		seen := map[version.Version]bool{}
		for range 1 + r.IntN(releaseCount) {
			if version := random(); !seen[version] {
				seen[version] = true
				in.Releases[names[i]] = append(in.Releases[names[i]], Release{Version: version})
			}
		}
	}
	for i := range advisories {
		a := Advisory{
			ID: fmt.Sprintf("A%03d", i), Package: names[r.IntN(packages)],
			Severity: r.Int64N(101), Likelihood: r.Int64N(1001), PublishedDay: r.Int64N(in.Day + 1),
		}
		if r.IntN(5) == 0 {
			day := a.PublishedDay + r.Int64N(20)
			a.ExploitedDay = &day
		}
		for range 1 + r.IntN(3) {
			low, high := random(), random()
			if low.Compare(high) > 0 {
				low, high = high, low
			}
			var rng version.Range
			if r.IntN(4) > 0 {
				rng.Introduced = &low
			}
			if r.IntN(4) > 0 && low != high {
				rng.Fixed = &high
			}
			a.Ranges = append(a.Ranges, rng)
		}
		in.Advisories = append(in.Advisories, a)
	}
	for i := range size {
		d := Deployment{ID: fmt.Sprintf("d%03d", i), Criticality: 1 + r.Int64N(5),
			Packages: map[string]version.Version{}}
		for _, w := range r.Perm(7)[:1+r.IntN(7)] {
			d.Windows = append(d.Windows, int64(w))
		}
		for range 1 + r.IntN(30) {
			name := names[r.IntN(packages)]
			list := in.Releases[name]
			d.Packages[name] = list[r.IntN(len(list))].Version
		}
		in.Deployments = append(in.Deployments, d)
	}
	in.Exposures = opened(in)
	return in
}

// checkRules fails unless the plan obeys rules 3 and 4 of specification §1.
func checkRules(t *testing.T, in Input, plan []Upgrade) {
	t.Helper()
	if int64(len(plan)) > in.Slots {
		t.Fatalf("%d upgrades for %d slots", len(plan), in.Slots)
	}
	deployments := map[string]Deployment{}
	for _, d := range in.Deployments {
		deployments[d.ID] = d
	}
	released := map[string]map[version.Version]bool{}
	for pkg, list := range in.Releases {
		released[pkg] = map[version.Version]bool{}
		for _, r := range list {
			released[pkg][r.Version] = true
		}
	}
	planned := map[pair]bool{}
	for _, u := range plan {
		d := deployments[u.DeploymentID]
		running, runs := d.Packages[u.Package]
		key := pair{u.DeploymentID, u.Package}
		if !d.open(in.Day) || !runs || !released[u.Package][u.Version] || u.Version.Compare(running) <= 0 || planned[key] {
			t.Fatalf("day %d: upgrade %v breaks rule 3 (running %v)", in.Day, u, running)
		}
		planned[key] = true
	}
	if int64(len(plan)) == in.Slots {
		return
	}
	for _, e := range in.Exposures {
		d := deployments[e.DeploymentID]
		if !d.open(in.Day) || planned[pair{e.DeploymentID, e.Package}] {
			continue
		}
		for _, a := range in.Advisories {
			if a.ID != e.AdvisoryID {
				continue
			}
			for target := range released[e.Package] {
				if target.Compare(d.Packages[e.Package]) > 0 && !version.Inside(target, a.Ranges) {
					t.Fatalf("day %d: %d of %d slots used while %s %s -> %v would close %s",
						in.Day, len(plan), in.Slots, e.DeploymentID, e.Package, target, a.ID)
				}
			}
		}
	}
}

func TestPlansObeyTheRules(t *testing.T) {
	for seed := range uint64(1500) {
		r := rand.New(rand.NewPCG(seed, 1))
		in := fleet(r, 1+r.IntN(12), 1+r.IntN(6), 1+r.IntN(8), r.IntN(25))
		switch seed % 5 {
		case 0:
			in.Slots = 0
		case 1:
			in.Slots = 1000
		}
		for name, policy := range map[string]func(Input) []Upgrade{"Plan": Plan, "StartingPolicy": StartingPolicy} {
			got := policy(in)
			if got == nil {
				t.Fatalf("%s: nil plan", name)
			}
			checkRules(t, in, got)
			if again := policy(in); !reflect.DeepEqual(got, again) {
				t.Fatalf("seed %d: %s is not deterministic", seed, name)
			}
		}
	}
}

func TestNoWindowToday(t *testing.T) {
	in := Input{Day: 1, Slots: 5, Releases: map[string][]Release{"a": releases("1.0.0", "1.0.1")},
		Deployments: []Deployment{{ID: "d", Criticality: 1, Windows: []int64{0},
			Packages: map[string]version.Version{"a": v("1.0.0")}}}}
	if got := Plan(in); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

// fullVolume is an input at the limits of specification §2.
func fullVolume(packages int) Input {
	in := Input{Day: 179, Slots: 1000, Releases: map[string][]Release{}}
	for i := range 3000 {
		name := fmt.Sprintf("p%d", i%packages)
		in.Releases[name] = append(in.Releases[name], Release{Version: version.Version{Major: 1, Minor: int64(i / packages)}})
	}
	for i := range 600 {
		a := Advisory{ID: fmt.Sprintf("A%03d", i), Package: fmt.Sprintf("p%d", i%packages), Severity: 50, Likelihood: 100}
		for n := range 10 {
			low := version.Version{Major: 1, Minor: int64(n*3000/packages/10 + i%3)}
			high := version.Version{Major: 1, Minor: low.Minor + 2}
			a.Ranges = append(a.Ranges, version.Range{Introduced: &low, Fixed: &high})
		}
		in.Advisories = append(in.Advisories, a)
	}
	for i := range 300 {
		d := Deployment{ID: fmt.Sprintf("d%03d", i), Criticality: 3, Windows: []int64{0, 1, 2, 3, 4, 5, 6},
			Packages: map[string]version.Version{}}
		for n := range min(30, packages) {
			name := fmt.Sprintf("p%d", (i+n)%packages)
			d.Packages[name] = in.Releases[name][(i*7+n)%len(in.Releases[name])].Version
		}
		in.Deployments = append(in.Deployments, d)
	}
	in.Exposures = opened(in)
	return in
}

func TestFullVolumeIsFast(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	for _, packages := range []int{1, 30, 100} {
		in := fullVolume(packages)
		for name, policy := range map[string]func(Input) []Upgrade{"Plan": Plan, "StartingPolicy": StartingPolicy} {
			started := time.Now()
			got := policy(in)
			took := time.Since(started)
			t.Logf("%s, %d packages, %d exposures: %d upgrades in %v", name, packages, len(in.Exposures), len(got), took)
			if took > 200*time.Millisecond && !raceDetector {
				t.Errorf("%s, %d packages: took %v", name, packages, took)
			}
		}
	}
}

func TestCoverMatchesTheRanges(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 2))
		in := fleet(r, 0, 1+r.IntN(3), 1+r.IntN(12), r.IntN(90))
		for name, p := range newCatalog(&in) {
			for i, release := range p.releases {
				for n, a := range p.advisories {
					if p.cover[i].has(n) != version.Inside(release, a.Ranges) {
						t.Fatalf("seed %d: %s %v and %s %v disagree", seed, name, release, a.ID, a.Ranges)
					}
				}
			}
		}
	}
}
