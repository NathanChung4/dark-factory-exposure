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
	worth []float64 // per unit of one pick, what it gains wherever rule 3 allows it

	value float64 // the sum of the gains
	cost  int     // slots it would newly take
	stale bool    // waiting to be totalled
	owed  bitset  // the units whose gains are to be worked out again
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
	known       map[string]bool   // offers of several picks made, by name
	single      map[single]bool   // offers of one pick made
	proposed    []*offer          // those of propose, in order: map order is random
	byPick      map[pick][]*offer // shared offers, by what they buy
	running     map[version.Package][]*unit

	failed map[attempt]bool // sets searched for in vain

	budget, ahead allowance // the work left for the searches
	large         [][]pick  // sets of many upgrades found so far
}

// single tells apart the offers of one pick: a plain one is its deployment's.
type single struct {
	pick
	deployment *unit
}

// attempt is what a search for a closing set depends on.
type attempt struct {
	shape  *shape
	at     int
	moves  string
	joined int
}

func newBoard(in *Input) *board {
	catalog, required := newCatalog(in)
	b := &board{
		day:         in.Day,
		pendingDays: pendingDays(catalog),
		catalog:     catalog,
		ledger:      newLedger(in.Slots),
		known:       map[string]bool{},
		single:      map[single]bool{},
		byPick:      map[pick][]*offer{},
		running:     map[version.Package][]*unit{},
		failed:      map[attempt]bool{},
		ahead:       allowance{aheadWork},
	}
	shapes := newShapes(catalog, required)
	b.seat(in, shapes)
	members := 0
	for _, u := range b.units {
		for _, m := range u.members {
			if m != nil {
				members++
			}
		}
	}
	b.budget = allowance{max(leastPlanWork, planWork-members*memberWork)}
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
	var closing []*want
	asked := map[*variable]*want{}
	var further []*want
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
			w := asked[v]
			if w == nil {
				w = &want{shape: u.a.shape, at: i}
				asked[v] = w
				if v.exposed() && !(single >= 0 && v.closes(single)) {
					closing = append(closing, w)
				}
				if newest := v.newest(); newest >= 0 && newest != single {
					further = append(further, w)
				}
			}
			w.weight += m.weight()
		}
	}
	alone := newLedger(1 << 30) // nothing taken, room for any set
	b.findClosing(closing, alone)
	b.findAhead(further, alone)

	var sets []*wanted
	named := map[string]*wanted{}
	for _, u := range b.units {
		for i, m := range u.members {
			if m == nil {
				continue
			}
			for _, set := range u.a.shape.vars[i].sets {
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

// want is a package of a list of packages that a set may be searched for.
type want struct {
	shape  *shape
	at     int
	weight float64 // of the exposures to it, over the deployments of the list
}

// findClosing looks for the smallest set that closes the exposure of each
// package which cannot close it alone: cheaply for each, the weightiest first,
// and then with more for those that need it.
func (b *board) findClosing(wants []*want, l *ledger) {
	slices.SortStableFunc(wants, func(a, b *want) int { return cmp.Compare(b.weight, a.weight) })
	// The sets that move further ahead and the slots left over are still to come.
	const held = finishWork + aheadWork
	var hard []*want
	for k, w := range wants {
		share := 4 * (b.budget.left - held) / (len(wants) - k)
		// The heaviest may do more: a large set takes a lot to find, and one
		// found serves many.
		most := max(mostCheap/(k+1), min(mostCheap, max(leastCheap, share)))
		if !b.seek(w, l, min(most, b.budget.left-held)) {
			hard = append(hard, w)
		}
	}
	for k, w := range hard {
		// The last few share all that is left.
		left := b.budget.left - held
		b.seek(w, l, min(left, max(mostCheap, left/min(3, len(hard)-k))))
	}
}

// seek looks for the set that closes the exposure of one want, doing at most
// about that much work, and reports whether there is nothing more to try.
func (b *board) seek(w *want, l *ledger, most int) bool {
	v := &w.shape.vars[w.at]
	fresh := newAssignment(w.shape)
	set, complete := b.reuse(&fresh, w.at, v.closes), true
	if set == nil {
		set, complete = b.search(&fresh, l, w.at, v.closes, most)
		b.keep(w.shape, set)
	}
	v.closing, v.hopeless = set, set == nil
	if set != nil {
		v.sets = [][]step{set}
	}
	return set != nil || complete
}

// findAhead looks for sets that reach the newest release of each package, which
// is the one least likely to be in a later advisory, the packages with the most
// exposure first, while there is work to spare.
func (b *board) findAhead(wants []*want, l *ledger) {
	slices.SortStableFunc(wants, func(a, b *want) int { return cmp.Compare(b.weight, a.weight) })
	for _, w := range wants {
		v := &w.shape.vars[w.at]
		newest := v.newest()
		// Releases that requirements cannot tell from the newest are as good.
		asGood := func(to int) bool {
			return to == newest || v.state.kinds[to] == v.state.kinds[newest] && v.state.risk[to] <= v.state.risk[newest]
		}
		fresh := newAssignment(w.shape)
		set := b.reuse(&fresh, w.at, asGood)
		if set == nil && b.ahead.left > 0 {
			before := b.budget.left
			set, _ = b.search(&fresh, l, w.at, asGood, min(b.ahead.left, b.budget.left-finishWork))
			b.ahead.draw(before - b.budget.left)
			b.keep(w.shape, set)
		}
		if set != nil {
			v.sets = append(v.sets, set)
		}
	}
}

// search looks for a set that the plan is not exact about, on what the plan has
// left: at most about that much work, and none if that is nothing.
func (b *board) search(a *assignment, l *ledger, at int, roots func(to int) bool, most int) (set []step, complete bool) {
	if most <= 0 {
		return nil, false
	}
	built := a.shape.net != nil
	set, complete, work := smallestSet(a, l, at, roots, most, false)
	if !built && a.shape.net != nil {
		work += a.shape.net.cost
	}
	b.budget.draw(work)
	return set, complete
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
	if !b.unmade(u, picks) {
		return
	}
	o := &offer{picks: picks, at: -1}
	b.proposed = append(b.proposed, o)
	if !shared {
		b.reach(o, u)
		return
	}
	var seen map[*unit]bool
	if len(picks) > 1 {
		seen = map[*unit]bool{}
	}
	for _, p := range picks {
		b.byPick[p] = append(b.byPick[p], o)
		for _, other := range b.running[p.pkg] {
			if at := other.a.shape.local[p.pkg]; !seen[other] && p.to >= other.members[at].move.next {
				if seen != nil {
					seen[other] = true
				}
				b.reach(o, other)
			}
		}
		if len(picks) > 1 {
			b.offer(u, []pick{p})
		}
	}
}

// unmade records the offer of the picks, and reports whether it was not there.
func (b *board) unmade(u *unit, picks []pick) bool {
	if len(picks) == 1 {
		key := single{pick: picks[0]}
		if picks[0].pkg.Ecosystem == version.Plain {
			key.deployment = u
		}
		made := b.single[key]
		b.single[key] = true
		return !made
	}
	name := offerName(u, picks)
	made := b.known[name]
	b.known[name] = true
	return !made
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
	r := reach{o: o, i: len(o.units), only: -1}
	if len(o.picks) == 1 {
		r.only = u.a.shape.local[o.picks[0].pkg] // every unit of such an offer runs it
		r.near = u.a.shape.near[r.only]
		worth := 0.0
		if m := u.members[r.only]; m != nil && o.picks[0].to >= m.move.next {
			worth = b.worth(m, o.picks[0].to)
		}
		o.worth = append(o.worth, worth)
	} else {
		r.near = newBitset(len(u.a.shape.vars))
		for _, p := range o.picks {
			if at, runs := u.a.shape.local[p.pkg]; runs {
				r.near.join(u.a.shape.near[at])
			}
		}
	}
	u.reach = append(u.reach, r)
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
		gain := b.worth(u.members[at], to)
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
	return u.gainAlone(r.only, r.o.picks[0].to, r.o.worth[r.i])
}

// gainAlone is what one upgrade gains: its worth wherever rule 3 allows it.
func (u *unit) gainAlone(at, to int, worth float64) float64 {
	if worth == 0 || u.a.to[at] >= 0 || !u.a.allows(at, to) {
		return 0
	}
	return worth
}

// value works the offer out afresh and puts it where it belongs in the heap. An
// offer of several upgrades starts from the most it could gain, and is priced
// when that brings it to the top.
func (b *board) value(o *offer) {
	o.gains = make([]float64, len(o.units))
	for i, u := range o.units {
		if len(o.picks) == 1 {
			o.gains[i] = u.gainAlone(u.a.shape.local[o.picks[0].pkg], o.picks[0].to, o.worth[i])
		} else if o.gains[i] = b.most(o, u); o.gains[i] > 0 {
			o.owe(i)
		}
	}
	o.value = 0
	for _, gain := range o.gains {
		o.value += gain
	}
	b.place(o)
}

// most is what the offer would gain on the unit if rule 3 allowed every upgrade
// of it that gains.
func (b *board) most(o *offer, u *unit) float64 {
	var sum float64
	for _, p := range o.picks {
		if at, runs := u.a.shape.local[p.pkg]; runs && u.a.to[at] < 0 {
			if m := u.members[at]; m != nil && p.to >= m.move.next {
				sum += max(0, b.worth(m, p.to))
			}
		}
	}
	return sum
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
// is left comes back if a slot it needs is taken for another. An offer of
// several upgrades is costly to price, so its gains are worked out again only
// when it comes to the top.
func (b *board) fill() {
	for b.offers.Len() > 0 {
		o := heap.Pop(&b.offers).(*offer)
		if !o.owed.empty() {
			b.reprice(o)
			continue
		}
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
				switch {
				case r.only < 0 && r.o.at >= 0:
					r.o.owe(r.i)
				case b.gained(r.o, r.i, b.regain(&r, u)):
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

// gained records what the offer now gains on one of its units, and reports
// whether that changed.
func (b *board) gained(o *offer, i int, gain float64) bool {
	if gain == o.gains[i] {
		return false
	}
	o.value += gain - o.gains[i]
	o.gains[i] = gain
	if math.Abs(o.value) < negligible {
		o.value = 0
	}
	return true
}

// owe notes that the offer's gain on a unit is to be worked out again.
func (o *offer) owe(i int) {
	if o.owed == nil {
		o.owed = newBitset(len(o.units))
	}
	o.owed.add(i)
}

// reprice works out the gains owed and puts the offer back where it belongs.
func (b *board) reprice(o *offer) {
	for i := range o.owed.all() {
		b.gained(o, i, b.gainOf(o, o.units[i]))
	}
	clear(o.owed)
	b.place(o)
}

// close returns a set that closes the exposure of variable at within the slots
// left, or nil. A set that propose looked for in vain is not looked for again,
// since moves already made only narrow the choice.
func (b *board) close(u *unit, at int) []step {
	v := &u.a.shape.vars[at]
	if set := b.reuse(&u.a, at, v.closes); b.fits(u, set) {
		return set
	}
	if !v.hopeless {
		share := max(leastCheap, b.budget.left/64)
		set, complete := b.search(&u.a, b.ledger, at, v.closes, min(share, b.budget.left))
		if set != nil || complete {
			return set
		}
	}
	// The work for it is gone. One upgrade is still found, and the set found
	// when there was more to spend may serve.
	if set := b.alone(u, at); set != nil {
		return set
	}
	if b.fits(u, v.closing) && u.a.takes(v.closing) {
		return v.closing
	}
	return nil
}

// alone returns the one upgrade of variable at that closes an exposure, rule 3
// allows and the slots fit, or nil: one whose slot is taken before one that
// needs a new slot, then the least exposed, then the newest.
func (b *board) alone(u *unit, at int) []step {
	v := &u.a.shape.vars[at]
	best, paid := -1, 0
	for to := v.move.next; to < len(v.state.releases); to++ {
		if v.state.releases[to].Yanked || !v.closes(to) || !u.a.allows(at, to) {
			continue
		}
		cost := b.ledger.cost(u.d.ID, v.pkg, v.state, to)
		if cost > b.ledger.left() {
			continue
		}
		if best < 0 || cost < paid || cost == paid && v.state.risk[to] <= v.state.risk[best] {
			best, paid = to, cost
		}
	}
	if best < 0 {
		return nil
	}
	return []step{{at, best}}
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
