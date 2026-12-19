package planner

import (
	"cmp"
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
	reach   [][]reach // per variable, the offers that would move it here
	joined  int       // slots taken that it could join
	changed int       // the purchase that last moved something here
	parked  []*offer  // offers to it alone that could gain nothing when last priced
}

// pick is a package and the release an offer moves it to.
type pick struct {
	pkg version.Package
	num int // the package's, to find it among those a deployment runs
	to  int
}

// board is the state of one plan being made.
type board struct {
	day         int64
	pendingDays int64
	catalog     map[version.Package]*packageState
	ledger      *ledger
	units       []*unit // by deployment
	offers      offerHeap
	parked      []*offer // shared offers that could gain nothing when last priced
	purchases   int
	known       map[string]bool   // offers of several picks made, by name
	single      map[single]bool   // offers of one pick made
	proposed    []*offer          // those of propose, in order: map order is random
	byPick      map[pick][]*offer // shared offers, by what they buy
	running     map[version.Package][]*unit

	failed map[attempt]bool   // sets searched for in vain
	found  map[attempt][]step // the small set each attempt found, or nil
	small  allowance          // the checks of rule 3 left for trying small sets

	budget, ahead allowance // the work left for the searches
	large         [][]pick  // sets of many upgrades found so far

	pricing allowance // the checks of rule 3 left for pricing offers and taking them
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
		found:       map[attempt][]step{},
		small:       allowance{smallWork},
		ahead:       allowance{aheadWork},
		pricing:     allowance{priceWork},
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
		b.rank(o)
	}
	return b
}

// seat lays out the deployments the plan may upgrade.
func (b *board) seat(in *Input, shapes *shapes) {
	fixBy := make(map[pair]map[string]int64, len(in.Exposures))
	accepted := map[pair]map[string]int64{}             // the last day, by advisory
	waived := map[string]map[version.Package][]string{} // per deployment, what rule 4 does not count
	for _, e := range in.Exposures {
		key := pair{e.DeploymentID, e.Package}
		if fixBy[key] == nil {
			fixBy[key] = map[string]int64{}
		}
		fixBy[key][e.AdvisoryID] = e.FixBy
		if !e.accepted(b.day) {
			continue
		}
		if accepted[key] == nil {
			accepted[key] = map[string]int64{}
		}
		accepted[key][e.AdvisoryID] = *e.AcceptedUntil
		if waived[e.DeploymentID] == nil {
			waived[e.DeploymentID] = map[version.Package][]string{}
		}
		waived[e.DeploymentID][e.Package] = append(waived[e.DeploymentID][e.Package], e.AdvisoryID)
	}
	deployments := make([]*Deployment, len(in.Deployments))
	for i := range in.Deployments {
		deployments[i] = &in.Deployments[i]
	}
	slices.SortFunc(deployments, func(a, b *Deployment) int { return cmp.Compare(a.ID, b.ID) })
	earlier := newOutcomes(in)
	for _, d := range deployments {
		if !d.available(b.day) {
			continue
		}
		wait := float64(d.nextAvailable(b.day)-b.day) + queueDays
		s := shapes.of(d.Packages, waived[d.ID])
		u := &unit{d: d, a: newAssignment(s), members: make([]*member, len(s.vars)), reach: make([][]reach, len(s.vars))}
		for i, v := range s.vars {
			if v.state == nil || v.move.next == len(v.state.releases) {
				continue
			}
			key := pair{d.ID, v.pkg}
			m := &member{d: d, state: v.state, move: v.move, fixBy: fixBy[key], wait: wait,
				accepted: v.state.byNumber(accepted[key]), blocked: earlier.blocked[d.Team]}
			if sent, ok := earlier.pending[key]; ok {
				// One that is no longer newer than what runs says nothing.
				if to, newer := v.state.release(sent.version); newer && to >= v.move.next {
					m.sent, m.ran = to, sent.chance
				}
			}
			u.members[i] = m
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
				b.offer(u, []pick{{v.pkg, v.state.num, single}})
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
		v := &s.vars[st.at]
		picks[i] = pick{v.pkg, v.state.num, st.to}
	}
	slices.SortFunc(picks, func(a, b pick) int { return a.pkg.Compare(b.pkg) })
	return picks
}

// offer adds the offer of the picks, unless it is there, and returns it. A plain upgrade takes a
// slot of its own, so a plain offer is for the one deployment; any other is for
// every deployment that runs one of its packages at an older release, and each
// of its picks is offered on its own too, to be ridden once its slot is taken.
func (b *board) offer(u *unit, picks []pick) *offer {
	shared := picks[0].pkg.Ecosystem != version.Plain
	if !b.unmade(u, picks) {
		return nil
	}
	o := &offer{picks: picks, at: -1, priced: -1}
	b.proposed = append(b.proposed, o)
	if !shared {
		b.reach(o, u)
		o.gains = make([]float64, len(o.units))
		return o
	}
	var seen map[*unit]bool
	if len(picks) > 1 {
		seen = map[*unit]bool{}
	}
	for _, p := range picks {
		b.byPick[p] = append(b.byPick[p], o)
		for _, other := range b.running[p.pkg] {
			if at, _ := other.a.shape.of(p); !seen[other] && p.to >= other.members[at].move.next {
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
	o.gains = make([]float64, len(o.units))
	return o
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

// open is an exposure of a deployment that the plan has left open.
type open struct {
	u      *unit
	at     int
	weight float64
}

// attempt is what a look for a closing set depends on: the list of packages, the
// one to close, the moves so far and the slots that could be joined.
func (b *board) attempt(o open) attempt {
	return attempt{o.u.a.shape, o.at, o.u.a.describe(), b.ledger.bearing(o.u.joined, len(o.u.a.to))}
}

// complete sees to rule 4: while some set of upgrades of one deployment that the
// slots left allow would close an exposure, make it, the weightiest exposure
// first, and every small set before any that takes a search. It reports whether
// it made any.
func (b *board) complete() bool {
	var wants []open
	for _, u := range b.units {
		for at, m := range u.members {
			if m == nil || !u.a.shape.vars[at].exposed() || u.a.to[at] >= 0 {
				continue
			}
			wants = append(wants, open{u, at, m.weight()})
		}
	}
	slices.SortStableFunc(wants, func(a, b open) int { return cmp.Compare(b.weight, a.weight) })

	made := false
	for _, w := range wants {
		u := w.u
		if u.a.to[w.at] >= 0 {
			continue
		}
		key := b.attempt(w)
		set, looked := b.found[key]
		if !looked && b.small.left > 0 {
			set = b.few(u, w.at)
			b.found[key] = set
		}
		if b.fits(u, set) && u.a.takes(set) {
			b.make(u, set)
			made = true
		}
	}
	for _, w := range wants {
		u := w.u
		if u.a.to[w.at] >= 0 {
			continue
		}
		key := b.attempt(w)
		if b.failed[key] {
			continue
		}
		set := b.close(u, w.at)
		if set == nil {
			b.failed[key] = true
			continue
		}
		b.make(u, set)
		made = true
	}
	return made
}

// make adds the set to the unit's moves.
func (b *board) make(u *unit, set []step) {
	base := len(u.a.moved)
	for _, s := range set {
		u.a.set(s.at, s.to)
	}
	b.settle([]*unit{u}, []int{base})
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
