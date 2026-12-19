package planner

import (
	"math/bits"

	"exposure/internal/version"
)

// A network is rule 3 over the packages of one shape, as a constraint problem:
// each package stays or moves to one of its newer releases, and each pair that
// requires anything of each other rules some combinations out. Its states are
// kept arc consistent, so that what one choice forces on others is known at
// once, however long the chain.
type network struct {
	shape   *shape
	offsets []int   // per variable, where its releases start in a state
	arcs    [][]arc // per variable
	all     state   // every move that some consistent choice could include
	cost    int     // the work of building it

	// What propagation works with.
	pending []int
	queued  bitset
	scratch bitset
}

// arc is what one variable's choice asks of another's.
type arc struct {
	on    int
	with  []bitset // per release of this package, those of the other it goes with
	back  []bitset // per release of the other, those of this one it goes with
	keeps bitset   // releases of this package that go with the other staying
	stays bitset   // releases of the other that go with this one staying
}

// state is what each variable may still do: the releases it may move to, one
// bit set per variable, and behind them the set of variables that may stay.
type state []uint64

func (n *network) releases(s state, i int) bitset {
	return bitset(s[n.offsets[i]:n.offsets[i+1]])
}

func (n *network) staying(s state) bitset {
	return bitset(s[n.offsets[len(n.offsets)-1]:])
}

// pinned narrows a variable to one release.
func (n *network) pinned(s state, i, to int) {
	only := n.releases(s, i)
	clear(only)
	only.add(to)
	n.staying(s).remove(i)
}

// propagate removes what no longer has a partner, starting from the variables
// that changed. It returns the first variable left with nothing to do, or -1 if
// every one is left something, and counts in work the releases it looked at.
func (n *network) propagate(s state, changed []int, work *int) int {
	n.pending = append(n.pending[:0], changed...)
	clear(n.queued)
	for _, i := range changed {
		n.queued.add(i)
	}
	for len(n.pending) > 0 {
		j := n.pending[len(n.pending)-1]
		n.pending = n.pending[:len(n.pending)-1]
		n.queued.remove(j)
		for k := range n.arcs[j] {
			a := &n.arcs[j][k]
			i := a.on
			if !n.revise(s, a, j, work) {
				continue
			}
			if !n.staying(s).has(i) && n.releases(s, i).empty() {
				return i
			}
			if !n.queued.has(i) {
				n.queued.add(i)
				n.pending = append(n.pending, i)
			}
		}
	}
	return -1
}

// revise drops the choices of the variable at the other end of j's arc a that go
// with no choice left to j. It goes over whichever of the two has fewer
// releases left.
func (n *network) revise(s state, a *arc, j int, work *int) bool {
	i := a.on
	mine, theirs := n.releases(s, i), n.releases(s, j)
	stays := n.staying(s).has(j)
	changed := false
	left, partners := mine.count(), theirs.count()
	if a.with != nil && partners < 4*left {
		// Gather what the other's releases go with, until that is all of these.
		supported := n.scratch[:len(mine)]
		clear(supported)
		if stays {
			copy(supported, a.stays)
		}
		seen := 0
	gather:
		for w, word := range theirs {
			for ; word != 0; word &= word - 1 {
				supported.join(a.with[w*64+bits.TrailingZeros64(word)])
				if seen++; seen%8 == 0 && !mine.exceeds(supported) {
					break gather
				}
			}
		}
		changed = mine.keep(supported)
		*work += seen + 1
	} else {
		// Look for a partner of each release.
		for w, word := range mine {
			kept := uint64(0)
			if stays {
				kept = word & a.stays[w]
			}
			if a.back != nil {
				for rest := word &^ kept; rest != 0; rest &= rest - 1 {
					if a.back[w*64+bits.TrailingZeros64(rest)].meets(theirs) {
						kept |= rest & -rest
					}
				}
			}
			if kept != word {
				mine[w], changed = kept, true
			}
		}
		*work += left + 1
	}
	if !stays && n.staying(s).has(i) && !a.keeps.meets(theirs) {
		n.staying(s).remove(i)
		changed = true
	}
	return changed
}

// network returns the shape's, built when first asked for.
func (s *shape) network() *network {
	if s.net != nil {
		return s.net
	}
	n := &network{shape: s, offsets: make([]int, len(s.vars)+1), arcs: make([][]arc, len(s.vars))}
	words := 0
	for i := range s.vars {
		n.offsets[i+1] = n.offsets[i] + len(newBitset(s.releaseCount(i)))
		words = max(words, n.offsets[i+1]-n.offsets[i])
	}
	n.scratch, n.queued = make(bitset, words), newBitset(len(s.vars))
	for i := range s.vars {
		n.arcs[i] = make([]arc, 0, s.near[i].count()-1)
	}
	for i := range s.vars {
		for j := range s.near[i].all() {
			if j > i {
				n.join(s.builder, i, j)
			}
		}
	}
	n.all = make(state, n.offsets[len(s.vars)]+len(newBitset(len(s.vars))))
	every := make([]int, len(s.vars))
	for i := range s.vars {
		every[i] = i
		n.staying(n.all).add(i)
		v := &s.vars[i]
		if v.state == nil {
			continue
		}
		for to := v.move.next; to < len(v.state.releases); to++ {
			if !v.state.releases[to].Yanked && s.runsAll(v.state.needs[to]) {
				n.releases(n.all, i).add(to)
			}
		}
	}
	n.propagate(n.all, every, &n.cost) // every variable may stay, so none is left nothing
	s.net = n
	return n
}

func (n *network) join(b *shapes, i, j int) {
	s := n.shape
	var with, back []bitset
	if p, q := s.vars[i].state, s.vars[j].state; p != nil && q != nil {
		with = b.goingWith(s.vars[i].pkg, s.vars[j].pkg)
		back = b.goingWith(s.vars[j].pkg, s.vars[i].pkg)
	}
	mine, theirs := b.keeping(s, i, j, back), b.keeping(s, j, i, with)
	n.cost += 2 * (s.releaseCount(i) + s.releaseCount(j)) // what joining them takes
	n.arcs[i] = append(n.arcs[i], arc{on: j, with: with, back: back, keeps: mine, stays: theirs})
	n.arcs[j] = append(n.arcs[j], arc{on: i, with: back, back: with, keeps: theirs, stays: mine})
}

func (s *shape) releaseCount(i int) int {
	if s.vars[i].state == nil {
		return 0
	}
	return len(s.vars[i].state.releases)
}

func (s *shape) runsAll(needs []need) bool {
	for _, n := range needs {
		if s.on(&n) < 0 {
			return false
		}
	}
	return true
}

// staying is what bitsets of releases that go with another staying depend on:
// the package, and the other's running version.
type staying struct {
	pkg   version.Package
	other *move
}

// keeping is keeps, worked out once for all shapes that ask the same. Where
// variable j runs a release, it is what goes with that release: rows[at].
func (b *shapes) keeping(s *shape, i, j int, rows []bitset) bitset {
	if at := s.vars[j].at; at >= 0 && rows != nil {
		return rows[at]
	}
	other := s.vars[j].move
	if other == nil {
		return s.keeps(i, j)
	}
	key := staying{s.vars[i].pkg, other}
	set, ok := b.kept[key]
	if !ok {
		set = s.keeps(i, j)
		b.kept[key] = set
	}
	return set
}

// keeps returns the releases of variable i that may be installed while variable
// j stays at what it runs.
func (s *shape) keeps(i, j int) bitset {
	v, other := &s.vars[i], &s.vars[j]
	set := newBitset(s.releaseCount(i))
	lo, hi := 0, s.releaseCount(i)
	for _, n := range other.needs {
		if n.pkg == v.pkg {
			lo, hi = n.lo, n.hi
		}
	}
	for to := lo; to < hi; to++ {
		met := true
		for _, n := range v.state.needs[to] {
			if n.pkg == other.pkg {
				met = n.rng.Contains(other.running)
			}
		}
		if met {
			set.add(to)
		}
	}
	return set
}

// required lists the packages some release of this one requires.
func (v *variable) required() []version.Package {
	if v.state == nil {
		return nil
	}
	return v.state.requires
}

type packages struct{ one, other version.Package }

// goingWith returns, for each release of one package, the releases of the other
// that may be installed beside it.
func (b *shapes) goingWith(one, other version.Package) []bitset {
	if rows, ok := b.links[packages{one, other}]; ok {
		return rows
	}
	p, q := b.catalog[one], b.catalog[other]
	accepts := make([]need, len(q.releases)) // what each of the other's asks of this one
	for j := range accepts {
		accepts[j].lo, accepts[j].hi = q.asks(j, one, len(p.releases))
	}
	stride := len(newBitset(len(q.releases)))
	words := make(bitset, stride*len(p.releases)) // the rows, side by side
	rows := make([]bitset, len(p.releases))
	for i := range rows {
		rows[i] = words[i*stride : (i+1)*stride : (i+1)*stride]
		lo, hi := p.asks(i, other, len(q.releases))
		for j := lo; j < hi; j++ {
			if accepts[j].lo <= i && i < accepts[j].hi {
				rows[i].add(j)
			}
		}
	}
	b.links[packages{one, other}] = rows
	return rows
}

// asks returns the run of the other package's releases that release i accepts:
// all count of them if it requires nothing of it.
func (p *packageState) asks(i int, of version.Package, count int) (lo, hi int) {
	for _, n := range p.needs[i] {
		if n.pkg == of {
			return n.lo, n.hi
		}
	}
	return 0, count
}
