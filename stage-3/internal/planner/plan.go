package planner

import (
	"cmp"
	"container/heap"
	"math"
	"slices"
	"strconv"
	"strings"

	"exposure/internal/version"
)

// Plan fills the slots with what would lose the most by waiting. An upgrade is
// worth the weight it removes for as long as the deployment would otherwise wait
// for another chance. What is bought is an offer: one upgrade, or the upgrades
// that requirements tie together, for one deployment or, where slots are shared,
// for every deployment that can use them. Offers are taken in order of worth for
// each new slot. Then rule 4 is seen to.
func Plan(in Input) []Upgrade {
	b := newBoard(&in)
	for {
		b.fill()
		if !b.complete() {
			return b.upgrades()
		}
	}
}

// unit is one deployment that today's plan may upgrade.
type unit struct {
	d       *Deployment
	a       assignment
	members []*member // per variable; nil when nothing newer is released
	reach   []reach   // the offers that could move something here
	joined  int       // slots taken that it could join
}

type reach struct {
	o    *offer
	i    int    // the unit's place among the offer's units
	near bitset // the variables whose moves bear on what the offer gains here
	only int    // the variable of the offer's one pick, or -1 if it has several
}

// pick is a package and the release an offer moves it to.
type pick struct {
	pkg version.Package
	to  int
}

// offer is a set of upgrades that can be bought together.
type offer struct {
	picks []pick // by package
	units []*unit
	gains []float64 // per unit, what it would gain now

	value float64 // the sum of the gains
	cost  int     // slots it would newly take
	stale bool    // waiting to be totalled
	at    int     // place in the heap, -1 outside it
}

// negligible is what rounding can leave of an offer's value once every gain in
// it has gone.
const negligible = 1e-6

// board is the state of one plan being made.
type board struct {
	day         int64
	pendingDays int64
	catalog     map[version.Package]*packageState
	ledger      *ledger
	units       []*unit // by deployment
	offers      offerHeap
	known       map[string]bool   // offers made, by name
	proposed    []*offer          // those of propose, in order: map order is random
	byPick      map[pick][]*offer // shared offers, by what they buy
	running     map[version.Package][]*unit

	failed map[attempt]bool // sets searched for in vain

	closing, ahead allowance // the work left for the searches
	large          [][]pick  // sets of many upgrades found so far
}

// attempt is what a search for a closing set depends on.
type attempt struct {
	shape  *shape
	at     int
	moves  string
	joined int
}

func newBoard(in *Input) *board {
	catalog := newCatalog(in)
	b := &board{
		day:         in.Day,
		pendingDays: pendingDays(catalog),
		catalog:     catalog,
		ledger:      newLedger(in.Slots),
		known:       map[string]bool{},
		byPick:      map[pick][]*offer{},
		running:     map[version.Package][]*unit{},
		failed:      map[attempt]bool{},
		ahead:       allowance{aheadWork},
	}
	shapes := newShapes(catalog)
	b.seat(in, shapes)
	b.closing = closingAllowance(len(shapes.byList))
	b.propose()
	for _, o := range b.proposed {
		b.value(o)
	}
	heap.Init(&b.offers)
	return b
}

// seat lays out the deployments the plan may upgrade.
func (b *board) seat(in *Input, shapes *shapes) {
	fixBy := make(map[pair]map[string]int64, len(in.Exposures))
	for _, e := range in.Exposures {
		key := pair{e.DeploymentID, e.Package}
		if fixBy[key] == nil {
			fixBy[key] = map[string]int64{}
		}
		fixBy[key][e.AdvisoryID] = e.FixBy
	}
	deployments := make([]*Deployment, len(in.Deployments))
	for i := range in.Deployments {
		deployments[i] = &in.Deployments[i]
	}
	slices.SortFunc(deployments, func(a, b *Deployment) int { return cmp.Compare(a.ID, b.ID) })
	for _, d := range deployments {
		if !d.available(b.day) {
			continue
		}
		wait := float64(d.nextAvailable(b.day)-b.day) + queueDays
		s := shapes.of(d.Packages)
		u := &unit{d: d, a: newAssignment(s), members: make([]*member, len(s.vars))}
		for i, v := range s.vars {
			if v.state == nil || v.move.next == len(v.state.releases) {
				continue
			}
			u.members[i] = &member{d: d, state: v.state, move: v.move, fixBy: fixBy[pair{d.ID, v.pkg}], wait: wait}
			b.running[v.pkg] = append(b.running[v.pkg], u)
		}
		b.units = append(b.units, u)
	}
}

// sharedSets bounds the sets offered to every deployment. Each is priced on all
// that can use part of it, so their number is what a plan's time grows with.
// Beyond it a set is still found when the plan is completed.
const sharedSets = 50

// wanted is a set of several upgrades that some deployments can use.
type wanted struct {
	name   string
	picks  []pick
	u      *unit   // the first that wants it
	weight float64 // of the exposures to the packages it was found for
	units  int     // how often it was found
}

// propose makes the offers: for each package of each deployment the release to
// prefer if it can move alone, and the sets that take it where it cannot go so.
func (b *board) propose() {
	alone := newLedger(1 << 30) // nothing taken, room for any set
	var sets []*wanted
	named := map[string]*wanted{}
	for _, u := range b.units {
		for i, m := range u.members {
			if m == nil {
				continue
			}
			v := &u.a.shape.vars[i]
			single := u.a.shape.single(i)
			if single >= 0 {
				b.offer(u, []pick{{v.pkg, single}})
			}
			if v.sets == nil {
				b.setsFor(u.a.shape, i, single, alone)
			}
			for _, set := range v.sets {
				switch picks := b.picks(u.a.shape, set); {
				case len(picks) == 0:
				case len(picks) == 1 || picks[0].pkg.Ecosystem == version.Plain:
					b.offer(u, picks)
				default:
					name := offerName(u, picks)
					w := named[name]
					if w == nil {
						w = &wanted{name: name, picks: picks, u: u}
						named[name] = w
						sets = append(sets, w)
					}
					w.weight += m.weight()
					w.units++
				}
			}
		}
	}
	slices.SortFunc(sets, func(a, b *wanted) int {
		return cmp.Or(cmp.Compare(b.weight, a.weight), cmp.Compare(b.units, a.units), cmp.Compare(a.name, b.name))
	})
	for _, w := range sets[:min(len(sets), sharedSets)] {
		b.offer(w.u, w.picks)
	}
}

// setsFor finds the smallest sets that do for variable i what its single
// release does not: close an exposure, and reach the newest release, which is
// the one least likely to be in a later advisory.
func (b *board) setsFor(s *shape, i, single int, l *ledger) {
	v := &s.vars[i]
	v.sets = [][]step{}
	fresh := newAssignment(s)
	if v.exposed() && !(single >= 0 && v.closes(single)) {
		set := b.reuse(&fresh, i, v.closes)
		if set == nil {
			set, _ = smallestSet(&fresh, l, i, v.closes, &b.closing, false)
			b.keep(s, set)
		}
		if set != nil {
			v.sets = append(v.sets, set)
		}
		v.closing, v.hopeless = set, set == nil
	}
	if newest := v.newest(); newest >= 0 && newest != single {
		// Releases that requirements cannot tell from the newest are as good.
		asGood := func(to int) bool {
			return to == newest || v.state.kinds[to] == v.state.kinds[newest] && v.state.risk[to] <= v.state.risk[newest]
		}
		set := b.reuse(&fresh, i, asGood)
		// Going further ahead is only worth a search while there is work to spare.
		if set == nil && b.ahead.left > 0 {
			set, _ = smallestSet(&fresh, l, i, asGood, &b.ahead, false)
			b.keep(s, set)
		}
		if set != nil {
			v.sets = append(v.sets, set)
		}
	}
}

// picks names the upgrades of a set, by package.
func (b *board) picks(s *shape, set []step) []pick {
	picks := make([]pick, len(set))
	for i, st := range set {
		picks[i] = pick{s.vars[st.at].pkg, st.to}
	}
	slices.SortFunc(picks, func(a, b pick) int { return a.pkg.Compare(b.pkg) })
	return picks
}

// offer adds the offer of the picks, unless it is there. A plain upgrade takes a
// slot of its own, so a plain offer is for the one deployment; any other is for
// every deployment that runs one of its packages at an older release, and each
// of its picks is offered on its own too, to be ridden once its slot is taken.
func (b *board) offer(u *unit, picks []pick) {
	shared := picks[0].pkg.Ecosystem != version.Plain
	name := offerName(u, picks)
	if b.known[name] {
		return
	}
	o := &offer{picks: picks, at: -1}
	b.known[name] = true
	b.proposed = append(b.proposed, o)
	if !shared {
		b.reach(o, u)
		return
	}
	seen := map[*unit]bool{}
	for _, p := range picks {
		b.byPick[p] = append(b.byPick[p], o)
		for _, other := range b.running[p.pkg] {
			if at := other.a.shape.local[p.pkg]; !seen[other] && p.to >= other.members[at].move.next {
				seen[other] = true
				b.reach(o, other)
			}
		}
		if len(picks) > 1 {
			b.offer(u, []pick{p})
		}
	}
}

// offerName tells offers apart: a plain one is also its deployment's.
func offerName(u *unit, picks []pick) string {
	var name strings.Builder
	if picks[0].pkg.Ecosystem == version.Plain {
		name.WriteString(u.d.ID)
	}
	for _, p := range picks {
		for _, part := range []string{string(p.pkg.Ecosystem), p.pkg.Name, strconv.Itoa(p.to)} {
			name.WriteByte(0)
			name.WriteString(part)
		}
	}
	return name.String()
}

func (b *board) reach(o *offer, u *unit) {
	near := newBitset(len(u.a.shape.vars))
	for _, p := range o.picks {
		if at, runs := u.a.shape.local[p.pkg]; runs {
			for i, word := range u.a.shape.near[at] {
				near[i] |= word
			}
		}
	}
	only := -1
	if len(o.picks) == 1 {
		only = u.a.shape.local[o.picks[0].pkg] // every unit of such an offer runs it
	}
	u.reach = append(u.reach, reach{o, len(o.units), near, only})
	o.units = append(o.units, u)
}

// apply moves what the offer can move on the unit: as much of it as rule 3
// allows and as is worth making. It returns the gain; the moves it made are the
// ones after those the unit had.
func (b *board) apply(o *offer, u *unit) float64 {
	a := &u.a
	base := len(a.moved)
	for _, p := range o.picks {
		at, runs := a.shape.local[p.pkg]
		if runs && a.to[at] < 0 && u.members[at] != nil && p.to >= u.members[at].move.next {
			a.set(at, p.to)
		}
	}
	// Leave out what rule 3 would not allow with the rest.
	for len(a.moved) > base {
		remove := -1
		a.flaws(base, func(f flaw) bool {
			remove = f.holder
			if !slices.Contains(a.moved[base:], remove) {
				remove = f.required
			}
			return false
		})
		if remove < 0 {
			break
		}
		a.drop(remove)
	}
	// Leave out what only loses, where the rest stands without it.
	var sum float64
	for i := len(a.moved) - 1; i >= base; i-- {
		at, to := a.moved[i], a.to[a.moved[i]]
		gain := b.gain(u.members[at], to)
		if gain <= 0 && len(a.moved)-base > 1 {
			a.drop(at)
			if a.valid(base) {
				continue
			}
			a.set(at, to)
		}
		sum += gain
	}
	return sum
}

// gainOf is what the offer would gain on the unit now.
func (b *board) gainOf(o *offer, u *unit) float64 {
	base := len(u.a.moved)
	gain := b.apply(o, u)
	for len(u.a.moved) > base {
		u.a.undo()
	}
	return max(0, gain)
}

// regain is what the reached offer would gain on the unit now.
func (b *board) regain(r *reach, u *unit) float64 {
	if r.only < 0 {
		return b.gainOf(r.o, u)
	}
	return b.gainAlone(u, r.only, r.o.picks[0].to)
}

// gainAlone is what one upgrade gains: its worth wherever rule 3 allows it.
func (b *board) gainAlone(u *unit, at, to int) float64 {
	m := u.members[at]
	if u.a.to[at] >= 0 || m == nil || to < m.move.next || !u.a.allows(at, to) {
		return 0
	}
	return b.gain(m, to)
}

// value works the offer out afresh and puts it where it belongs in the heap.
func (b *board) value(o *offer) {
	o.gains = make([]float64, len(o.units))
	for i, u := range o.units {
		if len(o.picks) == 1 {
			o.gains[i] = b.gainAlone(u, u.a.shape.local[o.picks[0].pkg], o.picks[0].to)
		} else {
			o.gains[i] = b.gainOf(o, u)
		}
	}
	o.value = 0
	for _, gain := range o.gains {
		o.value += gain
	}
	b.place(o)
}

// place works out the offer's cost and puts it where it belongs in the heap.
func (b *board) place(o *offer) {
	o.cost = 0
	for _, p := range o.picks {
		// The unit need not run the package: an offer of several picks
		// reaches units that can use only some of them.
		o.cost += b.ledger.cost(o.units[0].d.ID, p.pkg, b.catalog[p.pkg], p.to)
	}
	switch {
	case o.at >= 0:
		heap.Fix(&b.offers, o.at)
	case o.value > 0:
		heap.Push(&b.offers, o)
	}
}

// fill takes offers, best first, while any can be had. One that costs more than
// is left comes back if a slot it needs is taken for another.
func (b *board) fill() {
	for b.offers.Len() > 0 {
		o := heap.Pop(&b.offers).(*offer)
		if o.value <= 0 || o.cost > b.ledger.left() {
			continue
		}
		var changed []*unit
		var from []int
		for i, u := range o.units {
			if o.gains[i] > 0 {
				base := len(u.a.moved)
				b.apply(o, u)
				if len(u.a.moved) > base {
					changed = append(changed, u)
					from = append(from, base)
				}
			}
		}
		b.settle(changed, from)
	}
}

// settle records the slots the units' new moves take and revalues the offers
// that those moves or slots change. New moves are those after the first from
// of each unit's.
func (b *board) settle(changed []*unit, from []int) {
	var taken []pick
	for i, u := range changed {
		for _, at := range u.a.moved[from[i]:] {
			p := pick{u.a.shape.vars[at].pkg, u.a.to[at]}
			if b.ledger.take(u.d.ID, p.pkg, b.catalog[p.pkg], p.to) {
				if p.pkg.Ecosystem != version.Plain {
					taken = append(taken, p)
					for _, other := range b.running[p.pkg] {
						other.joined++
					}
					b.offer(u, []pick{p}) // for others to ride
				}
			}
		}
	}
	// Each offer is totalled once, however many of its units changed.
	var stale []*offer
	mark := func(o *offer) {
		if !o.stale {
			o.stale = true
			stale = append(stale, o)
		}
	}
	for i, u := range changed {
		moved := newBitset(len(u.a.shape.vars))
		for _, at := range u.a.moved[from[i]:] {
			moved.add(at)
		}
		for _, r := range u.reach {
			if r.i < len(r.o.gains) && r.near.meets(moved) {
				if gain := b.regain(&r, u); gain != r.o.gains[r.i] {
					r.o.value += gain - r.o.gains[r.i]
					r.o.gains[r.i] = gain
					if math.Abs(r.o.value) < negligible {
						r.o.value = 0
					}
					mark(r.o)
				}
			}
		}
	}
	for _, p := range taken {
		for _, o := range b.byPick[p] {
			mark(o)
		}
	}
	for _, o := range stale {
		o.stale = false
		if o.gains == nil {
			b.value(o)
		} else {
			b.place(o)
		}
	}
}

// close returns a set that closes the exposure of variable at within the slots
// left, or nil. A set that propose looked for in vain is not looked for again,
// since moves already made only narrow the choice.
func (b *board) close(u *unit, at int) []step {
	v := &u.a.shape.vars[at]
	if set := b.reuse(&u.a, at, v.closes); b.fits(u, set) {
		return set
	}
	if v.hopeless {
		return nil
	}
	set, complete := smallestSet(&u.a, b.ledger, at, v.closes, &b.closing, false)
	if set == nil && !complete && len(u.a.moved) == 0 && b.fits(u, v.closing) {
		return v.closing // found when there was more work to spend
	}
	return set
}

// fits reports whether the slots left allow the set.
func (b *board) fits(u *unit, set []step) bool {
	cost := 0
	for _, s := range set {
		v := &u.a.shape.vars[s.at]
		cost += b.ledger.cost(u.d.ID, v.pkg, v.state, s.to)
	}
	return set != nil && cost <= b.ledger.left()
}

// complete sees to rule 4: while some set of upgrades of one deployment that the
// slots left allow would close an exposure, make it, the weightiest exposure
// first. It reports whether it made any.
func (b *board) complete() bool {
	type want struct {
		u      *unit
		at     int
		weight float64
	}
	var wants []want
	for _, u := range b.units {
		for at, m := range u.members {
			if m == nil || !u.a.shape.vars[at].exposed() || u.a.to[at] >= 0 {
				continue
			}
			wants = append(wants, want{u, at, m.weight()})
		}
	}
	slices.SortStableFunc(wants, func(a, b want) int { return cmp.Compare(b.weight, a.weight) })

	made := false
	for _, w := range wants {
		u := w.u
		if u.a.to[w.at] >= 0 {
			continue
		}
		// What a search finds depends on the deployment only through the
		// moves it has and the slots it could join.
		key := attempt{u.a.shape, w.at, u.a.describe(), b.ledger.bearing(u.joined, len(u.a.to))}
		if b.failed[key] {
			continue
		}
		set := b.close(u, w.at)
		if set == nil {
			b.failed[key] = true
			continue
		}
		base := len(u.a.moved)
		for _, s := range set {
			u.a.set(s.at, s.to)
		}
		b.settle([]*unit{u}, []int{base})
		made = true
	}
	return made
}

func (b *board) upgrades() []Upgrade {
	upgrades := []Upgrade{}
	for _, u := range b.units {
		for at, to := range u.a.to {
			if to >= 0 {
				v := &u.a.shape.vars[at]
				upgrades = append(upgrades, Upgrade{u.d.ID, v.pkg, v.state.releases[to].Version})
			}
		}
	}
	return upgrades
}

func sortedPackages(packages map[version.Package]version.Version) []version.Package {
	list := make([]version.Package, 0, len(packages))
	for pkg := range packages {
		list = append(list, pkg)
	}
	slices.SortFunc(list, version.Package.Compare)
	return list
}

// offerHeap keeps on top the offer worth most for each slot it takes, those that
// take none first; ties go by what is bought and for whom, so that the plan is
// the same every time.
type offerHeap []*offer

func (h offerHeap) Len() int { return len(h) }
func (h offerHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].at, h[j].at = i, j
}
func (h offerHeap) Less(i, j int) bool {
	a, b := h[i], h[j]
	return cmp.Or(
		cmp.Compare(min(a.cost, 1), min(b.cost, 1)),
		cmp.Compare(b.value*float64(max(a.cost, 1)), a.value*float64(max(b.cost, 1))),
		slices.CompareFunc(a.picks, b.picks, func(x, y pick) int {
			return cmp.Or(x.pkg.Compare(y.pkg), cmp.Compare(y.to, x.to))
		}),
		cmp.Compare(a.units[0].d.ID, b.units[0].d.ID),
	) < 0
}
func (h *offerHeap) Push(x any) {
	o := x.(*offer)
	o.at = len(*h)
	*h = append(*h, o)
}
func (h *offerHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	last.at = -1
	*h = old[:len(old)-1]
	return last
}
