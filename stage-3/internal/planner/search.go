package planner

import (
	"cmp"
	"slices"
)

// searchSteps bounds one search, so that a plan's time does not depend on how
// tangled the requirements are. A search that runs out finds nothing. It takes
// many packages that require each other within narrow ranges, with many releases
// that differ in what they accept and require, to get there.
const searchSteps = 20000

// ledger is the slots a plan has taken.
type ledger struct {
	limit int64
	taken map[slot]bool
}

func newLedger(limit int64) *ledger {
	return &ledger{limit: max(0, limit), taken: map[slot]bool{}}
}

func (l *ledger) left() int { return int(l.limit) - len(l.taken) }

func (l *ledger) slot(deploymentID string, v *variable, to int) slot {
	return slotOf(deploymentID, v.pkg, v.state.releases[to].Version)
}

// cost is how many new slots the upgrade takes: none or one.
func (l *ledger) cost(deploymentID string, v *variable, to int) int {
	if l.taken[l.slot(deploymentID, v, to)] {
		return 0
	}
	return 1
}

// search looks for a set of upgrades of one deployment that rule 3 allows to be
// added together. It is exact: a requirement left unmet is mended by moving the
// required package into its range or the requiring package to another release,
// and a set that closes anything holds one of those.
type search struct {
	a            *assignment
	deploymentID string
	ledger       *ledger

	left  int  // new slots the set may still take
	room  int  // upgrades the set may still hold
	cut   bool // room ended a branch
	steps int
}

// smallestSet returns a set with the fewest upgrades that moves variable at to
// one of the releases roots accepts and fits the slots left, adding nothing to
// a. Of equally small sets it returns the first in order of preference.
func smallestSet(a *assignment, deploymentID string, l *ledger, at int, roots func(to int) bool) ([]step, bool) {
	s := &search{a: a, deploymentID: deploymentID, ledger: l}
	options := s.options(at, roots)
	if len(options) == 0 {
		return nil, false
	}
	base := len(a.moved)
	for size := 1; size <= len(a.shape.vars)-base; size++ {
		s.cut = false
		for _, to := range options {
			cost := l.cost(deploymentID, &a.shape.vars[at], to)
			if cost > l.left() {
				continue
			}
			s.left, s.room = l.left()-cost, size-1
			a.set(at, to)
			if s.solve() {
				var set []step
				for _, i := range a.moved[base:] {
					set = append(set, step{i, a.to[i]})
				}
				for len(a.moved) > base {
					a.undo()
				}
				return set, true
			}
			a.undo()
		}
		if !s.cut || s.steps > searchSteps {
			break
		}
	}
	return nil, false
}

// solve adds upgrades until every requirement is met.
func (s *search) solve() bool {
	if s.steps++; s.steps > searchSteps {
		return false
	}
	var worst []step
	found, disjoint, seen := false, 0, map[int]bool{}
	s.a.flaws(func(f flaw) bool {
		mends := s.mends(f)
		if !found || len(mends) < len(worst) {
			worst, found = mends, true
		}
		// Flaws that share no variable to move need an upgrade each.
		if !slices.ContainsFunc(mends, func(m step) bool { return seen[m.at] }) {
			disjoint++
			for _, m := range mends {
				seen[m.at] = true
			}
		}
		return len(worst) > 0
	})
	switch {
	case !found:
		return true
	case len(worst) == 0:
		return false
	case disjoint > s.room:
		s.cut = true
		return false
	}
	for _, m := range worst {
		cost := s.ledger.cost(s.deploymentID, &s.a.shape.vars[m.at], m.to)
		if cost > s.left {
			continue
		}
		s.a.set(m.at, m.to)
		s.left, s.room = s.left-cost, s.room-1
		if s.solve() {
			return true
		}
		s.a.undo()
		s.left, s.room = s.left+cost, s.room+1
	}
	return false
}

// mends lists the single upgrades that could remove a flaw.
func (s *search) mends(f flaw) []step {
	var mends []step
	if f.required >= 0 && s.a.to[f.required] < 0 {
		for _, to := range s.options(f.required, func(to int) bool { return f.need.lo <= to && to < f.need.hi }) {
			mends = append(mends, step{f.required, to})
		}
	}
	if s.a.to[f.holder] < 0 {
		for _, to := range s.options(f.holder, nil) {
			mends = append(mends, step{f.holder, to})
		}
	}
	return mends
}

// options lists the releases variable at may move to, one of each kind that
// requirements can tell apart: one whose slot is taken if there is one, then the
// least exposed, then the newest. They come in that order of preference.
func (s *search) options(at int, accept func(to int) bool) []int {
	v := &s.a.shape.vars[at]
	if v.state == nil {
		return nil
	}
	free := func(to int) int { return s.ledger.cost(s.deploymentID, v, to) }
	prefer := func(a, b int) int {
		return cmp.Or(cmp.Compare(free(a), free(b)), cmp.Compare(v.state.risk[a], v.state.risk[b]), cmp.Compare(b, a))
	}
	best := map[kind]int{}
	for to := v.move.next; to < len(v.state.releases); to++ {
		if v.state.releases[to].Yanked || (accept != nil && !accept(to)) {
			continue
		}
		if other, ok := best[v.state.kinds[to]]; !ok || prefer(to, other) < 0 {
			best[v.state.kinds[to]] = to
		}
	}
	options := make([]int, 0, len(best))
	for _, to := range best {
		options = append(options, to)
	}
	slices.SortFunc(options, prefer)
	return options
}
