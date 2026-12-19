package planner

import (
	"encoding/binary"
	"slices"
	"strings"

	"exposure/internal/version"
)

// A shape is what one list of running packages looks like to a plan.
// Deployments that run the same list share it.
type shape struct {
	vars  []variable // by package
	local map[version.Package]int

	builder *shapes
	net     *network // built when a set is first searched for
	near    []bitset // per variable, itself and those that require it or it them
}

// variable is one package of a shape, which a set of upgrades may move once.
type variable struct {
	pkg     version.Package
	state   *packageState // nil when the package has no release
	running version.Version
	at      int      // the release it runs, -1 if it runs none of them
	targets [][]int  // per release, the variable each of its needs is on, or -1
	move    *move    // nil with state
	needs   []need   // of the release it runs
	users   []user   // what the releases the others run ask of it
	alone   bitset   // releases it may move to with no other moving, built on demand
	single  int      // the release to prefer when it moves alone, -1 for none, unset before asked
	sets    [][]step // those that do what moving alone does not, found on demand

	closing  []step // the set among them that closes an exposure
	hopeless bool   // none was found, and none is looked for again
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
	links   map[packages][]bitset
	kept    map[staying]bitset
}

func newShapes(catalog map[version.Package]*packageState) *shapes {
	return &shapes{catalog: catalog, byList: map[string]*shape{}, links: map[packages][]bitset{}, kept: map[staying]bitset{}}
}

func (s *shapes) of(running map[version.Package]version.Version) *shape {
	names := sortedPackages(running)
	var list strings.Builder
	for _, pkg := range names {
		for _, part := range []string{string(pkg.Ecosystem), pkg.Name, running[pkg].Key()} {
			list.WriteString(part)
			list.WriteByte(0)
		}
	}
	if found, ok := s.byList[list.String()]; ok {
		return found
	}
	made := &shape{vars: make([]variable, len(names)), local: make(map[version.Package]int, len(names)), builder: s}
	for i, pkg := range names {
		v := variable{pkg: pkg, state: s.catalog[pkg], running: running[pkg], at: -1, single: unset}
		if v.state != nil {
			v.move = v.state.from(v.running)
			if at := v.move.next - 1; at >= 0 && v.state.releases[at].Version.Compare(v.running) == 0 {
				v.at, v.needs = at, v.state.needs[at]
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
	made.join()
	s.byList[list.String()] = made
	return made
}

// join finds which variables can bear on each other.
func (s *shape) join() {
	s.near = make([]bitset, len(s.vars))
	for i := range s.near {
		s.near[i] = newBitset(len(s.vars))
		s.near[i].add(i)
	}
	for i := range s.vars {
		for _, pkg := range s.vars[i].required() {
			if j, run := s.local[pkg]; run {
				s.near[i].add(j)
				s.near[j].add(i)
			}
		}
	}
}

// targetsOf returns the variable each need of the release is on, or -1.
func (s *shape) targetsOf(i, release int) []int {
	v := &s.vars[i]
	if v.targets == nil {
		v.targets = make([][]int, len(v.state.releases))
	}
	needs := v.state.needs[release]
	if v.targets[release] == nil && len(needs) > 0 {
		targets := make([]int, len(needs))
		for k, n := range needs {
			if j, run := s.local[n.pkg]; run {
				targets[k] = j
			} else {
				targets[k] = -1
			}
		}
		v.targets[release] = targets
	}
	return v.targets[release]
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
func (a *assignment) holds(n *need, at int) bool {
	release := a.to[at]
	if release < 0 {
		v := &a.shape.vars[at]
		if release = v.at; release < 0 || v.state == nil {
			return n.rng.Contains(v.running)
		}
	}
	return n.lo <= release && release < n.hi
}

// describe tells assignments of a shape apart.
func (a *assignment) describe() string {
	var text []byte
	for at, to := range a.to {
		if to >= 0 {
			text = binary.AppendUvarint(binary.AppendUvarint(text, uint64(at)), uint64(to))
		}
	}
	return string(text)
}

// flaws calls yield for each requirement that rule 3 wants and the moves after
// the first since do not meet, until yield returns false. The moves before them
// must be allowed together.
func (a *assignment) flaws(since int, yield func(flaw) bool) {
	for _, i := range a.moved[since:] {
		v := &a.shape.vars[i]
		needs := v.state.needs[a.to[i]]
		for k, on := range a.shape.targetsOf(i, a.to[i]) {
			if (on < 0 || !a.holds(&needs[k], on)) && !yield(flaw{i, on, needs[k]}) {
				return
			}
		}
		for k := range v.users {
			// A holder that moves asks what its new release says, seen here
			// for the new moves and below for the earlier ones.
			u := &v.users[k]
			if a.to[u.holder] < 0 && !a.holds(&u.need, i) && !yield(flaw{u.holder, i, u.need}) {
				return
			}
		}
	}
	for _, i := range a.moved[:since] {
		needs := a.shape.vars[i].state.needs[a.to[i]]
		for k, on := range a.shape.targetsOf(i, a.to[i]) {
			if on >= 0 && slices.Contains(a.moved[since:], on) && !a.holds(&needs[k], on) && !yield(flaw{i, on, needs[k]}) {
				return
			}
		}
	}
}

// valid reports whether rule 3 allows the moves after the first since to be made
// with them.
func (a *assignment) valid(since int) bool {
	valid := true
	a.flaws(since, func(flaw) bool {
		valid = false
		return false
	})
	return valid
}

// allows reports whether rule 3 allows one more upgrade.
func (a *assignment) allows(at, to int) bool {
	near := a.shape.near[at]
	for _, moved := range a.moved {
		if near.has(moved) {
			return a.tried(at, to)
		}
	}
	// Moves elsewhere have no say.
	return a.shape.alone(at).has(to)
}

func (a *assignment) tried(at, to int) bool {
	a.set(at, to)
	defer a.undo()
	return a.valid(len(a.moved) - 1)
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

// newest returns the newest release the variable may move to, or -1.
func (v *variable) newest() int {
	if v.state != nil {
		for to := len(v.state.releases) - 1; to >= v.move.next; to-- {
			if !v.state.releases[to].Yanked {
				return to
			}
		}
	}
	return -1
}

// closes reports whether moving to the release gets out of an advisory.
func (v *variable) closes(to int) bool { return v.move.held.exceeds(v.state.cover[to]) }

// alone returns the releases rule 3 allows the variable to move to by itself.
func (s *shape) alone(at int) bitset {
	v := &s.vars[at]
	if v.alone == nil {
		v.alone = newBitset(s.releaseCount(at))
		fresh := newAssignment(s)
		for to := v.move.next; to < s.releaseCount(at); to++ {
			if fresh.tried(at, to) {
				v.alone.add(to)
			}
		}
	}
	return v.alone
}

// single is the release to prefer if the package moves alone: among those rule 3
// allows, one that closes an exposure before one that does not, then the least
// exposed, then the newest. It is -1 if none is worth taking.
func (s *shape) single(at int) int {
	v := &s.vars[at]
	if v.single != unset {
		return v.single
	}
	alone := s.alone(at)
	best, bestCloses := -1, false
	for to := v.move.next; to < len(v.state.releases); to++ {
		if v.state.releases[to].Yanked || !alone.has(to) {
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
