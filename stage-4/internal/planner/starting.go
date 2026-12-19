package planner

import (
	"cmp"
	"slices"

	"exposure/internal/version"
)

// The starting policy's searches share an allowance that shrinks with every
// distinct list of packages, since each costs time of its own.
const (
	closingWork      = 120_000_000 // for the sets that close an exposure
	listWork         = 800_000     // taken off that for each list of packages
	leastClosingWork = 20_000_000  // what is left however many lists there are
	leastWork        = 100_000     // what each search may do when that is spent
)

// closingAllowance is what the sets that close exposures may take, among so
// many lists of packages.
func closingAllowance(lists int) allowance {
	return allowance{max(leastClosingWork, closingWork-lists*listWork)}
}

// StartingPolicy is the starting policy of the specification (§14, as stage 3
// has it): the baseline our planner is measured against.
func StartingPolicy(in Input) []Upgrade {
	w := newWalk(in)
	for {
		if w.singles() {
			continue
		}
		if !w.set() {
			return w.upgrades
		}
	}
}

// candidate is an open exposure on a deployment the plan may upgrade.
type candidate struct {
	weight int64
	unit   *walker
	a      *Advisory
	at     int // the variable of the exposed package
	number int // of the advisory among its package's

	// The unit and ledger last found wanting, so that nothing is tried twice.
	noSingle, noSet stamp
}

type walker struct {
	id     string
	a      assignment
	joined int // slots taken that it could join
}

// stamp changes whenever an upgrade that failed might now be allowed: the
// deployment has moved something else, or there is one more slot it can join.
type stamp struct{ moved, joined int }

// walk is the policy's progress through its list.
type walk struct {
	candidates []candidate
	ledger     *ledger
	running    map[version.Package][]*walker
	upgrades   []Upgrade

	closing allowance       // the work left for the searches
	failed  map[sought]bool // sets searched for in vain
}

// sought is a search for a set that closes one advisory.
type sought struct {
	attempt
	advisory int // its number among the package's
}

func newWalk(in Input) *walk {
	w := &walk{ledger: newLedger(in.Slots), running: map[version.Package][]*walker{}, upgrades: []Upgrade{},
		failed: map[sought]bool{}}
	shapes := newShapes(newCatalog(&in))
	deployments := make(map[string]*Deployment, len(in.Deployments))
	for i := range in.Deployments {
		deployments[in.Deployments[i].ID] = &in.Deployments[i]
	}
	advisories := make(map[string]*Advisory, len(in.Advisories))
	for i := range in.Advisories {
		advisories[in.Advisories[i].ID] = &in.Advisories[i]
	}
	units := map[string]*walker{}
	for _, e := range in.Exposures {
		d, a := deployments[e.DeploymentID], advisories[e.AdvisoryID]
		if d == nil || a == nil || !d.available(in.Day) {
			continue
		}
		unit := units[d.ID]
		if unit == nil {
			unit = &walker{id: d.ID, a: newAssignment(shapes.of(d.Packages))}
			units[d.ID] = unit
			for pkg := range d.Packages {
				w.running[pkg] = append(w.running[pkg], unit)
			}
		}
		at, runs := unit.a.shape.local[e.Package]
		if !runs || unit.a.shape.vars[at].state == nil {
			continue
		}
		number, known := slices.BinarySearchFunc(unit.a.shape.vars[at].state.advisories, a.ID,
			func(other *Advisory, id string) int { return cmp.Compare(other.ID, id) })
		if !known {
			continue
		}
		weight := d.Criticality * a.Severity
		if a.exploitedBy(in.Day) {
			weight *= exploitedFactor
		}
		if in.Day > e.FixBy {
			weight *= overdueFactor
		}
		w.candidates = append(w.candidates, candidate{weight: weight, unit: unit, a: a, at: at, number: number,
			noSingle: stamp{-1, -1}, noSet: stamp{-1, -1}})
	}
	// The walk looks for sets again each time it has added one, and so has less
	// time to spare for each list.
	w.closing = closingAllowance(2 * len(shapes.byList))
	slices.SortFunc(w.candidates, func(a, b candidate) int {
		return cmp.Or(
			cmp.Compare(b.weight, a.weight),
			cmp.Compare(a.unit.id, b.unit.id),
			cmp.Compare(a.a.ID, b.a.ID),
		)
	})
	return w
}

func (w *walk) stamp(u *walker) stamp { return stamp{len(u.a.moved), u.joined} }

// closes reports whether the release is outside the candidate's advisory.
func (c *candidate) closes(to int) bool {
	return !c.unit.a.shape.vars[c.at].state.cover[to].has(c.number)
}

// singles walks the list once, adding for each exposure the oldest release that
// closes it and that rule 3 allows. It reports whether it added any.
func (w *walk) singles() bool {
	added := false
	for i := range w.candidates {
		c := &w.candidates[i]
		u := c.unit
		if u.a.to[c.at] >= 0 || c.noSingle == w.stamp(u) {
			continue
		}
		c.noSingle = w.stamp(u)
		v := &u.a.shape.vars[c.at]
		for to := v.move.next; to < len(v.state.releases); to++ {
			if v.state.releases[to].Yanked || !c.closes(to) || !u.a.allows(c.at, to) ||
				w.ledger.cost(u.id, v.pkg, v.state, to) > w.ledger.left() {
				continue
			}
			w.add(u, step{c.at, to})
			added = true
			break
		}
	}
	return added
}

// set adds, for the first exposure on the list that some set of upgrades would
// close, such a set with the fewest upgrades. It reports whether there was one.
func (w *walk) set() bool {
	for i := range w.candidates {
		c := &w.candidates[i]
		u := c.unit
		if u.a.to[c.at] >= 0 || c.noSet == w.stamp(u) {
			continue
		}
		c.noSet = w.stamp(u)
		// Deployments that run the same list, and have moved the same, share
		// what a search found.
		key := sought{attempt{u.a.shape, c.at, u.a.describe(), w.ledger.bearing(u.joined, len(u.a.to))}, c.number}
		if w.failed[key] {
			continue
		}
		set, _, work := smallestSet(&u.a, w.ledger, c.at, c.closes, max(w.closing.left, leastWork), true)
		w.closing.draw(work)
		if set == nil {
			w.failed[key] = true
			continue
		}
		for _, s := range set {
			w.add(u, s)
		}
		return true
	}
	return false
}

func (w *walk) add(u *walker, s step) {
	v := &u.a.shape.vars[s.at]
	if w.ledger.take(u.id, v.pkg, v.state, s.to) && v.pkg.Ecosystem != version.Plain {
		for _, other := range w.running[v.pkg] {
			other.joined++
		}
	}
	u.a.set(s.at, s.to)
	w.upgrades = append(w.upgrades, Upgrade{u.id, v.pkg, v.state.releases[s.to].Version})
}

// pair names what a plan may upgrade at most once.
type pair struct {
	deploymentID string
	pkg          version.Package
}

// sortedReleases returns each package's releases, oldest first.
func sortedReleases(releases map[version.Package][]Release) map[version.Package][]Release {
	sorted := make(map[version.Package][]Release, len(releases))
	for pkg, list := range releases {
		list = slices.Clone(list)
		slices.SortFunc(list, func(a, b Release) int { return a.Version.Compare(b.Version) })
		sorted[pkg] = list
	}
	return sorted
}

// newerThan returns the index of the first of the sorted releases newer than v.
func newerThan(sorted []Release, v version.Version) int {
	i, found := slices.BinarySearchFunc(sorted, v, func(r Release, v version.Version) int {
		return r.Version.Compare(v)
	})
	if found {
		i++
	}
	return i
}
