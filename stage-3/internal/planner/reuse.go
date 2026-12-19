package planner

import (
	"slices"

	"exposure/internal/version"
)

// A set of many upgrades is costly to find, and one found for a deployment often
// serves others that run the same packages at other versions. The plan keeps the
// first few it finds and tries them before it searches. Smaller sets are found
// anew each time, as the smallest for their deployment.
const (
	largeSet  = 8
	largeSets = 8
)

// keep remembers the set for other deployments to use, if it is a large one.
func (b *board) keep(s *shape, set []step) {
	if len(set) >= largeSet && len(b.large) < largeSets {
		b.large = append(b.large, b.picks(s, set))
	}
}

// reuse returns what a kept set would add to the assignment, if with it variable
// at moves to a release roots accepts and rule 3 allows it, or nil. Of the set's
// upgrades it takes only those that the one to at cannot go without.
func (b *board) reuse(a *assignment, at int, roots func(to int) bool) []step {
	base := len(a.moved)
	v := &a.shape.vars[at]
	for _, picks := range b.large {
		// The set must move the package, to a release that will do.
		k, moves := slices.BinarySearchFunc(picks, v.pkg, func(p pick, pkg version.Package) int { return p.pkg.Compare(pkg) })
		if !moves || v.state == nil || picks[k].to < v.move.next || !roots(picks[k].to) {
			continue
		}
		for _, p := range picks {
			i, runs := a.shape.local[p.pkg]
			if runs && a.to[i] < 0 && a.shape.vars[i].state != nil && p.to >= a.shape.vars[i].move.next {
				a.set(i, p.to)
			}
		}
		var to []int // the whole set, if it serves here
		if a.to[at] >= 0 && slices.Index(a.moved, at) >= base && a.valid(base) {
			to = slices.Clone(a.to)
		}
		for len(a.moved) > base {
			a.undo()
		}
		if to != nil {
			return a.needed(at, to)
		}
	}
	return nil
}

// needed returns the upgrades among to that must go with the one of at, to being
// moves that rule 3 allows to be added together.
func (a *assignment) needed(at int, to []int) []step {
	base := len(a.moved)
	for missing := at; missing >= 0; {
		a.set(missing, to[missing])
		missing = -1
		a.flaws(base, func(f flaw) bool {
			missing = f.holder
			if a.to[missing] >= 0 {
				missing = f.required
			}
			return false
		})
	}
	var set []step
	for _, i := range a.moved[base:] {
		set = append(set, step{i, a.to[i]})
	}
	for len(a.moved) > base {
		a.undo()
	}
	return set
}
