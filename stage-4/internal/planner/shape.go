package planner

import (
	"encoding/binary"
	"math"
	"slices"
	"strings"

	"exposure/internal/version"
)

// A shape is what one list of running packages looks like to a plan.
// Deployments that run the same list share it.
type shape struct {
	vars  []variable // by package
	local map[version.Package]int
	among []int32 // per required package, one more than its variable, or 0
	moves []int32 // per package with releases, one more than its variable, or 0
	still []int   // no moves, built on demand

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
	id      int      // the package's number among those required, -1 for none
	move    *move    // nil with state
	owed    bitset   // the advisories of those the running version is in that rule 4 counts
	needs   []need   // of the release it runs
	users   []user   // what the releases the others run ask of it
	alone   bitset   // releases it may move to with no other moving, built on demand
	single  int      // the release to prefer when it moves alone, -1 for none, unset before asked
	sets    [][]step // those that do what moving alone does not, as searched for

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
	catalog  map[version.Package]*packageState
	required map[version.Package]int
	byList   map[string]*shape
	links    map[packages][]bitset
	kept     map[staying]bitset
}

func newShapes(catalog map[version.Package]*packageState, required map[version.Package]int) *shapes {
	return &shapes{catalog: catalog, required: required, byList: map[string]*shape{}, links: map[packages][]bitset{}, kept: map[staying]bitset{}}
}

// of returns the shape of a deployment that runs these packages. waived names,
// by package, the advisories rule 4 does not count for it.
func (s *shapes) of(running map[version.Package]version.Version, waived map[version.Package][]string) *shape {
	names := sortedPackages(running)
	var list strings.Builder
	for _, pkg := range names {
		for _, part := range []string{string(pkg.Ecosystem), pkg.Name, running[pkg].Key()} {
			list.WriteString(part)
			list.WriteByte(0)
		}
		for _, id := range slices.Sorted(slices.Values(waived[pkg])) {
			list.WriteString(id)
			list.WriteByte(1)
		}
	}
	if found, ok := s.byList[list.String()]; ok {
		return found
	}
	made := &shape{vars: make([]variable, len(names)), local: make(map[version.Package]int, len(names)), builder: s,
		among: make([]int32, len(s.required)), moves: make([]int32, len(s.catalog))}
	for i, pkg := range names {
		v := variable{pkg: pkg, state: s.catalog[pkg], running: running[pkg], at: -1, single: unset, id: -1}
		if id, named := s.required[pkg]; named {
			v.id, made.among[id] = id, int32(i+1)
		}
		if v.state != nil {
			made.moves[v.state.num] = int32(i + 1)
			v.move = v.state.from(v.running)
			v.owed = v.state.without(v.move.held, waived[pkg])
			if at := v.move.next - 1; at >= 0 && v.state.releases[at].Version.Compare(v.running) == 0 {
				v.at, v.needs = at, v.state.needs[at]
			}
		}
		made.vars[i] = v
		made.local[pkg] = i
	}
	for i, v := range made.vars {
		for _, n := range v.needs {
			if on := made.on(&n); on >= 0 {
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

// on returns the variable a requirement is on, or -1 when the deployment does not
// run the required package.
func (s *shape) on(n *need) int { return int(s.among[n.id]) - 1 }

// of returns the variable that the pick would move, and false when the
// deployment does not run its package.
func (s *shape) of(p pick) (int, bool) {
	at := int(s.moves[p.num]) - 1
	return at, at >= 0
}

// step is one upgrade of a set: a variable and the release it moves to.
type step struct{ at, to int }

// assignment is the upgrades chosen so far for one deployment of a shape.
type assignment struct {
	shape *shape
	to    []int    // per variable, the release it moves to, or -1
	moved []int    // the variables that move, in the order chosen
	asked []window // per variable, what the moves ask of it, worked out on demand
	fresh bitset   // the variables whose window still holds
	// checks counts what allows, flaws and the window have looked at, for the
	// planner to limit the time it spends on them.
	checks int
}

// window is the releases of a variable that the moves made accept: those from
// lo up to hi.
type window struct {
	lo, hi int
	near   bool // some package that bears on this one moves
}

func newAssignment(s *shape) assignment {
	to := make([]int, len(s.vars))
	for i := range to {
		to[i] = -1
	}
	return assignment{shape: s, to: to, asked: make([]window, len(s.vars)), fresh: newBitset(len(s.vars))}
}

func (a *assignment) set(at, to int) {
	a.to[at] = to
	a.moved = append(a.moved, at)
	a.forget(at)
}

// undo takes back the latest choice.
func (a *assignment) undo() {
	last := a.moved[len(a.moved)-1]
	a.moved = a.moved[:len(a.moved)-1]
	a.to[last] = -1
	a.forget(last)
}

// drop takes back the choice for one variable.
func (a *assignment) drop(at int) {
	a.to[at] = -1
	i := slices.Index(a.moved, at)
	a.moved = slices.Delete(a.moved, i, i+1)
	a.forget(at)
}

// forget drops what was worked out about the variables a move of this one bears on.
func (a *assignment) forget(at int) {
	for i, word := range a.shape.near[at] {
		a.fresh[i] &^= word
	}
}

// askedOf returns what the moves made ask of the variable.
func (a *assignment) askedOf(at int) *window {
	w := &a.asked[at]
	if a.fresh.has(at) {
		return w
	}
	a.fresh.add(at)
	id := a.shape.vars[at].id
	*w = window{hi: math.MaxInt}
	for i := range a.shape.near[at].all() {
		a.checks++
		if a.to[i] < 0 {
			continue
		}
		w.near = true
		needs := a.shape.vars[i].state.needs[a.to[i]]
		a.checks += len(needs)
		for k := range needs {
			if needs[k].id == id {
				w.lo, w.hi = max(w.lo, needs[k].lo), min(w.hi, needs[k].hi)
			}
		}
	}
	return w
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
		a.checks += len(needs) + len(v.users)
		for k := range needs {
			if on := a.shape.on(&needs[k]); (on < 0 || !a.holds(&needs[k], on)) && !yield(flaw{i, on, needs[k]}) {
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
		a.checks += len(needs)
		for k := range needs {
			if on := a.shape.on(&needs[k]); on >= 0 && slices.Contains(a.moved[since:], on) && !a.holds(&needs[k], on) && !yield(flaw{i, on, needs[k]}) {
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

// allows reports whether rule 3 allows one more upgrade, of a package that does
// not move yet.
func (a *assignment) allows(at, to int) bool {
	a.checks++
	w := a.askedOf(at)
	if !w.near {
		// Moves elsewhere have no say.
		return a.shape.alone(at).has(to)
	}
	return w.lo <= to && to < w.hi && a.accepts(at, to)
}

// accepts reports whether the release has what it requires, and whether those
// that stay accept it: what flaws would find for the one move, looked up
// directly.
func (a *assignment) accepts(at, to int) bool {
	v := &a.shape.vars[at]
	needs := v.state.needs[to]
	a.checks += len(needs) + len(v.users)
	for k := range needs {
		if on := a.shape.on(&needs[k]); on < 0 || !a.holds(&needs[k], on) {
			return false
		}
	}
	for k := range v.users {
		if u := &v.users[k]; a.to[u.holder] < 0 && (to < u.need.lo || to >= u.need.hi) {
			return false
		}
	}
	return true
}

// takes reports whether rule 3 allows the set to be added to the moves made.
func (a *assignment) takes(set []step) bool {
	base := len(a.moved)
	ok := true
	for _, s := range set {
		if a.to[s.at] >= 0 {
			ok = false
			break
		}
		a.set(s.at, s.to)
	}
	ok = ok && a.valid(base)
	for len(a.moved) > base {
		a.undo()
	}
	return ok
}

// exposed reports whether an advisory that rule 4 counts contains the running
// version.
func (v *variable) exposed() bool {
	return v.state != nil && !v.owed.empty()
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
// closes reports whether the release is outside an advisory that rule 4 wants
// closed.
func (v *variable) closes(to int) bool { return v.owed.exceeds(v.state.cover[to]) }

// alone returns the releases rule 3 allows the variable to move to by itself.
func (s *shape) alone(at int) bitset {
	v := &s.vars[at]
	if v.alone == nil {
		v.alone = newBitset(s.releaseCount(at))
		if s.still == nil {
			s.still = newAssignment(s).to
		}
		none := assignment{shape: s, to: s.still}
		for to := v.move.next; to < s.releaseCount(at); to++ {
			if none.accepts(at, to) {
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
