package planner

import (
	"fmt"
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

// left counts, directly from the input, the exposures that one upgrade or a pair
// of them could still close after the plan.
func left(in Input, plan []Upgrade) (singles, pairs int) {
	judge := referee{in}
	moved := map[string]map[version.Package]version.Version{}
	taken := map[string]bool{}
	for _, up := range plan {
		if moved[up.DeploymentID] == nil {
			moved[up.DeploymentID] = map[version.Package]version.Version{}
		}
		moved[up.DeploymentID][up.Package] = up.Version
		taken[fmt.Sprint(up.Package, up.Version.Key())] = true
	}
	free := func(p version.Package, v version.Version) bool { return taken[fmt.Sprint(p, v.Key())] }
	// A pair is only of packages that some release ties together.
	tied := map[version.Package]map[version.Package]bool{}
	tie := func(a, b version.Package) {
		if tied[a] == nil {
			tied[a] = map[version.Package]bool{}
		}
		tied[a][b] = true
	}
	for p, list := range in.Releases {
		for _, r := range list {
			for _, req := range r.Requires {
				tie(p, req.Package)
				tie(req.Package, p)
			}
		}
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
		up := moved[d.ID]
		if up == nil {
			up = map[version.Package]version.Version{}
			moved[d.ID] = up
		}
		if _, done := up[p]; done {
			continue
		}
		closes := func(v version.Version) bool {
			return slices.ContainsFunc(open[key], func(a string) bool { return !version.Inside(v, ranges[a]) })
		}
		single, pair := false, false
		for _, v := range judge.targets(d, p) {
			if single || !closes(v) {
				continue
			}
			cost := 0
			if !free(p, v) {
				cost = 1
			}
			up[p] = v
			if int64(len(taken)+cost) <= in.Slots && judge.keeps(d, up) {
				single = true
			}
			for q := range tied[p] {
				if _, done := up[q]; done || single || pair {
					continue
				}
				if _, runs := d.Packages[q]; !runs {
					continue
				}
				for _, w := range judge.targets(d, q) {
					both := cost
					if !free(q, w) {
						both++
					}
					up[q] = w
					if int64(len(taken)+both) <= in.Slots && judge.keeps(d, up) {
						pair = true
						break
					}
				}
				delete(up, q)
			}
			delete(up, p)
		}
		if single {
			singles++
		} else if pair {
			pairs++
		}
	}
	return singles, pairs
}

func TestNoSmallSetIsLeftAtFullVolume(t *testing.T) {
	if raceDetector {
		t.Skip("one thread's work, which the race detector slows several times over")
	}
	for seed := range uint64(2) {
		in := sparse(rand.New(rand.NewPCG(seed, 38)))
		plan := Plan(in)
		singles, pairs := left(in, plan)
		t.Logf("seed %d: %d exposures, %d upgrades; left open: %d by one upgrade, %d by two", seed, len(in.Exposures), len(plan), singles, pairs)
		if singles > 0 || pairs > 0 {
			t.Errorf("seed %d: the plan leaves %d exposures one upgrade would close and %d a pair would", seed, singles, pairs)
		}
	}
}
