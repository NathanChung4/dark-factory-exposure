package planner

import (
	"cmp"
	"container/heap"
	"math"
	"slices"

	"exposure/internal/version"
)

// Tuning values, chosen by measuring whole quarters (see tools/).
const (
	// flagCaution scales the chance of a later exploit flag: a flag that does
	// arrive can still be answered then, so it counts for less than its odds.
	flagCaution = 0.3
	// queueDays is added to the wait for the next window: a deployment passed
	// over today is likely to be passed over again.
	queueDays = 6.0
	// A fix announced but not yet released would need a second upgrade of the
	// same package, so while it is expected (see pendingDays) an upgrade that
	// leaves its advisory open is worth only this share of its value.
	pendingDiscount = 0.25
	// ahead scales the value of an upgrade that closes nothing today but moves
	// off versions a later advisory is likely to contain.
	ahead = 10.0
	// behindHalf is how many releases behind the newest make a future advisory
	// half as likely to matter as it can.
	behindHalf = 2.0
)

// Priors for how often advisories arrive for a package.
const (
	priorAdvisories = 0.5
	priorDays       = 30.0
)

// Plan fills the slots with what would lose the most by waiting. An upgrade is
// worth the weight it removes for as long as the deployment would otherwise wait
// for another chance. A slot goes to whatever is worth most together: one plain
// upgrade, or every deployment that one version of another package serves. Spare
// slots move deployments off old releases.
func Plan(in Input) []Upgrade {
	b := newBoard(in)
	b.fill()
	b.ride()
	b.complete()
	b.ride()
	return b.upgrades()
}

// member is one package of a deployment that today's plan may upgrade.
type member struct {
	d      *Deployment
	pkg    version.Package
	state  *packageState
	move   *move
	fixBy  map[string]int64 // fix-by days of its open exposures, by advisory
	wait   float64          // days it would otherwise wait for another chance
	chosen int              // the release it moves to, or -1
}

// offer is one slot's worth of upgrades: the members it can move to a release.
type offer struct {
	members []*member
	target  int
	value   float64 // an upper bound once any member has been taken
}

// board is the state of one plan being made.
type board struct {
	day, slots, used int64
	pendingDays      int64
	members          []*member // by deployment, then package
	offers           offerHeap
	targets          map[version.Package][]int // releases that hold a slot
}

func newBoard(in Input) *board {
	b := &board{day: in.Day, slots: max(0, in.Slots), targets: map[version.Package][]int{}}
	catalog := newCatalog(&in)
	b.pendingDays = pendingDays(catalog)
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
	groups := map[version.Package][]*member{}
	for _, d := range deployments {
		if !d.available(in.Day) {
			continue
		}
		wait := float64(d.nextAvailable(in.Day)-in.Day) + queueDays
		for _, pkg := range sortedPackages(d.Packages) {
			state := catalog[pkg]
			if state == nil {
				continue
			}
			m := &member{d: d, pkg: pkg, state: state, move: state.from(d.Packages[pkg]),
				fixBy: fixBy[pair{d.ID, pkg}], wait: wait, chosen: -1}
			if m.move.best < 0 {
				continue
			}
			b.members = append(b.members, m)
			if pkg.Ecosystem == version.Plain {
				b.offers = append(b.offers, &offer{members: []*member{m}, target: m.move.best})
			} else {
				groups[pkg] = append(groups[pkg], m)
			}
		}
	}
	for _, members := range groups {
		b.offers = append(b.offers, groupOffers(members)...)
	}
	for _, o := range b.offers {
		o.value = b.worth(o)
	}
	heap.Init(&b.offers)
	return b
}

// groupOffers offers each release that some member of one package prefers.
func groupOffers(members []*member) []*offer {
	var targets []int
	for _, m := range members {
		targets = append(targets, m.move.best)
	}
	slices.Sort(targets)
	var offers []*offer
	for _, target := range slices.Compact(targets) {
		o := &offer{target: target}
		for _, m := range members {
			if m.move.next <= target {
				o.members = append(o.members, m)
			}
		}
		offers = append(offers, o)
	}
	return offers
}

func sortedPackages(packages map[version.Package]version.Version) []version.Package {
	list := make([]version.Package, 0, len(packages))
	for pkg := range packages {
		list = append(list, pkg)
	}
	slices.SortFunc(list, version.Package.Compare)
	return list
}

// worth is what an offer's slot would gain for members not yet moved.
func (b *board) worth(o *offer) float64 {
	var sum float64
	for _, m := range o.members {
		if m.chosen < 0 {
			sum += max(0, b.gain(m, o.target))
		}
	}
	return sum
}

// fill gives slots to the offers in order of worth. Worth only falls as members
// are taken, so an offer is revalued when it reaches the top.
func (b *board) fill() {
	for b.used < b.slots && b.offers.Len() > 0 {
		o := b.offers[0]
		value := b.worth(o)
		if value <= 0 {
			heap.Pop(&b.offers)
			continue
		}
		if value < o.value {
			o.value = value
			heap.Fix(&b.offers, 0)
			continue
		}
		heap.Pop(&b.offers)
		b.take(o.members[0].pkg, o.target)
		for _, m := range o.members {
			if m.chosen < 0 && b.gain(m, o.target) > 0 {
				m.chosen = o.target
			}
		}
	}
}

// take spends a slot on a release of a package.
func (b *board) take(pkg version.Package, target int) {
	b.used++
	if pkg.Ecosystem != version.Plain {
		b.targets[pkg] = append(b.targets[pkg], target)
	}
}

// ride moves members, at no cost, to the best release that already holds a slot.
func (b *board) ride() {
	for _, m := range b.members {
		var best float64
		if m.chosen >= 0 {
			best = b.gain(m, m.chosen)
		}
		for _, target := range b.targets[m.pkg] {
			if target < m.move.next {
				continue
			}
			if gain := b.gain(m, target); gain > best {
				m.chosen, best = target, gain
			}
		}
	}
}

// complete sees to rule 4: while a slot is left, or without one, no upgrade that
// would close an exposure is left out.
func (b *board) complete() {
	for _, m := range b.members {
		if m.chosen >= 0 || !m.move.closes {
			continue
		}
		free := slices.IndexFunc(b.targets[m.pkg], func(target int) bool {
			return target >= m.move.next && m.move.held.exceeds(m.state.cover[target])
		})
		switch {
		case free >= 0:
			m.chosen = b.targets[m.pkg][free]
		case b.used < b.slots:
			b.take(m.pkg, m.move.best)
			m.chosen = m.move.best
		}
	}
}

func (b *board) upgrades() []Upgrade {
	upgrades := []Upgrade{}
	for _, m := range b.members {
		if m.chosen >= 0 {
			upgrades = append(upgrades, Upgrade{m.d.ID, m.pkg, m.state.releases[m.chosen].Version})
		}
	}
	return upgrades
}

// gain is the value of moving the member to a newer release: the weight it saves
// over the days it would otherwise wait, and the later advisories it avoids.
func (b *board) gain(m *member, target int) float64 {
	p, day := m.state, b.day
	var value float64
	if m.move.held.exceeds(p.cover[target]) {
		value = m.closingValue(target, day)
		if m.leavesFixPending(target, day, b.pendingDays) {
			value *= pendingDiscount
		}
	} else {
		value = -m.openingValue(target)
	}
	return (value + m.aheadValue(target, day)) * float64(m.d.Criticality)
}

// nextAvailable returns the first day after day on which the deployment can be
// upgraded, looking no further than the longest quarter.
func (d *Deployment) nextAvailable(day int64) int64 {
	const horizon = 180
	next := day + 1
	for next < day+horizon && !d.available(next) {
		next++
	}
	return next
}

// closingValue is the weight per unit of criticality that the move saves over
// the days it would otherwise wait, counting the days past a fix-by day.
func (m *member) closingValue(target int, day int64) float64 {
	p, after := m.state, m.state.cover[target]
	var value float64
	for i := range m.move.held.all() {
		if after.has(i) {
			continue
		}
		late := 0.0
		if due, ok := m.fixBy[p.advisories[i].ID]; ok {
			late = math.Min(m.wait, math.Max(0, float64(day-due)+m.wait-1))
		}
		value += p.weights[i] * (m.wait + (overdueFactor-1)*late)
	}
	return value - m.openingValue(target)
}

// openingValue is what the exposures the move would open add over the same days.
func (m *member) openingValue(target int) float64 {
	var value float64
	for i := range m.state.cover[target].all() {
		if !m.move.held.has(i) {
			value += m.state.weights[i] * m.wait
		}
	}
	return value
}

// leavesFixPending reports whether the move leaves open a recent advisory whose
// announced fix has not been released yet.
func (m *member) leavesFixPending(target int, day, pendingDays int64) bool {
	p := m.state
	newest := p.releases[len(p.releases)-1].Version
	unreleased := func(r version.Range) bool { return r.Fixed != nil && r.Fixed.Compare(newest) > 0 }
	for i := range m.move.held.all() {
		a := p.advisories[i]
		if p.cover[target].has(i) && day-a.PublishedDay <= pendingDays && slices.ContainsFunc(a.Ranges, unreleased) {
			return true
		}
	}
	return false
}

// aheadValue estimates the weight per unit of criticality that advisories yet to
// come would add to the running version but not to the target: the further behind
// the newest release a version is, the likelier a new advisory contains it.
func (m *member) aheadValue(target int, day int64) float64 {
	p := m.state
	rate := (float64(len(p.advisories)) + priorAdvisories) / (float64(day) + priorDays)
	exposed := func(behind int) float64 {
		return float64(behind) / (float64(behind) + behindHalf)
	}
	return ahead * rate * (exposed(len(p.releases)-m.move.next) - exposed(len(p.releases)-1-target))
}

// offerHeap keeps the offer of greatest worth on top; ties go by package, release
// and first deployment so that the plan is the same every time.
type offerHeap []*offer

func (h offerHeap) Len() int      { return len(h) }
func (h offerHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h offerHeap) Less(i, j int) bool {
	a, b := h[i], h[j]
	return cmp.Or(
		cmp.Compare(b.value, a.value),
		a.members[0].pkg.Compare(b.members[0].pkg),
		cmp.Compare(b.target, a.target),
		cmp.Compare(a.members[0].d.ID, b.members[0].d.ID),
	) < 0
}
func (h *offerHeap) Push(x any) { *h = append(*h, x.(*offer)) }
func (h *offerHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	*h = old[:len(old)-1]
	return last
}
