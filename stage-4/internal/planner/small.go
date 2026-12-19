package planner

import "slices"

// Sets of up to four upgrades are found by trying them: a release that closes
// the exposure, a move to mend a requirement that it breaks, and so on for what
// that move breaks in turn. This misses none so small, which the general search
// can, so the finishing pass does it for every open exposure before it searches
// deeper.
const smallSet = 4

// smallWork is how many checks of rule 3 a plan may make in trying small sets.
// The share is its own, so that neither pricing nor the searches can use it up.
const smallWork = 25_000_000

// few returns a set of at most smallSet upgrades that moves variable at out of
// an exposure, that rule 3 allows to be added to the moves made and that the
// slots left fit, or nil: a set of one or two before any larger one.
func (b *board) few(u *unit, at int) []step {
	a := &u.a
	v := &a.shape.vars[at]
	base := len(a.moved)
	for _, size := range [...]int{2, smallSet} {
		for to := len(v.state.releases) - 1; to >= v.move.next && b.small.left > 0; to-- {
			if v.state.releases[to].Yanked || !v.closes(to) {
				continue
			}
			a.set(at, to)
			var set []step
			if b.mend(u, base, size-1) {
				for _, moved := range a.moved[base:] {
					set = append(set, step{moved, a.to[moved]})
				}
			}
			for len(a.moved) > base {
				a.undo()
			}
			if set != nil {
				return set
			}
		}
	}
	return nil
}

// mend adds at most more moves so that rule 3 allows those after the first base
// and the slots fit them, and reports whether it could. A broken requirement is
// mended only by moving the package on its other side, so each such package is
// moved in turn; more of them than there are moves left cannot be mended.
func (b *board) mend(u *unit, base, more int) bool {
	a := &u.a
	var others [smallSet]int
	count, broken, checks := 0, false, a.checks
	a.flaws(base, func(f flaw) bool {
		broken = true
		other := f.holder
		if a.to[other] >= 0 {
			other = f.required
		}
		if other < 0 || a.to[other] >= 0 || u.members[other] == nil {
			count = more + 1 // nothing can mend it
		} else if !slices.Contains(others[:min(count, more)], other) {
			if count < more {
				others[count] = other
			}
			count++
		}
		return count <= more
	})
	b.small.draw(a.checks - checks + 1)
	if !broken {
		return b.fitsMoves(u, base)
	}
	if count > more {
		return false
	}
	other := others[0]
	v := &a.shape.vars[other]
	// What the moves made ask of it rules out most releases.
	checks = a.checks
	asked := *a.askedOf(other)
	b.small.draw(a.checks - checks)
	for to := min(asked.hi, len(v.state.releases)) - 1; to >= max(asked.lo, v.move.next) && b.small.left > 0; to-- {
		if v.state.releases[to].Yanked {
			continue
		}
		a.set(other, to)
		if b.mend(u, base, more-1) {
			return true
		}
		a.undo()
	}
	return false
}

// fitsMoves reports whether the slots left allow the unit's moves after the
// first base.
func (b *board) fitsMoves(u *unit, base int) bool {
	cost := 0
	for _, at := range u.a.moved[base:] {
		v := &u.a.shape.vars[at]
		cost += b.ledger.cost(u.d.ID, v.pkg, v.state, u.a.to[at])
	}
	return cost <= b.ledger.left()
}
