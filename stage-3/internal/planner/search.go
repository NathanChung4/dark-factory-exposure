package planner

import (
	"cmp"
	"slices"

	"exposure/internal/version"
)

// The bounds of one search, in choices tried, so that a plan's time does not
// depend on how tangled the requirements are. Propagation settles what is forced,
// so a chain costs one step a package at most. A search that reaches searchSteps
// with nothing found gives up, and one that has found a set looks improveSteps
// further for a smaller one. Reaching either takes many packages that require
// each other within narrow ranges, with many releases that differ in what they
// accept and require.
const (
	searchSteps  = 1000
	improveSteps = 100
)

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
// added together: branch and bound over the shape's network.
type search struct {
	net   *network
	free  []bitset // per variable, the releases whose slot is taken
	left  int      // new slots the set may take
	begun []int    // per variable, the release the plan moves it to, or -1

	best  int   // upgrades in the best set so far
	found state // the best set, nil before one is found
	least int   // no set holds fewer
	steps int
	until int // the step to give up at

	spare []state // one per depth
}

// smallestSet returns a set with the fewest upgrades that moves variable at to
// one of the releases roots accepts and fits the slots left, adding nothing to
// a. Of equally small sets it returns the first in order of preference.
func smallestSet(a *assignment, l *ledger, at int, roots func(to int) bool) ([]step, bool) {
	if a.shape.vars[at].state == nil {
		return nil, false
	}
	if l.left() == 0 && l.shared[a.shape.vars[at].pkg] == nil {
		return nil, false // no slot is left, and none to join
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
		return nil, false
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
	if !net.propagate(start, changed) {
		return nil, false
	}
	s := &search{net: net, free: free, left: l.left(), begun: a.to, best: len(a.shape.vars) + 1, until: searchSteps}
	s.least = s.upgrades(start)
	s.solve(start, 0)
	if s.found == nil {
		return nil, false
	}
	var set []step
	for i := range a.shape.vars {
		if a.to[i] < 0 && !net.staying(s.found).has(i) {
			for to := range net.releases(s.found, i).all() {
				set = append(set, step{i, to})
			}
		}
	}
	return set, true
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
// Those that need not move then stay.
func (s *search) solve(at state, depth int) {
	s.steps++
	upgrades, slots, pick, choices := 0, 0, -1, 0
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
		if n := releases.count(); n > 1 && (pick < 0 || n < choices) {
			pick, choices = i, n
		}
	}
	if upgrades >= s.best || slots > s.left {
		return
	}
	if pick < 0 {
		s.best, s.found = upgrades, slices.Clone(at)
		s.until = min(s.until, s.steps+improveSteps)
		return
	}
	if depth == len(s.spare) {
		s.spare = append(s.spare, make(state, len(at)))
	}
	for _, to := range s.options(at, pick) {
		if s.steps >= s.until || s.best <= s.least {
			return
		}
		next := s.spare[depth]
		copy(next, at)
		s.net.pinned(next, pick, to)
		if s.net.propagate(next, []int{pick}) {
			s.solve(next, depth+1)
		}
	}
}

// options lists the releases variable i may move to, one of each kind that
// requirements can tell apart: one whose slot is taken if there is one, then the
// least exposed, then the newest. Those with a taken slot are tried first, then
// those that force the fewest others to move.
func (s *search) options(at state, i int) []int {
	v := &s.net.shape.vars[i]
	paid := func(to int) int {
		if has(s.free[i], to) {
			return 0
		}
		return 1
	}
	prefer := func(a, b int) int {
		return cmp.Or(cmp.Compare(paid(a), paid(b)), cmp.Compare(v.state.risk[a], v.state.risk[b]), cmp.Compare(b, a))
	}
	best := map[kind]int{}
	for to := range s.net.releases(at, i).all() {
		if other, ok := best[v.state.kinds[to]]; !ok || prefer(to, other) < 0 {
			best[v.state.kinds[to]] = to
		}
	}
	staying := s.net.staying(at)
	forces := make(map[int]int, len(best))
	options := make([]int, 0, len(best))
	for _, to := range best {
		options = append(options, to)
		for _, a := range s.net.arcs[i] {
			if staying.has(a.on) && !a.keeps.has(to) {
				forces[to]++
			}
		}
	}
	slices.SortFunc(options, func(a, b int) int {
		return cmp.Or(cmp.Compare(paid(a), paid(b)), cmp.Compare(forces[a], forces[b]), prefer(a, b))
	})
	return options
}
