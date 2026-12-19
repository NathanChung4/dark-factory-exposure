package planner

import (
	"cmp"
	"math"
	"slices"
)

// Tuning values, chosen by measuring whole quarters (see tools/).
var (
	// flagCaution scales the chance of a later exploit flag.
	flagCaution = 1.0
	// queueDays is added to the wait for the next window: a deployment passed
	// over today may be passed over again.
	queueDays = 2.0
	// ahead scales the value of an upgrade that closes nothing today but moves
	// off versions a later advisory is likely to contain.
	ahead = 700.0
	// behindHalf is how many releases behind the newest make a future advisory
	// half as likely to matter as it can.
	behindHalf = 2.0
)

// Priors for how often advisories arrive for a package.
const (
	priorAdvisories = 0.5
	priorDays       = 30.0
)

type candidate struct {
	value   float64
	upgrade Upgrade
}

// Plan upgrades what would lose the most by waiting. An upgrade is worth the
// weight it removes for as long as the deployment would otherwise wait for
// another chance; spare slots move deployments off old releases.
func Plan(in Input) []Upgrade {
	upgrades := []Upgrade{}
	if in.Slots <= 0 {
		return upgrades
	}
	catalog := newCatalog(&in)
	fixBy := make(map[pair]map[string]int64, len(in.Exposures))
	for _, e := range in.Exposures {
		key := pair{e.DeploymentID, e.Package}
		if fixBy[key] == nil {
			fixBy[key] = map[string]int64{}
		}
		fixBy[key][e.AdvisoryID] = e.FixBy
	}

	var candidates []candidate
	for i := range in.Deployments {
		d := &in.Deployments[i]
		if !d.open(in.Day) {
			continue
		}
		wait := float64(d.nextWindow(in.Day)-in.Day) + queueDays
		for pkg, running := range d.Packages {
			p := catalog[pkg]
			if p == nil {
				continue
			}
			m := p.from(running)
			if m.target < 0 {
				continue
			}
			var value float64
			if m.closes {
				value = p.closingValue(&m, fixBy[pair{d.ID, pkg}], in.Day, wait)
			}
			value += p.aheadValue(&m, in.Day)
			value *= float64(d.Criticality)
			candidates = append(candidates, candidate{value, Upgrade{d.ID, pkg, p.releases[m.target]}})
		}
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		return cmp.Or(
			cmp.Compare(b.value, a.value),
			cmp.Compare(a.upgrade.DeploymentID, b.upgrade.DeploymentID),
			cmp.Compare(a.upgrade.Package, b.upgrade.Package),
		)
	})
	for _, c := range candidates[:min(int64(len(candidates)), in.Slots)] {
		upgrades = append(upgrades, c.upgrade)
	}
	return upgrades
}

// nextWindow returns the first day after day that the deployment's windows include.
func (d *Deployment) nextWindow(day int64) int64 {
	next := day + 1
	for range 6 {
		if d.open(next) {
			break
		}
		next++
	}
	return next
}

// closingValue is the weight per unit of criticality that the move saves over
// the days it would otherwise wait, counting the days past a fix-by day.
func (p *packageState) closingValue(m *move, fixBy map[string]int64, day int64, wait float64) float64 {
	after := p.cover[m.target]
	var value float64
	for i := range m.held.all() {
		if after.has(i) {
			continue
		}
		late := 0.0
		if due, ok := fixBy[p.advisories[i].ID]; ok {
			late = math.Min(wait, math.Max(0, float64(day-due)+wait-1))
		}
		value += p.weights[i] * (wait + (overdueFactor-1)*late)
	}
	for i := range after.all() {
		if !m.held.has(i) {
			value -= p.weights[i] * wait
		}
	}
	return value
}

// aheadValue estimates the weight per unit of criticality that advisories yet to
// come would add to the running version but not to the target: the further behind
// the newest release a version is, the likelier a new advisory contains it.
func (p *packageState) aheadValue(m *move, day int64) float64 {
	rate := (float64(len(p.advisories)) + priorAdvisories) / (float64(day) + priorDays)
	exposed := func(behind int) float64 {
		return float64(behind) / (float64(behind) + behindHalf)
	}
	return ahead * rate * (exposed(m.behind) - exposed(len(p.releases)-1-m.target))
}
