package planner

import (
	"math"
	"slices"
	"strings"

	"exposure/internal/version"
)

// Exploit flags arrive after publication, if at all. An advisory's likelihood is
// its chance of ever being flagged; the longer it goes unflagged, the smaller the
// remaining chance. The delay is estimated from the flags seen so far, starting
// from this prior.
const (
	priorFlagDelay  = 10.0 // days from publication to flag
	priorFlagWeight = 5.0  // flags the prior is worth
)

// flagDelay estimates the mean days from publication to an exploit flag.
func flagDelay(in *Input) float64 {
	sum, n := priorFlagDelay*priorFlagWeight, priorFlagWeight
	for i := range in.Advisories {
		a := &in.Advisories[i]
		if a.exploitedBy(in.Day) {
			sum += math.Max(1, float64(*a.ExploitedDay-a.PublishedDay))
			n++
		}
	}
	return sum / n
}

// expectedWeight is the advisory's weight per unit of criticality, counting the
// chance that it is flagged later.
func expectedWeight(a *Advisory, day int64, delay float64) float64 {
	severity := float64(a.Severity)
	if a.exploitedBy(day) {
		return severity * exploitedFactor
	}
	p := float64(a.Likelihood) / 1000
	still := p * math.Exp(-math.Max(0, float64(day-a.PublishedDay))/delay)
	if still > 0 {
		still /= 1 - p + still
	}
	return severity * (1 + (exploitedFactor-1)*still*flagCaution)
}

// packageState is what the planner knows about one package.
type packageState struct {
	releases   []version.Version // oldest first
	advisories []*Advisory       // by id
	weights    []float64         // expected weight of each advisory
	cover      []bitset          // per release, the advisories containing it
	risk       []float64         // per release, the summed weight of those
	moves      map[version.Version]move
}

// move is the best upgrade from one running version of a package.
type move struct {
	held   bitset // advisories containing the running version
	behind int    // releases newer than the running version
	risk   float64
	target int  // index of the chosen release, or -1 if none is worth taking
	closes bool // the target closes an exposure the running version has
}

func newCatalog(in *Input) map[string]*packageState {
	catalog := make(map[string]*packageState, len(in.Releases))
	for pkg, releases := range sortedReleases(in.Releases) {
		catalog[pkg] = &packageState{releases: releases, moves: map[version.Version]move{}}
	}
	advisories := make([]*Advisory, len(in.Advisories))
	for i := range in.Advisories {
		advisories[i] = &in.Advisories[i]
	}
	slices.SortFunc(advisories, func(a, b *Advisory) int { return strings.Compare(a.ID, b.ID) })
	delay := flagDelay(in)
	for _, a := range advisories {
		if p := catalog[a.Package]; p != nil {
			p.advisories = append(p.advisories, a)
			p.weights = append(p.weights, expectedWeight(a, in.Day, delay))
		}
	}
	for _, p := range catalog {
		p.index()
	}
	return catalog
}

// index works out which advisories contain each release, sweeping the releases
// once: every range covers one run of them.
func (p *packageState) index() {
	type edge struct{ advisory, step int }
	edges := make([][]edge, len(p.releases)+1)
	for i, a := range p.advisories {
		for _, r := range a.Ranges {
			from, to := 0, len(p.releases)
			if r.Introduced != nil {
				from, _ = slices.BinarySearchFunc(p.releases, *r.Introduced, version.Version.Compare)
			}
			if r.Fixed != nil {
				to, _ = slices.BinarySearchFunc(p.releases, *r.Fixed, version.Version.Compare)
			}
			if from < to {
				edges[from] = append(edges[from], edge{i, 1})
				edges[to] = append(edges[to], edge{i, -1})
			}
		}
	}
	current, ranges := newBitset(len(p.advisories)), make([]int, len(p.advisories))
	p.cover = make([]bitset, len(p.releases))
	p.risk = make([]float64, len(p.releases))
	for i := range p.releases {
		for _, e := range edges[i] {
			ranges[e.advisory] += e.step
		}
		for _, e := range edges[i] {
			if ranges[e.advisory] > 0 {
				current.add(e.advisory)
			} else {
				current.remove(e.advisory)
			}
		}
		p.cover[i] = slices.Clone(current)
		p.risk[i] = p.weigh(current)
	}
}

func (p *packageState) containing(v version.Version) bitset {
	set := newBitset(len(p.advisories))
	for i, a := range p.advisories {
		if version.Inside(v, a.Ranges) {
			set.add(i)
		}
	}
	return set
}

func (p *packageState) weigh(set bitset) float64 {
	var sum float64
	for i := range set.all() {
		sum += p.weights[i]
	}
	return sum
}

// from chooses the upgrade from the running version: among the newer releases
// that close an exposure, or among all newer releases if none does, the one with
// the least risk, and the newest of equals.
func (p *packageState) from(running version.Version) move {
	if m, ok := p.moves[running]; ok {
		return m
	}
	next := newerThan(p.releases, running)
	m := move{held: p.containing(running), behind: len(p.releases) - next, target: -1}
	m.risk = p.weigh(m.held)
	for i := next; i < len(p.releases); i++ {
		closes := m.held.exceeds(p.cover[i])
		better := m.target < 0 ||
			(closes && !m.closes) ||
			(closes == m.closes && p.risk[i] <= p.risk[m.target])
		if better {
			m.target, m.closes = i, closes
		}
	}
	if m.target >= 0 && !m.closes && p.risk[m.target] > m.risk {
		m.target = -1
	}
	p.moves[running] = m
	return m
}
