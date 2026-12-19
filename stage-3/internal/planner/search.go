package planner

import (
	"math"
	"slices"

	"exposure/internal/version"
)

// The searches of a plan are bounded by their work, in releases looked at, and
// never by the clock, so that the same input gets the same plan in a bounded
// time. A search draws on an allowance that the whole plan shares, so that one
// hard deployment can have nearly all of it and a full fleet still ends in time.
// Every distinct list of packages costs time of its own, and so takes from it.
const (
	closingWork      = 120_000_000 // for the sets that close an exposure
	listWork         = 800_000     // taken off that for each list of packages
	leastClosingWork = 20_000_000  // what is left however many lists there are
	aheadWork        = 5_000_000   // for the sets that only move further ahead
	leastWork        = 100_000     // what each search may do when that is spent
	firstWork        = 100_000     // for the preferred order to find a set
	improveWork      = 200_000     // the most for a plan to find a smaller set
	leastImproveWork = 10_000      // and the least
	exactWork        = 20_000_000  // the most to show that no set is smaller
)

// closingAllowance is what the sets that close exposures may take, among so
// many lists of packages.
func closingAllowance(lists int) allowance {
	return allowance{max(leastClosingWork, closingWork-lists*listWork)}
}

// allowance is the work left for the searches that share it.
type allowance struct{ left int }

// ledger is the slots a plan has taken.
type ledger struct {
	limit  int64
	taken  map[slot]bool
	shared map[version.Package]bitset // releases whose slot any deployment may join
}

func newLedger(limit int64) *ledger {
	return &ledger{limit: max(0, limit), taken: map[slot]bool{}, shared: map[version.Package]bitset{}}
}

func (l *ledger) left() int { return int(l.limit) - len(l.taken) }

// bearing is what a search's outcome depends on of the slots it could join,
// for a deployment of so many packages: nothing while there is a new slot for
// each.
func (l *ledger) bearing(joined, packages int) int {
	if l.left() >= packages {
		return 0
	}
	return joined
}

// cost is how many new slots the upgrade takes: none or one.
func (l *ledger) cost(deploymentID string, pkg version.Package, state *packageState, to int) int {
	if pkg.Ecosystem == version.Plain {
		if l.taken[slotOf(deploymentID, pkg, state.releases[to].Version)] {
			return 0
		}
	} else if has(l.shared[pkg], to) {
		return 0
	}
	return 1
}

// take records the upgrade's slot and reports whether it is a new one.
func (l *ledger) take(deploymentID string, pkg version.Package, state *packageState, to int) bool {
	s := slotOf(deploymentID, pkg, state.releases[to].Version)
	if l.taken[s] {
		return false
	}
	l.taken[s] = true
	if pkg.Ecosystem != version.Plain {
		if l.shared[pkg] == nil {
			l.shared[pkg] = newBitset(len(state.releases))
		}
		l.shared[pkg].add(to)
	}
	return true
}

// search looks for a set of upgrades of one deployment that rule 3 allows to be
// added together: depth-first over the shape's network, taking one release or
// ruling it out, and keeping only sets smaller than the best so far.
type search struct {
	net   *network
	free  []bitset // per variable, the releases whose slot is taken
	left  int      // new slots the set may take
	begun []int    // per variable, the release the plan moves it to, or -1

	best  int   // upgrades in the best set so far
	found state // the best set, nil before one is found
	least int   // no set holds fewer

	work  int  // releases looked at
	limit int  // the most to do
	exact bool // go far to show that no set is smaller
	spent bool // the allowance is gone
	until int  // the work to stop at
	cut   bool // stopped with choices untried

	wide     bool  // try first the releases that leave the others the most
	failures []int // per variable, how often it was left with nothing

	spare []state // one per depth
}

// smallestSet returns a set with the fewest upgrades that moves variable at to
// one of the releases roots accepts and fits the slots left, adding nothing to
// a; of equally small sets, the one it meets first, trying releases in order of
// preference. The set is nil if it found none, and complete reports that it
// stopped for want of nothing to try and not of work. An exact search goes far
// to show that no set is smaller; any other looks only a little further.
func smallestSet(a *assignment, l *ledger, at int, roots func(to int) bool, from *allowance, exact bool) (set []step, complete bool) {
	if a.shape.vars[at].state == nil {
		return nil, true
	}
	if l.left() == 0 && l.shared[a.shape.vars[at].pkg] == nil {
		return nil, true // no slot is left, and none to join
	}
	free := make([]bitset, len(a.shape.vars))
	for i := range a.shape.vars {
		free[i] = l.shared[a.shape.vars[i].pkg]
	}
	net := a.shape.network()
	wanted := newBitset(a.shape.releaseCount(at))
	for to := range net.releases(net.all, at).all() {
		if (l.left() > 0 || has(free[at], to)) && roots(to) {
			wanted.add(to)
		}
	}
	if wanted.empty() {
		return nil, true
	}
	start := slices.Clone(net.all)
	copy(net.releases(start, at), wanted)
	net.staying(start).remove(at)
	changed := []int{at}
	if l.left() == 0 {
		// Only moves whose slot is taken can still be made.
		for i := range a.shape.vars {
			if releases := net.releases(start, i); i != at && releases.keep(free[i]) {
				changed = append(changed, i)
			}
		}
	}
	for _, i := range a.moved {
		net.pinned(start, i, a.to[i])
		changed = append(changed, i)
	}
	s := &search{net: net, free: free, left: l.left(), begun: a.to, best: len(a.shape.vars) + 1,
		failures: make([]int, len(a.shape.vars)), limit: max(from.left, leastWork), exact: exact, spent: from.left == 0}
	defer func() { from.left = max(0, from.left-s.work) }()
	if net.propagate(start, changed, &s.work) >= 0 {
		return nil, true
	}
	s.least = s.upgrades(start)
	s.run(start)
	if s.found == nil {
		return nil, !s.cut
	}
	for i := range a.shape.vars {
		if a.to[i] < 0 && !net.staying(s.found).has(i) {
			for to := range net.releases(s.found, i).all() {
				set = append(set, step{i, to})
			}
		}
	}
	return set, !s.cut
}

// run searches in the order of preference, which finds small sets early. Where
// that order gets nowhere it starts afresh, trying first the releases that leave
// the others the most.
func (s *search) run(start state) {
	at := slices.Clone(start)
	s.until = min(s.limit, s.work+firstWork)
	s.solve(at, 0)
	if s.found == nil && s.cut && s.work < s.limit {
		s.wide, s.cut, s.until = true, false, s.limit
		copy(at, start)
		s.solve(at, 0)
	}
}

// improveUntil is how far a search goes on once it has a set, to find a smaller
// one: far if it is exact; otherwise a quarter as much again as the set took to find,
// within bounds, and not at all once the allowance is spent.
func (s *search) improveUntil() int {
	switch {
	case s.exact:
		return min(s.limit, s.work+exactWork)
	case s.spent:
		return s.work
	}
	return min(s.limit, s.work+min(max(s.work/4, leastImproveWork), improveWork))
}

// upgrades counts the variables that must move and do not already.
func (s *search) upgrades(at state) int {
	n := 0
	staying := s.net.staying(at)
	for i := range s.begun {
		if s.begun[i] < 0 && !staying.has(i) {
			n++
		}
	}
	return n
}

// solve chooses releases for the variables that must move until each has one.
// Those that need not move then stay. It narrows at as it rules releases out.
func (s *search) solve(at state, depth int) {
	for {
		upgrades, slots, pick := s.choose(at)
		if upgrades >= s.best || slots > s.left {
			return
		}
		if pick < 0 {
			if s.found == nil {
				s.until = s.improveUntil()
			}
			s.best, s.found = upgrades, slices.Clone(at)
			return
		}
		if s.work >= s.until {
			s.cut = true
			return
		}
		to := s.value(at, pick)
		if depth == len(s.spare) {
			s.spare = append(s.spare, make(state, len(at)))
		}
		next := s.spare[depth]
		copy(next, at)
		s.net.pinned(next, pick, to)
		if empty := s.net.propagate(next, []int{pick}, &s.work); empty >= 0 {
			s.failures[empty]++
		} else {
			s.solve(next, depth+1)
		}
		if s.cut || s.best <= s.least {
			return
		}
		// No release that requirements cannot tell from this one does better.
		releases, kinds := s.net.releases(at, pick), s.net.shape.vars[pick].state.kinds
		ruled := kinds[to]
		for other := range releases.all() {
			if kinds[other] == ruled {
				releases.remove(other)
			}
		}
		if releases.empty() && !s.net.staying(at).has(pick) {
			return
		}
		if empty := s.net.propagate(at, []int{pick}, &s.work); empty >= 0 {
			s.failures[empty]++
			return
		}
	}
}

// choose returns how many upgrades and new slots every set from at takes at
// least, and the variable to settle next, or -1 when each that must move has one
// release left: the one with the fewest releases for what it and those beside it
// have failed.
func (s *search) choose(at state) (upgrades, slots, pick int) {
	pick = -1
	choices, failures := 0, 0
	staying := s.net.staying(at)
	for i := range s.begun {
		if s.begun[i] >= 0 || staying.has(i) {
			continue
		}
		upgrades++
		releases := s.net.releases(at, i)
		if !releases.meets(s.free[i]) {
			slots++
		}
		n := releases.count()
		if n == 1 {
			continue
		}
		// Each neighbour still open counts once, and more for what has failed.
		failed := 1
		for k := range s.net.arcs[i] {
			if on := s.net.arcs[i][k].on; s.net.releases(at, on).count() > 1 {
				failed += 1 + s.failures[on] + s.failures[i]
			}
		}
		if pick < 0 || n*failures < choices*failed {
			pick, choices, failures = i, n, failed
		}
	}
	s.work += 4 * len(s.begun)
	return upgrades, slots, pick
}

// value returns the release of variable i to try next: one whose slot is taken
// before one that needs a new slot, then one that forces fewer others to move,
// then the least exposed, then the newest. A wide search prefers, after the
// slot, the release that leaves the others the most.
func (s *search) value(at state, i int) int {
	v := &s.net.shape.vars[i]
	staying := s.net.staying(at)
	best, bestPaid, bestScore, bestRisk := -1, 0, 0, math.Inf(1)
	for to := range s.net.releases(at, i).all() {
		paid := 1
		if has(s.free[i], to) {
			paid = 0
		}
		score := 0
		for k := range s.net.arcs[i] {
			a := &s.net.arcs[i][k]
			switch {
			case s.wide:
				if a.with != nil {
					score -= a.with[to].common(s.net.releases(at, a.on))
				}
			case staying.has(a.on) && !a.keeps.has(to):
				score++
			}
		}
		s.work += len(s.net.arcs[i]) / 4
		risk := v.state.risk[to]
		if best < 0 || paid < bestPaid || paid == bestPaid && (score < bestScore || score == bestScore && risk <= bestRisk) {
			best, bestPaid, bestScore, bestRisk = to, paid, score, risk
		}
	}
	return best
}
