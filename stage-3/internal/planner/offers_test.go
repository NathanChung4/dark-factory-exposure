package planner

import (
	"fmt"
	"math/rand/v2"
	"sync/atomic"
	"testing"

	"exposure/internal/version"
)

// sized is a fleet of 300 deployments with its other sizes drawn across what
// stage 1 §2 allows: up to 100 packages, 3,000 releases and 600 advisories, each
// release requiring up to 8 other packages within a range of releases.
func sized(r *rand.Rand) Input {
	packages := 1 + r.IntN(100)
	each := 1 + r.IntN(min(100, 3000/packages))
	asks, width := r.IntN(min(9, packages)), 1+r.IntN(each)
	ecosystem := []string{"", "wren/"}[r.IntN(2)]
	name := func(p int) string { return fmt.Sprintf("%sp%02d", ecosystem, p) }
	number := func(n int) string { return fmt.Sprintf("1.%d.0", n) }
	in := Input{Day: 7, Slots: 1 + r.Int64N(1000), Releases: map[version.Package][]Release{}}
	for p := range packages {
		for n := range each {
			rel := Release{Version: ver(name(p), number(n))}
			for k := range asks {
				other := (p + 1 + k*(packages-1)/asks) % packages
				low := max(0, n-r.IntN(width))
				rng := between(name(other), number(min(low, each-1)), "")
				if low+width < each {
					rng = between(name(other), number(low), number(low+width))
				}
				rel.Requires = append(rel.Requires, Requirement{pkg(name(other)), rng[0]})
			}
			in.Releases[pkg(name(p))] = append(in.Releases[pkg(name(p))], rel)
		}
	}
	for a := range r.IntN(601) {
		p := r.IntN(packages)
		in.Advisories = append(in.Advisories, Advisory{ID: fmt.Sprintf("A%03d", a), Package: pkg(name(p)),
			Ranges: between(name(p), "", number(1+r.IntN(each))), Severity: 1 + r.Int64N(100), Likelihood: r.Int64N(1001)})
	}
	for i := range 300 {
		d := Deployment{ID: fmt.Sprintf("d%03d", i), Criticality: 1 + r.Int64N(5), Windows: everyDay,
			Packages: map[version.Package]version.Version{}}
		// Deployments run a few lists of packages, or each its own.
		for _, p := range r.Perm(packages)[:min(30, packages)] {
			d.Packages[pkg(name(p))] = ver(name(p), number(r.IntN(1+each/3)))
		}
		in.Deployments = append(in.Deployments, d)
	}
	in.Exposures = opened(in)
	return in
}

// checked is the checks of rule 3 made on the board's deployments so far.
func checked(b *board) int {
	sum := 0
	for _, u := range b.units {
		sum += u.a.checks
	}
	return sum
}

// linearPass is the most that trying every release for every exposure, and the
// sets the plan keeps, can check: it grows with the exposures and no faster.
func linearPass(in Input) int {
	requirements := 0
	for _, list := range in.Releases {
		for _, r := range list {
			requirements = max(requirements, len(r.Requires))
		}
	}
	running := map[string]int{}
	for _, d := range in.Deployments {
		running[d.ID] = len(d.Packages)
	}
	sum, seen := 0, map[string]bool{}
	for _, e := range in.Exposures {
		key := e.DeploymentID + " " + e.Package.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		n := running[e.DeploymentID]
		one := 1 + n*(1+requirements) + requirements + n // allows, at its dearest
		sum += len(in.Releases[e.Package])*one + (largeSets+1)*n*(requirements+n)
	}
	return sum
}

// What is checked in making a plan is bounded by the pricing allowance and one
// pass over the exposures, however many the deployments, offers and purchases.
// Counts do not depend on the machine.
func TestPlanningWorkIsBounded(t *testing.T) {
	if raceDetector {
		t.Skip("counts, which the race detector has no bearing on")
	}
	const fleets = 200
	var ranOut atomic.Int64
	t.Run("fleets", func(t *testing.T) {
		for seed := range uint64(fleets) {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				r := rand.New(rand.NewPCG(seed, 34))
				in := sized(r)
				share := priceWork
				if seed%2 == 1 {
					share = 1 + r.IntN(2_000) // so little that it runs out
				}
				b := newBoard(&in)
				b.pricing = allowance{share}
				priced, finished := 0, 0
				for more := true; more; {
					start := checked(b)
					b.fill()
					filled := checked(b)
					more = b.complete()
					priced += filled - start
					finished += checked(b) - filled
				}
				if b.pricing.left == 0 {
					ranOut.Add(1)
				}
				// The last evaluation may run past the allowance: one offer
				// taken on one deployment.
				const one = 100_000
				if priced > share+one {
					t.Errorf("priced with %d checks, allowed %d", priced, share)
				}
				if pass := linearPass(in); finished > pass+smallWork+one {
					t.Errorf("finished with %d checks, one pass is %d and small sets may take %d", finished, pass, smallWork)
				}
				r2 := referee{in}
				plan := b.upgrades()
				if slots := slotsTaken(plan); slots > in.Slots {
					t.Errorf("%d slots of %d", slots, in.Slots)
				}
				moves := map[string]map[version.Package]version.Version{}
				for _, up := range plan {
					if moves[up.DeploymentID] == nil {
						moves[up.DeploymentID] = map[version.Package]version.Version{}
					}
					moves[up.DeploymentID][up.Package] = up.Version
				}
				for _, d := range in.Deployments {
					if moves[d.ID] != nil && !r2.keeps(d, moves[d.ID]) {
						t.Fatalf("rule 3 broken on %s", d.ID)
					}
				}
			})
		}
	})
	n := ranOut.Load()
	t.Logf("the allowance ran out on %d fleets of %d", n, fleets)
	if n < fleets/4 {
		t.Errorf("the allowance ran out on only %d fleets of %d, too few to show it holds", n, fleets)
	}
}
