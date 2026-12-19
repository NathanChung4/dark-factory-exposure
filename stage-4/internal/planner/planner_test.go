package planner

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"exposure/internal/version"
)

// pkg reads "heron/libz", or "libz" for a plain package.
func pkg(name string) version.Package {
	ecosystem, rest, found := strings.Cut(name, "/")
	if !found {
		return version.Package{Ecosystem: version.Plain, Name: name}
	}
	return version.Package{Ecosystem: version.Ecosystem(ecosystem), Name: rest}
}

func ver(name, text string) version.Version {
	v, err := version.Parse(pkg(name).Ecosystem, text)
	if err != nil {
		panic(err)
	}
	return v
}

func releases(name string, list ...string) []Release {
	var rs []Release
	for _, s := range list {
		rs = append(rs, Release{Version: ver(name, s)})
	}
	return rs
}

// yanked marks releases of the list as yanked.
func yanked(list []Release, texts ...string) []Release {
	for i := range list {
		list[i].Yanked = list[i].Yanked || slices.Contains(texts, list[i].Version.String())
	}
	return list
}

func between(name, introduced, fixed string) []version.Range {
	var r version.Range
	if introduced != "" {
		low := ver(name, introduced)
		r.Introduced = &low
	}
	if fixed != "" {
		high := ver(name, fixed)
		r.Fixed = &high
	}
	return []version.Range{r}
}

func running(pairs ...string) map[version.Package]version.Version {
	packages := map[version.Package]version.Version{}
	for i := 0; i < len(pairs); i += 2 {
		packages[pkg(pairs[i])] = ver(pairs[i], pairs[i+1])
	}
	return packages
}

func upgrade(deploymentID, name, to string) Upgrade {
	return Upgrade{deploymentID, pkg(name), ver(name, to)}
}

// opened lists the exposures rule 2 gives the fleet, all opened on the input's day.
func opened(in Input) []Exposure {
	var exposures []Exposure
	for _, d := range in.Deployments {
		for _, a := range in.Advisories {
			if running, ok := d.Packages[a.Package]; ok && version.Inside(running, a.Ranges) {
				exposures = append(exposures, Exposure{DeploymentID: d.ID, AdvisoryID: a.ID, Package: a.Package, OpenedDay: in.Day, FixBy: in.Day + 30})
			}
		}
	}
	return exposures
}

var everyDay = []int64{0, 1, 2, 3, 4, 5, 6}

// accept has a third of the exposures accepted, some until yesterday, which is
// to say no longer.
func accept(r *rand.Rand, in *Input) {
	for i := range in.Exposures {
		if r.IntN(3) == 0 {
			until := in.Day - 1 + r.Int64N(8)
			in.Exposures[i].AcceptedUntil = &until
		}
	}
}

func TestStartingPolicy(t *testing.T) {
	exploited := int64(3)
	in := Input{
		Day: 7, Slots: 3,
		Releases: map[version.Package][]Release{
			pkg("libz"): releases("libz", "1.3.0", "1.0.0", "1.2.0", "1.1.0"),
			pkg("tls"):  releases("tls", "2.0.0", "2.0.1"),
			pkg("none"): releases("none", "1.0.0"),
		},
		Advisories: []Advisory{
			{ID: "A1", Package: pkg("libz"), Ranges: between("libz", "1.0.0", "1.2.0"), Severity: 40},
			{ID: "A2", Package: pkg("libz"), Ranges: between("libz", "1.0.0", "1.3.0"), Severity: 30},
			{ID: "A3", Package: pkg("tls"), Ranges: between("tls", "", "2.0.1"), Severity: 10, ExploitedDay: &exploited},
			{ID: "A4", Package: pkg("none"), Ranges: between("none", "", ""), Severity: 100},
		},
		Deployments: []Deployment{
			// d1 and d2 tie on weight, so d1 goes first.
			{ID: "d2", Criticality: 2, Windows: []int64{0}, Packages: running("libz", "1.0.0")},
			{ID: "d1", Criticality: 2, Windows: []int64{0}, Packages: running("libz", "1.0.0", "tls", "2.0.0", "none", "1.0.0")},
			// Out of window: day 7 is weekday 0.
			{ID: "d0", Criticality: 5, Windows: []int64{1}, Packages: running("libz", "1.0.0")},
			// Frozen today.
			{ID: "d3", Criticality: 5, Windows: []int64{0}, Freezes: []Freeze{{5, 7}}, Packages: running("libz", "1.0.0")},
		},
	}
	in.Exposures = opened(in)
	// Weights: d1/A3 = 2*10*10 = 200; d1/A1 = d2/A1 = 80; d1/A2 = d2/A2 = 60.
	// A1 takes libz to 1.2.0, the oldest release outside it, although A2 stays.
	want := []Upgrade{upgrade("d1", "tls", "2.0.1"), upgrade("d1", "libz", "1.2.0"), upgrade("d2", "libz", "1.2.0")}
	if got := StartingPolicy(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	in.Slots = 1
	if got := StartingPolicy(in); !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("one slot: got %v", got)
	}
}

func TestStartingPolicySharesSlots(t *testing.T) {
	name := "heron/libz"
	in := Input{
		Day: 0, Slots: 1,
		Releases: map[version.Package][]Release{
			pkg(name):   yanked(releases(name, "1.0", "1.1", "2.0", "2.1", "3.0"), "1.1"),
			pkg("tool"): releases("tool", "1.0.0", "1.0.1"),
		},
		Advisories: []Advisory{
			{ID: "A1", Package: pkg(name), Ranges: between(name, "", "1.1"), Severity: 90},
			{ID: "A2", Package: pkg(name), Ranges: between(name, "2.0", "2.1"), Severity: 90},
			{ID: "T", Package: pkg("tool"), Ranges: between("tool", "", "1.0.1"), Severity: 10},
		},
		Deployments: []Deployment{
			// The yanked 1.1 is passed over: d1 takes the slot with 2.0.
			{ID: "d1", Criticality: 5, Windows: everyDay, Packages: running(name, "1.0")},
			{ID: "d2", Criticality: 4, Windows: everyDay, Packages: running("tool", "1.0.0")},
			// Free, although it is written another way.
			{ID: "d3", Criticality: 3, Windows: everyDay, Packages: running(name, "1.0.0")},
			// Its oldest closing release, 2.1, needs a slot of its own.
			{ID: "d4", Criticality: 2, Windows: everyDay, Packages: running(name, "2.0.0")},
		},
	}
	in.Exposures = opened(in)
	want := []Upgrade{upgrade("d1", name, "2.0"), upgrade("d3", name, "2.0")}
	if got := StartingPolicy(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestStartingPolicyRanksOverdueHigher(t *testing.T) {
	in := Input{
		Day: 40, Slots: 1,
		Releases: map[version.Package][]Release{pkg("a"): releases("a", "1.0.0", "1.0.1"), pkg("b"): releases("b", "1.0.0", "1.0.1")},
		Advisories: []Advisory{
			{ID: "A1", Package: pkg("a"), Ranges: between("a", "", "1.0.1"), Severity: 80},
			{ID: "A2", Package: pkg("b"), Ranges: between("b", "", "1.0.1"), Severity: 20},
		},
		Deployments: []Deployment{{ID: "d", Criticality: 1, Windows: []int64{5},
			Packages: running("a", "1.0.0", "b", "1.0.0")}},
		Exposures: []Exposure{
			{DeploymentID: "d", AdvisoryID: "A1", Package: pkg("a"), OpenedDay: 30, FixBy: 60},
			{DeploymentID: "d", AdvisoryID: "A2", Package: pkg("b"), OpenedDay: 0, FixBy: 39},
		},
	}
	if got := StartingPolicy(in); len(got) != 1 || got[0].Package != pkg("b") {
		t.Errorf("got %v, want the overdue exposure of b (20*5 > 80)", got)
	}
}

// text writes release n of a package in its ecosystem; some are written the
// long way, which is the same version.
func text(e version.Ecosystem, n int64, long bool) string {
	switch e {
	case version.Wren:
		if long {
			return fmt.Sprintf("1.%d.0+x", n)
		}
		return fmt.Sprintf("1.%d.0", n)
	case version.Heron:
		if long {
			return fmt.Sprintf("1.%d.0", n)
		}
		return fmt.Sprintf("1.%d", n)
	case version.Crane:
		if long {
			return fmt.Sprintf("0:1.%d-1", n)
		}
		return fmt.Sprintf("1.%d-1", n)
	}
	return fmt.Sprintf("1.%d.0", n)
}

// fleet is a random input, with every ecosystem, yanked releases, freezes,
// advisories that have no fix and several ranges.
func fleet(r *rand.Rand, size, packages, releaseCount, advisories int) Input {
	in := Input{Day: r.Int64N(100), Slots: r.Int64N(20), Releases: map[version.Package][]Release{}}
	ecosystems := []version.Ecosystem{version.Plain, version.Wren, version.Heron, version.Crane}
	random := func(p version.Package, long bool) version.Version {
		return ver(string(p.Ecosystem)+"/x", text(p.Ecosystem, r.Int64N(int64(releaseCount)), long))
	}
	names := make([]version.Package, packages)
	for i := range names {
		names[i] = version.Package{Ecosystem: ecosystems[r.IntN(4)], Name: fmt.Sprintf("p%d", i)}
		seen := map[string]bool{}
		for range 1 + r.IntN(releaseCount) {
			if v := random(names[i], false); !seen[v.Key()] {
				seen[v.Key()] = true
				in.Releases[names[i]] = append(in.Releases[names[i]], Release{Version: v, Yanked: r.IntN(6) == 0})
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
			low, high := random(a.Package, false), random(a.Package, true)
			if low.Compare(high) > 0 {
				low, high = high, low
			}
			var rng version.Range
			if r.IntN(4) > 0 {
				rng.Introduced = &low
			}
			if r.IntN(4) > 0 && low.Compare(high) != 0 {
				rng.Fixed = &high
			}
			a.Ranges = append(a.Ranges, rng)
		}
		in.Advisories = append(in.Advisories, a)
	}
	for i := range size {
		d := Deployment{ID: fmt.Sprintf("d%03d", i), Criticality: 1 + r.Int64N(5),
			Packages: map[version.Package]version.Version{}}
		for _, w := range r.Perm(7)[:1+r.IntN(7)] {
			d.Windows = append(d.Windows, int64(w))
		}
		if r.IntN(5) == 0 {
			from := max(0, in.Day-3+r.Int64N(6))
			d.Freezes = append(d.Freezes, Freeze{from, from + r.Int64N(4)})
		}
		for range 1 + r.IntN(30) {
			name := names[r.IntN(packages)]
			list := in.Releases[name]
			running := list[r.IntN(len(list))].Version
			if r.IntN(5) == 0 { // the same version, written the long way
				n := strings.Split(running.String(), ".")[1]
				n, _, _ = strings.Cut(n, "-")
				var minor int64
				fmt.Sscan(n, &minor)
				if name.Ecosystem != version.Plain {
					running = ver(string(name.Ecosystem)+"/x", text(name.Ecosystem, minor, true))
				}
			}
			d.Packages[name] = running
		}
		in.Deployments = append(in.Deployments, d)
	}
	in.Exposures = opened(in)
	return in
}

// slotsTaken counts the slots of a plan, as the specification words it.
func slotsTaken(plan []Upgrade) int64 {
	var plain int64
	shared := map[string]bool{}
	for _, u := range plan {
		if u.Package.Ecosystem == version.Plain {
			plain++
		} else {
			shared[fmt.Sprint(u.Package, u.Version.Key())] = true
		}
	}
	return plain + int64(len(shared))
}

// checkRules fails unless the plan obeys rules 3 and 4 of specification §1.
func checkRules(t *testing.T, in Input, plan []Upgrade) {
	t.Helper()
	taken := slotsTaken(plan)
	if taken > in.Slots {
		t.Fatalf("%d slots taken of %d", taken, in.Slots)
	}
	deployments := map[string]Deployment{}
	for _, d := range in.Deployments {
		deployments[d.ID] = d
	}
	targets := map[version.Package][]version.Version{}
	released := map[string]bool{}
	for p, list := range in.Releases {
		for _, r := range list {
			if !r.Yanked {
				targets[p] = append(targets[p], r.Version)
				released[fmt.Sprint(p, r.Version)] = true
			}
		}
	}
	planned := map[pair]bool{}
	for _, u := range plan {
		d := deployments[u.DeploymentID]
		running, runs := d.Packages[u.Package]
		key := pair{u.DeploymentID, u.Package}
		if !d.available(in.Day) || !runs || !released[fmt.Sprint(u.Package, u.Version)] ||
			u.Version.Compare(running) <= 0 || planned[key] {
			t.Fatalf("day %d: upgrade %v breaks rule 3 (running %v)", in.Day, u, running)
		}
		planned[key] = true
	}
	if taken == in.Slots {
		return
	}
	for _, e := range in.Exposures {
		d := deployments[e.DeploymentID]
		if !d.available(in.Day) || e.accepted(in.Day) || planned[pair{e.DeploymentID, e.Package}] {
			continue
		}
		for _, a := range in.Advisories {
			if a.ID != e.AdvisoryID {
				continue
			}
			for _, target := range targets[e.Package] {
				if target.Compare(d.Packages[e.Package]) > 0 && !version.Inside(target, a.Ranges) {
					t.Fatalf("day %d: %d of %d slots taken while %s %v -> %v would close %s",
						in.Day, taken, in.Slots, e.DeploymentID, e.Package, target, a.ID)
				}
			}
		}
	}
}

func TestPlansObeyTheRules(t *testing.T) {
	for seed := range uint64(4000) {
		r := rand.New(rand.NewPCG(seed, 1))
		in := fleet(r, 1+r.IntN(12), 1+r.IntN(6), 1+r.IntN(8), r.IntN(25))
		if seed%2 == 0 {
			accept(r, &in)
		}
		switch seed % 7 {
		case 0:
			in.Slots = 0
		case 1:
			in.Slots = 1000
		case 2:
			in.Slots = 1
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

func TestCoverMatchesTheRanges(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 2))
		in := fleet(r, 0, 1+r.IntN(3), 1+r.IntN(12), r.IntN(90))
		for name, p := range catalogOf(&in) {
			for i, release := range p.releases {
				for n, a := range p.advisories {
					if p.cover[i].has(n) != version.Inside(release.Version, a.Ranges) {
						t.Fatalf("seed %d: %v %v and %s %v disagree", seed, name, release.Version, a.ID, a.Ranges)
					}
				}
			}
		}
	}
}

// fullVolume is an input at the limits of specification §2.
func fullVolume(ecosystem version.Ecosystem, packages int) Input {
	in := Input{Day: 179, Slots: 1000, Releases: map[version.Package][]Release{}}
	named := func(i int) version.Package {
		return version.Package{Ecosystem: ecosystem, Name: fmt.Sprintf("p%d", i)}
	}
	release := func(n int) version.Version {
		return ver(string(ecosystem)+"/x", text(ecosystem, int64(n), false))
	}
	for i := range 3000 {
		name := named(i % packages)
		in.Releases[name] = append(in.Releases[name], Release{Version: release(i / packages)})
	}
	for i := range 600 {
		a := Advisory{ID: fmt.Sprintf("A%03d", i), Package: named(i % packages), Severity: 50, Likelihood: 100}
		for n := range 10 {
			start := n*3000/packages/10 + i%3
			low, high := release(start), release(start+2)
			a.Ranges = append(a.Ranges, version.Range{Introduced: &low, Fixed: &high})
		}
		in.Advisories = append(in.Advisories, a)
	}
	for i := range 300 {
		d := Deployment{ID: fmt.Sprintf("d%03d", i), Criticality: 3, Windows: everyDay,
			Packages: map[version.Package]version.Version{}}
		for n := range min(30, packages) {
			name := named((i + n) % packages)
			d.Packages[name] = in.Releases[name][(i*7+n)%len(in.Releases[name])].Version
		}
		in.Deployments = append(in.Deployments, d)
	}
	in.Exposures = opened(in)
	return in
}

func TestFullVolumeIsFast(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	for _, ecosystem := range []version.Ecosystem{version.Plain, version.Heron} {
		for _, packages := range []int{1, 30, 100} {
			in := fullVolume(ecosystem, packages)
			for name, policy := range map[string]func(Input) []Upgrade{"Plan": Plan, "StartingPolicy": StartingPolicy} {
				started := time.Now()
				got := policy(in)
				took := time.Since(started)
				t.Logf("%s, %s, %d packages, %d exposures: %d upgrades in %v", name, ecosystem, packages, len(in.Exposures), len(got), took)
				if took > 200*time.Millisecond && !raceDetector {
					t.Errorf("%s, %s, %d packages: took %v", name, ecosystem, packages, took)
				}
			}
		}
	}
}
