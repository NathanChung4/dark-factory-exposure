package planner

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"testing"
	"time"

	"exposure/internal/version"
)

// This file checks plans against requirements with nothing of the planner's
// own: it reads rules 3 and 4 from the input and tries every set of upgrades.

// move is one package of a deployment going to a release, by index.
type mv struct {
	pkg version.Package
	to  int
}

type referee struct{ in Input }

func (r referee) release(pkg version.Package, v version.Version) (Release, bool) {
	for _, rel := range r.in.Releases[pkg] {
		if rel.Version.Compare(v) == 0 {
			return rel, true
		}
	}
	return Release{}, false
}

// keeps reports whether every requirement of and on the upgraded packages of
// the deployment holds after the upgrades.
func (r referee) keeps(d Deployment, up map[version.Package]version.Version) bool {
	at := func(p version.Package) (version.Version, bool) {
		if v, ok := up[p]; ok {
			return v, true
		}
		v, ok := d.Packages[p]
		return v, ok
	}
	for p := range d.Packages {
		v, _ := at(p)
		rel, ok := r.release(p, v)
		if !ok {
			continue
		}
		for _, q := range rel.Requires {
			_, movedP := up[p]
			_, movedQ := up[q.Package]
			if !movedP && !movedQ {
				continue
			}
			have, runs := at(q.Package)
			if !runs || !q.Range.Contains(have) {
				return false
			}
		}
	}
	return true
}

// targets lists what the deployment's package may be upgraded to.
func (r referee) targets(d Deployment, p version.Package) []version.Version {
	var list []version.Version
	for _, rel := range r.in.Releases[p] {
		if !rel.Yanked && rel.Version.Compare(d.Packages[p]) > 0 {
			list = append(list, rel.Version)
		}
	}
	slices.SortFunc(list, version.Version.Compare)
	return list
}

func (r referee) advisory(id string) Advisory {
	for _, a := range r.in.Advisories {
		if a.ID == id {
			return a
		}
	}
	panic(id)
}

type taken map[string]bool

func slotName(deploymentID string, p version.Package, v version.Version) string {
	if p.Ecosystem == version.Plain {
		return deploymentID + "/" + p.Name
	}
	return string(p.Ecosystem) + "/" + p.Name + "@" + v.Key()
}

// smallest returns the fewest further upgrades of the deployment that rule 3
// allows with those it has, within the slots, and that close the exposure: 0 if
// no set does.
func (r referee) smallest(d Deployment, has map[version.Package]version.Version, used taken, e Exposure) int {
	if _, done := has[e.Package]; done {
		return 0
	}
	var open []version.Package
	for p := range d.Packages {
		if _, done := has[p]; !done {
			open = append(open, p)
		}
	}
	slices.SortFunc(open, version.Package.Compare)
	ranges := r.advisory(e.AdvisoryID).Ranges
	best := 0
	up := map[version.Package]version.Version{}
	for p, v := range has {
		up[p] = v
	}
	var try func(i, size, cost int)
	try = func(i, size, cost int) {
		if best != 0 && size >= best {
			return
		}
		if i == len(open) {
			v, moved := up[e.Package]
			if moved && !version.Inside(v, ranges) && r.keeps(d, up) {
				best = size
			}
			return
		}
		p := open[i]
		try(i+1, size, cost)
		for _, v := range r.targets(d, p) {
			more := 1
			if used[slotName(d.ID, p, v)] {
				more = 0
			}
			if int64(len(used)+cost+more) > r.in.Slots {
				continue
			}
			up[p] = v
			try(i+1, size+1, cost+more)
			delete(up, p)
		}
	}
	try(0, 0, 0)
	return best
}

// judge fails the test unless the plan obeys rules 3 and 4.
func (r referee) judge(t *testing.T, what string, plan []Upgrade) {
	t.Helper()
	used := taken{}
	ups := map[string]map[version.Package]version.Version{}
	for _, u := range plan {
		i := slices.IndexFunc(r.in.Deployments, func(d Deployment) bool { return d.ID == u.DeploymentID })
		d := r.in.Deployments[i]
		if !d.available(r.in.Day) {
			t.Fatalf("%s: %s is not available", what, d.ID)
		}
		if ups[d.ID] == nil {
			ups[d.ID] = map[version.Package]version.Version{}
		}
		if _, twice := ups[d.ID][u.Package]; twice {
			t.Fatalf("%s: %s %v twice", what, d.ID, u.Package)
		}
		if !slices.ContainsFunc(r.targets(d, u.Package), func(v version.Version) bool { return v.Compare(u.Version) == 0 }) {
			t.Fatalf("%s: %s %v may not go to %v", what, d.ID, u.Package, u.Version)
		}
		ups[d.ID][u.Package] = u.Version
		used[slotName(d.ID, u.Package, u.Version)] = true
	}
	if int64(len(used)) > r.in.Slots {
		t.Fatalf("%s: %d slots of %d", what, len(used), r.in.Slots)
	}
	for _, d := range r.in.Deployments {
		if ups[d.ID] != nil && !r.keeps(d, ups[d.ID]) {
			t.Fatalf("%s: %s breaks a requirement: %v\n%s", what, d.ID, plan, r.describe())
		}
	}
	if int64(len(used)) == r.in.Slots {
		return
	}
	for _, e := range r.in.Exposures {
		i := slices.IndexFunc(r.in.Deployments, func(d Deployment) bool { return d.ID == e.DeploymentID })
		d := r.in.Deployments[i]
		if !d.available(r.in.Day) {
			continue
		}
		if size := r.smallest(d, ups[d.ID], used, e); size > 0 {
			t.Fatalf("%s: %d of %d slots used while %d upgrades of %s would close %s\nplan %v\n%s",
				what, len(used), r.in.Slots, size, d.ID, e.AdvisoryID, plan, r.describe())
		}
	}
}

func (r referee) describe() string {
	text := fmt.Sprintf("day %d, slots %d\n", r.in.Day, r.in.Slots)
	for _, d := range r.in.Deployments {
		text += fmt.Sprintf("deployment %s windows %v runs %v\n", d.ID, d.Windows, d.Packages)
	}
	for p, list := range r.in.Releases {
		for _, rel := range list {
			text += fmt.Sprintf("release %v %v yanked=%v", p, rel.Version, rel.Yanked)
			for _, q := range rel.Requires {
				low, high := "", ""
				if q.Range.Introduced != nil {
					low = q.Range.Introduced.String()
				}
				if q.Range.Fixed != nil {
					high = q.Range.Fixed.String()
				}
				text += fmt.Sprintf(" needs %v [%s,%s)", q.Package, low, high)
			}
			text += "\n"
		}
	}
	for _, a := range r.in.Advisories {
		text += fmt.Sprintf("advisory %s %v", a.ID, a.Package)
		for _, rng := range a.Ranges {
			if rng.Introduced != nil {
				text += " from " + rng.Introduced.String()
			}
			if rng.Fixed != nil {
				text += " below " + rng.Fixed.String()
			}
		}
		text += "\n"
	}
	return text
}

// tangle is a small random fleet thick with requirements: chains, shared ones,
// rings, ones already broken and ones on packages that are not there.
func tangle(r *rand.Rand) Input {
	in := Input{Day: 7, Slots: r.Int64N(7), Releases: map[version.Package][]Release{}}
	ecosystem := []version.Ecosystem{version.Plain, version.Wren}[r.IntN(2)]
	count := 2 + r.IntN(4)
	named := func(i int) version.Package {
		return version.Package{Ecosystem: ecosystem, Name: fmt.Sprintf("p%d", i)}
	}
	// Packages differ in how many releases they have and in their numbers, so
	// that one package's releases cannot pass for another's.
	release := func(p, n int) version.Version {
		return ver(string(ecosystem)+"/x", fmt.Sprintf("1.%d.%d", n, p))
	}
	versions := make([]int, count)
	for i := range versions {
		versions[i] = 2 + r.IntN(3)
	}
	bounds := func(p int) version.Range {
		var rng version.Range
		low, high := r.IntN(versions[p]), 1+r.IntN(versions[p])
		if r.IntN(3) > 0 {
			v := release(p, low)
			rng.Introduced = &v
		}
		if r.IntN(3) > 0 {
			v := release(p, max(high, low+1))
			rng.Fixed = &v
		}
		return rng
	}
	for i := range count {
		for n := range versions[i] {
			rel := Release{Version: release(i, n), Yanked: r.IntN(12) == 0}
			for q := range count {
				if q != i && r.IntN(4) == 0 {
					rel.Requires = append(rel.Requires, Requirement{named(q), bounds(q)})
				}
			}
			in.Releases[named(i)] = append(in.Releases[named(i)], rel)
		}
	}
	for i := range 1 + r.IntN(4) {
		p := r.IntN(count)
		a := Advisory{ID: fmt.Sprintf("A%d", i), Package: named(p), Severity: 1 + r.Int64N(100), Likelihood: r.Int64N(1000)}
		high := release(p, 1+r.IntN(versions[p]))
		a.Ranges = []version.Range{{Fixed: &high}}
		if r.IntN(4) == 0 {
			low := release(p, r.IntN(versions[p]))
			a.Ranges = []version.Range{{Introduced: &low, Fixed: &high}}
		}
		in.Advisories = append(in.Advisories, a)
	}
	for i := range 1 + r.IntN(4) {
		d := Deployment{ID: fmt.Sprintf("d%d", i), Criticality: 1 + r.Int64N(5), Windows: []int64{0},
			Packages: map[version.Package]version.Version{}}
		if r.IntN(10) == 0 {
			d.Windows = []int64{1}
		}
		for p := range count {
			if r.IntN(8) > 0 {
				d.Packages[named(p)] = release(p, r.IntN(versions[p])*r.IntN(2))
			}
		}
		in.Deployments = append(in.Deployments, d)
	}
	in.Exposures = opened(in)
	return in
}

func TestPlansKeepRequirementsAndLeaveNoSetBehind(t *testing.T) {
	rounds := 30000
	if raceDetector {
		rounds = 2000
	}
	for seed := range rounds {
		in := tangle(rand.New(rand.NewPCG(uint64(seed), 3)))
		judge := referee{in}
		judge.judge(t, fmt.Sprintf("seed %d Plan", seed), Plan(in))
		judge.judge(t, fmt.Sprintf("seed %d StartingPolicy", seed), StartingPolicy(in))
	}
}

// The set search itself, with and without upgrades the plan already holds, must
// find a set exactly as small as the smallest of all sets.
func TestTheSmallestSetIsTheSmallest(t *testing.T) {
	rounds := 30000
	if raceDetector {
		rounds = 2000
	}
	sizes := map[int]int{}
	for seed := range rounds {
		r := rand.New(rand.NewPCG(uint64(seed), 11))
		in := tangle(r)
		judge := referee{in}
		shapes := newShapes(newCatalog(&in))
		for _, e := range in.Exposures {
			d := in.Deployments[slices.IndexFunc(in.Deployments, func(d Deployment) bool { return d.ID == e.DeploymentID })]
			a := newAssignment(shapes.of(d.Packages))
			l, has, used := newLedger(in.Slots), map[version.Package]version.Version{}, taken{}
			// Sometimes the plan already holds an upgrade of the deployment.
			if at := r.IntN(len(a.shape.vars)); r.IntN(2) == 0 && a.shape.vars[at].state != nil && l.left() > 0 {
				v := &a.shape.vars[at]
				for to := v.move.next; to < len(v.state.releases); to++ {
					if !v.state.releases[to].Yanked && a.allows(at, to) {
						a.set(at, to)
						l.take(d.ID, v.pkg, v.state, to)
						has[v.pkg] = v.state.releases[to].Version
						used[slotName(d.ID, v.pkg, v.state.releases[to].Version)] = true
						break
					}
				}
			}
			at := a.shape.local[e.Package]
			if a.to[at] >= 0 {
				continue
			}
			ranges := judge.advisory(e.AdvisoryID).Ranges
			set, _ := smallestSet(&a, l, at, func(to int) bool {
				return !version.Inside(a.shape.vars[at].state.releases[to].Version, ranges)
			}, &allowance{closingWork}, true)
			want := judge.smallest(d, has, used, e)
			if len(set) != want {
				t.Fatalf("seed %d: a set of %d upgrades of %s closes %s, found %d\nholding %v\n%s",
					seed, want, d.ID, e.AdvisoryID, len(set), has, judge.describe())
			}
			sizes[want]++
		}
	}
	t.Logf("sets by size: %v", sizes)
}

// A plan must not turn on the order a map happens to be read in.
func TestTheSameInputGetsTheSamePlan(t *testing.T) {
	for _, in := range []Input{
		linked(version.Wren, 30, 3, 2, 3), linked(version.Plain, 30, 3, 2, 3),
		fullVolume(version.Heron, 30),
	} {
		want := Plan(in)
		for range 10 {
			if got := Plan(in); !slices.Equal(got, want) {
				t.Fatalf("plans differ: %d and %d upgrades", len(want), len(got))
			}
		}
	}
}

// chained is a deployment whose packages each require the next one up to the
// release they are at, so that closing the last moves them all.
func chained(length int, slots int64) Input {
	in := Input{Day: 0, Slots: slots, Releases: map[version.Package][]Release{}}
	name := func(i int) string { return fmt.Sprintf("wren/p%d", i) }
	runs := map[version.Package]version.Version{}
	for i := range length {
		list := releases(name(i), "1.0.0", "2.0.0")
		if i > 0 {
			list[0].Requires = []Requirement{{pkg(name(i - 1)), between(name(i-1), "", "2.0.0")[0]}}
			list[1].Requires = []Requirement{{pkg(name(i - 1)), between(name(i-1), "2.0.0", "")[0]}}
		}
		in.Releases[pkg(name(i))] = list
		runs[pkg(name(i))] = ver(name(i), "1.0.0")
	}
	in.Advisories = []Advisory{{ID: "A1", Package: pkg(name(0)), Ranges: between(name(0), "", "2.0.0"), Severity: 50}}
	in.Deployments = []Deployment{{ID: "d1", Criticality: 3, Windows: everyDay, Packages: runs}}
	in.Exposures = opened(in)
	return in
}

func TestAChainMovesAllTogetherOrNotAtAll(t *testing.T) {
	for _, length := range []int{2, 4, 9} {
		for name, policy := range map[string]func(Input) []Upgrade{"Plan": Plan, "StartingPolicy": StartingPolicy} {
			if got := policy(chained(length, int64(length))); len(got) != length {
				t.Errorf("%s, chain of %d with room: %v", name, length, got)
			}
			if got := policy(chained(length, int64(length-1))); len(got) != 0 {
				t.Errorf("%s, chain of %d a slot short: %v", name, length, got)
			}
		}
	}
}

// The example of the specification: two clients hold libz below 1.1.0.
func TestTheSpecificationsExample(t *testing.T) {
	below := func(fixed string) version.Range { return between("wren/x", "", fixed)[0] }
	from := func(low, high string) version.Range { return between("wren/x", low, high)[0] }
	libz, api, worker := pkg("wren/libz"), pkg("wren/api"), pkg("wren/worker")
	in := Input{Slots: 3, Releases: map[version.Package][]Release{
		libz:   releases("wren/libz", "1.0.0", "1.1.0", "2.0.0"),
		api:    releases("wren/api", "1.0.0", "2.0.0"),
		worker: releases("wren/worker", "1.0.0", "2.0.0"),
	}}
	in.Releases[api][0].Requires = []Requirement{{libz, below("1.1.0")}}
	in.Releases[worker][0].Requires = []Requirement{{libz, below("1.1.0")}}
	in.Releases[api][1].Requires = []Requirement{{libz, from("1.1.0", "")}}
	in.Releases[worker][1].Requires = []Requirement{{libz, from("1.1.0", "2.0.0")}}
	in.Advisories = []Advisory{{ID: "A1", Package: libz, Ranges: between("wren/libz", "", "1.1.0"), Severity: 80}}
	in.Deployments = []Deployment{{ID: "d1", Criticality: 1, Windows: everyDay,
		Packages: running("wren/libz", "1.0.0", "wren/api", "1.0.0", "wren/worker", "1.0.0")}}
	in.Exposures = opened(in)

	want := []Upgrade{upgrade("d1", "wren/api", "2.0.0"), upgrade("d1", "wren/libz", "1.1.0"), upgrade("d1", "wren/worker", "2.0.0")}
	for name, policy := range map[string]func(Input) []Upgrade{"Plan": Plan, "StartingPolicy": StartingPolicy} {
		got := policy(in)
		slices.SortFunc(got, func(a, b Upgrade) int { return a.Package.Compare(b.Package) })
		if !slices.EqualFunc(got, want, func(a, b Upgrade) bool { return a.Package == b.Package && a.Version.Compare(b.Version) == 0 }) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// linked is fullVolume with every release requiring the packages that follow
// its own, within a window of releases around its own, on deployments that run
// one release number throughout: closing anything moves its neighbours too.
func linked(ecosystem version.Ecosystem, packages, width, below, above int) Input {
	in := fullVolume(ecosystem, packages)
	named := func(i int) version.Package {
		return version.Package{Ecosystem: ecosystem, Name: fmt.Sprintf("p%d", i)}
	}
	for i := range packages {
		list := in.Releases[named(i)]
		for n := range list {
			low, high := list[max(n-below, 0)].Version, list[min(n+above, len(list)-1)].Version
			for next := i + 1; next <= i+width && next < packages; next++ {
				list[n].Requires = append(list[n].Requires,
					Requirement{named(next), version.Range{Introduced: &low, Fixed: &high}})
			}
		}
	}
	for i := range in.Deployments {
		for pkg := range in.Deployments[i].Packages {
			list := in.Releases[pkg]
			in.Deployments[i].Packages[pkg] = list[i*7%len(list)].Version
		}
	}
	in.Exposures = opened(in)
	return in
}

// The specification allows a request a second. A plan takes about 300 ms or less
// where releases require a few others, and under a second where they require ten.
// The limit leaves room for a loaded machine, and still catches a search that
// has gone back to taking seconds.
func TestFullVolumeWithRequirementsIsFast(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	timed := func(fleet string, in Input) {
		for name, policy := range map[string]func(Input) []Upgrade{"Plan": Plan, "StartingPolicy": StartingPolicy} {
			started := time.Now()
			got := policy(in)
			took := time.Since(started)
			t.Logf("%s, %s, %d exposures: %d upgrades in %v", name, fleet, len(in.Exposures), len(got), took)
			if took > 1500*time.Millisecond && !raceDetector {
				t.Errorf("%s, %s: took %v", name, fleet, took)
			}
		}
	}
	for _, ecosystem := range []version.Ecosystem{version.Plain, version.Wren} {
		for _, shape := range []struct{ width, below, above int }{
			{1, 2, 3}, {1, 30, 2}, {3, 2, 3}, {10, 2, 3}, {10, 8, 9},
		} {
			for _, packages := range []int{30, 100} {
				timed(fmt.Sprintf("%s %v of %d packages", ecosystem, shape, packages),
					linked(ecosystem, packages, shape.width, shape.below, shape.above))
			}
		}
		timed(fmt.Sprintf("%s ten random requirements a release", ecosystem), tied(ecosystem))
	}
}
