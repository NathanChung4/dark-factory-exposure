package planner

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"exposure/internal/version"
)

// sparse is 300 deployments, each running 30 of 35 packages at its own
// releases, where each of 10 releases requires 2 other packages within a range.
func sparse(r *rand.Rand) Input {
	const packages, each, asks, width = 35, 10, 2, 9
	name := func(p int) string { return fmt.Sprintf("heron/p%02d", p) }
	number := func(n int) string { return fmt.Sprintf("1.%d.0", n) }
	in := Input{Day: 7, Slots: 1000, Releases: map[version.Package][]Release{}}
	for p := range packages {
		for n := range each {
			rel := Release{Version: ver(name(p), number(n))}
			for _, other := range r.Perm(packages - 1)[:asks] {
				if other >= p {
					other++
				}
				low := r.IntN(each) - r.IntN(width)
				high := low + width
				if n == 0 {
					low, high = 0, 1 // what runs fits together
				}
				rng := version.Range{}
				if low > 0 {
					v := ver(name(other), number(low))
					rng.Introduced = &v
				}
				if high < each {
					v := ver(name(other), number(max(high, 1)))
					rng.Fixed = &v
				}
				rel.Requires = append(rel.Requires, Requirement{pkg(name(other)), rng})
			}
			in.Releases[pkg(name(p))] = append(in.Releases[pkg(name(p))], rel)
		}
	}
	for a := range 600 {
		p := r.IntN(30)
		in.Advisories = append(in.Advisories, Advisory{ID: fmt.Sprintf("A%03d", a), Package: pkg(name(p)),
			Ranges: between(name(p), "", number(1+r.IntN(3))), Severity: 1 + r.Int64N(100), Likelihood: r.Int64N(1001)})
	}
	for i := range 300 {
		d := Deployment{ID: fmt.Sprintf("d%03d", i), Criticality: 1 + r.Int64N(5), Windows: everyDay,
			Packages: map[version.Package]version.Version{}}
		for _, p := range r.Perm(packages)[:30] {
			d.Packages[pkg(name(p))] = ver(name(p), number(0))
		}
		in.Deployments = append(in.Deployments, d)
	}
	in.Exposures = opened(in)
	return in
}

// broken returns the package that would have to move for a requirement broken
// by the upgrades to hold, and whether any requirement is broken. The name is
// empty when no move can mend it.
func broken(in Input, d Deployment, up map[version.Package]version.Version) (version.Package, bool) {
	judge := referee{in}
	at := func(p version.Package) (version.Version, bool) {
		if v, moved := up[p]; moved {
			return v, true
		}
		v, runs := d.Packages[p]
		return v, runs
	}
	for p := range d.Packages {
		v, _ := at(p)
		release, _ := judge.release(p, v)
		_, mine := up[p]
		for _, req := range release.Requires {
			held, runs := at(req.Package)
			_, theirs := up[req.Package]
			if !mine && !theirs || runs && req.Range.Contains(held) {
				continue
			}
			switch {
			case runs && !theirs:
				return req.Package, true
			case !mine:
				return p, true
			}
			return version.Package{}, true
		}
	}
	return version.Package{}, false
}

// joins reports whether the upgrades, with at most more others that mend what
// they break, keep rule 3 and fit the slots that the plan has not taken. The
// packages in fixed, which the plan moves, cannot move again.
func joins(in Input, d Deployment, up, fixed map[version.Package]version.Version, taken map[string]bool, more int) bool {
	other, any := broken(in, d, up)
	if !any {
		cost := 0
		for p, v := range up {
			if !taken[slotName(d.ID, p, v)] {
				cost++
			}
		}
		return int64(len(taken)+cost) <= in.Slots
	}
	if _, moved := fixed[other]; moved || more == 0 || other.Name == "" {
		return false
	}
	for _, v := range (referee{in}).targets(d, other) {
		up[other] = v
		done := joins(in, d, up, fixed, taken, more-1)
		delete(up, other)
		if done {
			return true
		}
	}
	return false
}

// judged is the size of set up to which the plan must leave none out.
const judged = 4

// left counts, directly from the input, the exposures that one upgrade, or a set
// of up to four of them, could still close after the plan, by the size of the
// smallest such set.
func left(in Input, plan []Upgrade) (bySize [judged]int) {
	judge := referee{in}
	moved := map[string]map[version.Package]version.Version{}
	taken := map[string]bool{}
	for _, up := range plan {
		if moved[up.DeploymentID] == nil {
			moved[up.DeploymentID] = map[version.Package]version.Version{}
		}
		moved[up.DeploymentID][up.Package] = up.Version
		taken[slotName(up.DeploymentID, up.Package, up.Version)] = true
	}
	ranges := map[string][]version.Range{}
	for _, a := range in.Advisories {
		ranges[a.ID] = a.Ranges
	}
	deployments := map[string]Deployment{}
	for _, d := range in.Deployments {
		deployments[d.ID] = d
	}
	// The advisories each deployment has to each package, taken together.
	type held struct{ d, p string }
	open := map[held][]string{}
	var order []held
	named := map[string]version.Package{}
	for _, e := range in.Exposures {
		key := held{e.DeploymentID, e.Package.Name}
		if open[key] == nil {
			order = append(order, key)
		}
		open[key], named[e.Package.Name] = append(open[key], e.AdvisoryID), e.Package
	}
	for _, key := range order {
		d, p := deployments[key.d], named[key.p]
		up := map[version.Package]version.Version{}
		maps.Copy(up, moved[d.ID])
		if _, done := up[p]; done {
			continue
		}
		closes := func(v version.Version) bool {
			return slices.ContainsFunc(open[key], func(a string) bool { return !version.Inside(v, ranges[a]) })
		}
		// The plan's own moves of the deployment stay as they are.
		rest := d
		rest.Packages = maps.Clone(d.Packages)
		maps.Copy(rest.Packages, up)
		added := map[version.Package]version.Version{}
	sizes:
		for size := 1; size <= judged; size++ {
			for _, v := range judge.targets(d, p) {
				if !closes(v) {
					continue
				}
				added[p] = v
				done := joins(in, rest, added, up, taken, size-1)
				delete(added, p)
				if done {
					bySize[size-1]++
					break sizes
				}
			}
		}
	}
	return bySize
}

func TestNoSmallSetIsLeftAtFullVolume(t *testing.T) {
	if raceDetector {
		t.Skip("one thread's work, which the race detector slows several times over")
	}
	for seed := range uint64(2) {
		in := sparse(rand.New(rand.NewPCG(seed, 38)))
		plan := Plan(in)
		missed := left(in, plan)
		t.Logf("seed %d: %d upgrades; exposures left that sets of 1 to %d upgrades would close: %v", seed, len(plan), judged, missed)
		if missed != [judged]int{} {
			t.Errorf("seed %d: the plan leaves small sets out, by size %v", seed, missed)
		}
	}
}
