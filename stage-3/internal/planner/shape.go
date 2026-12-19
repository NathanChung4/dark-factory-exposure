package planner

import (
	"slices"
	"strings"

	"exposure/internal/version"
)

// A shape is what one list of running packages looks like to a plan.
// Deployments that run the same list share it.
type shape struct {
	vars  []variable // by package
	local map[version.Package]int
}

// variable is one package of a shape, which a set of upgrades may move once.
type variable struct {
	pkg     version.Package
	state   *packageState // nil when the package has no release
	running version.Version
	move    *move    // nil with state
	needs   []need   // of the release it runs
	users   []user   // what the releases the others run ask of it
	single  int      // the release to prefer when it moves alone, -1 for none, unset before asked
	sets    [][]step // the smallest closing set, found on demand
}

type user struct {
	holder int
	need   need
}

const unset = -2

// shapes builds each distinct list of running packages once.
type shapes struct {
	catalog map[version.Package]*packageState
	byList  map[string]*shape
}

func newShapes(catalog map[version.Package]*packageState) *shapes {
	return &shapes{catalog: catalog, byList: map[string]*shape{}}
}

func (s *shapes) of(running map[version.Package]version.Version) *shape {
	packages := sortedPackages(running)
	var list strings.Builder
	for _, pkg := range packages {
		for _, part := range []string{string(pkg.Ecosystem), pkg.Name, running[pkg].Key()} {
			list.WriteString(part)
			list.WriteByte(0)
		}
	}
	if found, ok := s.byList[list.String()]; ok {
		return found
	}
	made := &shape{vars: make([]variable, len(packages)), local: make(map[version.Package]int, len(packages))}
	for i, pkg := range packages {
		v := variable{pkg: pkg, state: s.catalog[pkg], running: running[pkg], single: unset}
		if v.state != nil {
			v.move = v.state.from(v.running)
			if at := v.move.next - 1; at >= 0 && v.state.releases[at].Version.Compare(v.running) == 0 {
				v.needs = v.state.needs[at]
			}
		}
		made.vars[i] = v
		made.local[pkg] = i
	}
	for i, v := range made.vars {
		for _, n := range v.needs {
			if on, ok := made.local[n.pkg]; ok {
				made.vars[on].users = append(made.vars[on].users, user{i, n})
			}
		}
	}
	s.byList[list.String()] = made
	return made
}

// step is one upgrade of a set: a variable and the release it moves to.
type step struct{ at, to int }

// assignment is the upgrades chosen so far for one deployment of a shape.
type assignment struct {
	shape *shape
	to    []int // per variable, the release it moves to, or -1
	moved []int // the variables that move, in the order chosen
}

func newAssignment(s *shape) assignment {
	to := make([]int, len(s.vars))
	for i := range to {
		to[i] = -1
	}
	return assignment{shape: s, to: to}
}

func (a *assignment) set(at, to int) {
	a.to[at] = to
	a.moved = append(a.moved, at)
}

// undo takes back the latest choice.
func (a *assignment) undo() {
	last := a.moved[len(a.moved)-1]
	a.moved = a.moved[:len(a.moved)-1]
	a.to[last] = -1
}

// drop takes back the choice for one variable.
func (a *assignment) drop(at int) {
	a.to[at] = -1
	a.moved = slices.Delete(a.moved, slices.Index(a.moved, at), slices.Index(a.moved, at)+1)
}

// flaw is a requirement on or of a moved package that does not hold.
type flaw struct {
	holder   int
	required int // -1 when the deployment does not run the required package
	need     need
}

// holds reports whether the requirement on variable at is met.
func (a *assignment) holds(n need, at int) bool {
	if to := a.to[at]; to >= 0 {
		return n.lo <= to && to < n.hi
	}
	return n.rng.Contains(a.shape.vars[at].running)
}

// flaws calls yield for each requirement that rule 3 wants and the assignment
// does not meet, until yield returns false.
func (a *assignment) flaws(yield func(flaw) bool) {
	for _, i := range a.moved {
		v := &a.shape.vars[i]
		for _, n := range v.state.needs[a.to[i]] {
			on, run := a.shape.local[n.pkg]
			switch {
			case !run:
				if !yield(flaw{i, -1, n}) {
					return
				}
			case !a.holds(n, on):
				if !yield(flaw{i, on, n}) {
					return
				}
			}
		}
		for _, u := range v.users {
			// A holder that moves asks what its new release says, seen above.
			if a.to[u.holder] < 0 && !a.holds(u.need, i) && !yield(flaw{u.holder, i, u.need}) {
				return
			}
		}
	}
}

// valid reports whether rule 3 allows the upgrades to be made together.
func (a *assignment) valid() bool {
	valid := true
	a.flaws(func(flaw) bool {
		valid = false
		return false
	})
	return valid
}

// allows reports whether rule 3 allows one more upgrade.
func (a *assignment) allows(at, to int) bool {
	a.set(at, to)
	defer a.undo()
	return a.valid()
}

// exposed reports whether an advisory contains the running version.
func (v *variable) exposed() bool {
	if v.state == nil {
		return false
	}
	for range v.move.held.all() {
		return true
	}
	return false
}

// closes reports whether moving to the release gets out of an advisory.
func (v *variable) closes(to int) bool { return v.move.held.exceeds(v.state.cover[to]) }

// single is the release to prefer if the package moves alone: among those rule 3
// allows, one that closes an exposure before one that does not, then the least
// exposed, then the newest. It is -1 if none is worth taking.
func (s *shape) single(at int) int {
	v := &s.vars[at]
	if v.single != unset {
		return v.single
	}
	fresh := newAssignment(s)
	best, bestCloses := -1, false
	for to := v.move.next; to < len(v.state.releases); to++ {
		if v.state.releases[to].Yanked || !fresh.allows(at, to) {
			continue
		}
		closes := v.closes(to)
		if best < 0 || (closes && !bestCloses) || (closes == bestCloses && v.state.risk[to] <= v.state.risk[best]) {
			best, bestCloses = to, closes
		}
	}
	if best >= 0 && !bestCloses && v.state.risk[best] > v.move.risk {
		best = -1
	}
	v.single = best
	return best
}
