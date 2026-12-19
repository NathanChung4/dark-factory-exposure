package planner

import (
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

// member is one package of a deployment that today's plan may upgrade.
type member struct {
	d     *Deployment
	state *packageState
	move  *move
	fixBy map[string]int64 // fix-by days of its open exposures, by advisory
	// The last day of the acceptances that cover today, by advisory number.
	accepted map[int]int64
	// An earlier upgrade unheard of: the release, and the chance it ran.
	sent    int
	ran     float64
	blocked float64   // the chance its team carries nothing out today
	wait    float64   // days it would otherwise wait for another chance
	gains   []float64 // per release, its gain, kept once worked out
	stake   []float64 // per advisory held, what closing it saves, likewise
}

// worth is gain, worked out once for each release: offers of several upgrades
// ask it again every time they are priced.
func (b *board) worth(m *member, target int) float64 {
	if m.gains == nil {
		m.gains = make([]float64, len(m.state.releases))
		for i := range m.gains {
			m.gains[i] = math.NaN()
		}
	}
	if math.IsNaN(m.gains[target]) {
		m.gains[target] = b.gain(m, target)
	}
	return m.gains[target]
}

// gain is what moving the member to a newer release is expected to be worth:
// less whatever an earlier upgrade unheard of may already have brought, and
// only as far as its team carries it out.
func (b *board) gain(m *member, target int) float64 {
	value := b.saving(m, target)
	if value <= 0 {
		return value
	}
	if m.ran > 0 {
		value -= m.ran * max(0, min(value, b.saving(m, m.sent)))
	}
	return value * (1 - m.blocked)
}

// saving is the value of moving the member to a newer release: the weight it saves
// over the days it would otherwise wait, and the later advisories it avoids.
func (b *board) saving(m *member, target int) float64 {
	p, day := m.state, b.day
	var value float64
	if m.move.held.exceeds(p.cover[target]) {
		value = m.closingValue(target, day)
		if m.leavesFixPending(target, day, b.pendingDays) {
			value *= pendingDiscount
		}
	} else {
		value = -m.openingValue(target, day)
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

// weight is that of the exposures the deployment has to the package today.
func (m *member) weight() float64 {
	var sum float64
	for i := range m.move.held.all() {
		if _, accepted := m.accepted[i]; !accepted {
			sum += m.state.weights[i]
		}
	}
	return sum * float64(m.d.Criticality)
}

// closingValue is the weight per unit of criticality that the move saves over
// the days it would otherwise wait, counting the days past a fix-by day.
func (m *member) closingValue(target int, day int64) float64 {
	if m.stake == nil {
		m.stake = m.stakes(day)
	}
	after := m.state.cover[target]
	var value float64
	for i := range m.move.held.all() {
		if !after.has(i) {
			value += m.stake[i]
		}
	}
	return value - m.openingValue(target, day)
}

// days counts the days of the wait on which an exposure to advisory number i
// would weigh: those after the acceptance that covers today, if one does.
func (m *member) days(i int, day int64) float64 {
	until, accepted := m.accepted[i]
	if !accepted {
		return m.wait
	}
	return math.Max(0, m.wait-float64(until-day+1))
}

// stakes is, for each advisory the member is exposed to, what closing it saves:
// the same whichever release closes it.
func (m *member) stakes(day int64) []float64 {
	p := m.state
	stake := make([]float64, len(p.advisories))
	for i := range m.move.held.all() {
		// Accepted days come first and overdue ones last.
		days, late := m.days(i, day), 0.0
		if due, ok := m.fixBy[p.advisories[i].ID]; ok {
			late = math.Min(days, math.Max(0, float64(day-due)+m.wait-1))
		}
		stake[i] = p.weights[i] * (days + (overdueFactor-1)*late)
	}
	return stake
}

// openingValue is what the exposures the move would open add over the same days.
func (m *member) openingValue(target int, day int64) float64 {
	var value float64
	for i := range m.state.cover[target].all() {
		if !m.move.held.has(i) {
			value += m.state.weights[i] * m.days(i, day)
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
		_, accepted := m.accepted[i]
		if !accepted && p.cover[target].has(i) && day-a.PublishedDay <= pendingDays && slices.ContainsFunc(a.Ranges, unreleased) {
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
