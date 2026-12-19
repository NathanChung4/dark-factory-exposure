package planner

import (
	"cmp"
	"container/heap"
	"slices"

	"exposure/internal/version"
)

// offer is a set of upgrades that can be bought together.
type offer struct {
	picks []pick // by package
	units []*unit
	gains []float64 // per unit, what it gained when last priced
	worth []float64 // per unit of one pick, what it gains wherever rule 3 allows it

	value  float64 // what it gained when last priced, or else the most it could
	most   float64 // the worth of its picks wherever they have not been made
	priced int     // the purchase after which it was last priced, -1 for never
	cost   int     // slots it would newly take
	at     int     // place in the heap, -1 outside it
	parked bool    // waiting for a purchase that could let it gain
}

// reach is a unit an offer could move a package on.
type reach struct {
	o    *offer
	most float64 // what that adds to the most the offer could gain
}

// negligible is what rounding can leave of the most an offer could gain once all
// of it has gone.
const negligible = 1e-6

// priceWork is how many checks of rule 3 a plan may make in pricing offers and
// taking them. An offer is priced on every unit it reaches, and again after
// later purchases, so without a bound the time for it grows with deployments,
// offers and purchases together. Once it is spent nothing more is priced, and
// rule 4 is seen to one exposure at a time.
const priceWork = 45_000_000

// reach adds a unit to those the offer is for.
func (b *board) reach(o *offer, u *unit) {
	o.units = append(o.units, u)
	for _, p := range o.picks {
		at, runs := u.a.shape.of(p)
		worth := 0.0
		if runs && u.members[at] != nil && p.to >= u.members[at].move.next {
			worth = b.worth(u.members[at], p.to)
			if u.a.to[at] < 0 {
				u.reach[at] = append(u.reach[at], reach{o, max(0, worth)})
				o.most += max(0, worth)
			}
		}
		if len(o.picks) == 1 {
			o.worth = append(o.worth, worth)
		}
	}
}

// apply moves what the offer can move on the unit: as much of it as rule 3
// allows and as is worth making. It returns the gain; the moves it made are the
// ones after those the unit had.
func (b *board) apply(o *offer, u *unit) float64 {
	a := &u.a
	base := len(a.moved)
	for _, p := range o.picks {
		at, runs := a.shape.of(p)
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

// gainOn is what the offer would gain on its unit i now. One upgrade gains its
// worth wherever rule 3 allows it.
func (b *board) gainOn(o *offer, i int) float64 {
	u := o.units[i]
	if len(o.picks) == 1 {
		at, _ := u.a.shape.of(o.picks[0]) // every unit of such an offer runs it
		to := o.picks[0].to
		if o.worth[i] == 0 || u.a.to[at] >= 0 || !u.a.allows(at, to) {
			return 0
		}
		return o.worth[i]
	}
	base := len(u.a.moved)
	gain := b.apply(o, u)
	for len(u.a.moved) > base {
		u.a.undo()
	}
	return max(0, gain)
}

// spend draws from the pricing allowance what was checked on the unit since it
// had made so many checks, and one for looking at it.
func (b *board) spend(u *unit, checks int) {
	b.pricing.draw(u.a.checks - checks + 1)
}

// reprice works out what the offer gains now and puts it back where that places
// it. Only the units that a purchase has moved since it was last priced can gain
// otherwise than they did.
func (b *board) reprice(o *offer) {
	var value float64
	for i, u := range o.units {
		if b.pricing.left <= 0 {
			return
		}
		checks := u.a.checks
		if u.changed > o.priced {
			o.gains[i] = b.gainOn(o, i)
		}
		b.spend(u, checks)
		value += o.gains[i]
	}
	o.value, o.priced = value, b.purchases
	b.place(o)
	if o.at < 0 && value <= 0 && o.most > negligible {
		b.park(o)
	}
}

// park keeps an offer that could gain nothing until a purchase may have changed
// that.
func (b *board) park(o *offer) {
	o.parked = true
	if len(o.units) == 1 {
		o.units[0].parked = append(o.units[0].parked, o)
	} else {
		b.parked = append(b.parked, o)
	}
}

// rank places the offer by the most it could gain, until it is priced.
func (b *board) rank(o *offer) {
	o.parked = false
	if o.most > negligible {
		o.value = o.most
		b.place(o)
	}
}

// rouse ranks again the parked shared offers of which some unit has moved since
// they were priced, and reports whether that gave any to take.
func (b *board) rouse() bool {
	parked := b.parked
	b.parked = b.parked[:0]
	for _, o := range parked {
		if !o.parked || b.pricing.left <= 0 {
			continue
		}
		moved := slices.ContainsFunc(o.units, func(u *unit) bool { return u.changed > o.priced })
		b.pricing.draw(len(o.units))
		if moved {
			b.rank(o)
		} else {
			b.parked = append(b.parked, o)
		}
	}
	return b.offers.Len() > 0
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

// fill takes offers, best first, while any can be had and the pricing allowance
// lasts. An offer is priced when it comes to the top, and bought if it is still
// there. One that costs more than is left comes back if a slot it needs is taken
// for another.
func (b *board) fill() {
	for b.pricing.left > 0 {
		if b.offers.Len() == 0 {
			if !b.rouse() {
				return
			}
			continue
		}
		o := heap.Pop(&b.offers).(*offer)
		switch {
		case o.cost > b.ledger.left():
		case o.priced < b.purchases:
			b.reprice(o)
		case o.value > 0:
			b.buy(o)
		}
	}
}

// buy takes the offer on every unit that gains by it.
func (b *board) buy(o *offer) {
	var changed []*unit
	var from []int
	for i, u := range o.units {
		if o.gains[i] > 0 && b.pricing.left > 0 {
			base, checks := len(u.a.moved), u.a.checks
			b.apply(o, u)
			b.spend(u, checks)
			if len(u.a.moved) > base {
				changed = append(changed, u)
				from = append(from, base)
			}
		}
	}
	b.settle(changed, from)
}

// settle records the slots the units' new moves take, and ranks again the offers
// that may now gain or cost less. New moves are those after the first from of each
// unit's. A unit moves a package once, so what this does over a plan grows with
// its upgrades and with the offers that reach them.
func (b *board) settle(changed []*unit, from []int) {
	b.purchases++
	var taken []pick
	for i, u := range changed {
		u.changed = b.purchases
		for _, at := range u.a.moved[from[i]:] {
			for _, r := range u.reach[at] {
				r.o.most -= r.most
			}
			v := &u.a.shape.vars[at]
			p := pick{v.pkg, v.state.num, u.a.to[at]}
			if b.ledger.take(u.d.ID, p.pkg, b.catalog[p.pkg], p.to) && p.pkg.Ecosystem != version.Plain {
				taken = append(taken, p)
				for _, other := range b.running[p.pkg] {
					other.joined++
				}
				if made := b.offer(u, []pick{p}); made != nil {
					b.rank(made) // for others to ride
				}
			}
		}
	}
	for _, u := range changed {
		parked := u.parked
		u.parked = nil
		for _, o := range parked {
			b.rank(o)
		}
	}
	for _, p := range taken {
		for _, o := range b.byPick[p] {
			b.rank(o)
		}
	}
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
