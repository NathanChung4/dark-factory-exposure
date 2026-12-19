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

// A fix announced with an advisory is released some days later. How long that
// takes is estimated from the fixes seen so far, starting from this prior.
const (
	priorFixDelay  = 2.0 // days from advisory to release of its fix
	priorFixWeight = 3.0 // fixes the prior is worth
)

// pendingDays is how long after an advisory its announced fix is still worth
// waiting for: twice the mean delay of the fixes released after their advisory.
func pendingDays(catalog map[version.Package]*packageState) int64 {
	sum, n := priorFixDelay*priorFixWeight, priorFixWeight
	for _, p := range catalog {
		for _, a := range p.advisories {
			for _, r := range a.Ranges {
				if r.Fixed == nil {
					continue
				}
				i := p.position(*r.Fixed)
				if i < len(p.releases) && p.releases[i].Version.Compare(*r.Fixed) == 0 && p.releases[i].Day > a.PublishedDay {
					sum += float64(p.releases[i].Day - a.PublishedDay)
					n++
				}
			}
		}
	}
	return int64(math.Ceil(2 * sum / n))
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
	releases   []Release   // oldest first
	advisories []*Advisory // by id
	weights    []float64   // expected weight of each advisory
	cover      []bitset    // per release, the advisories containing it
	risk       []float64   // per release, the summed weight of those
	moves      map[string]*move
}

// move is what there is to choose from at one running version of a package.
type move struct {
	held   bitset // advisories containing the running version
	risk   float64
	next   int  // index of the first newer release
	best   int  // the release to prefer on its own, or -1 if none is worth taking
	closes bool // best closes an exposure the running version has
}

func newCatalog(in *Input) map[version.Package]*packageState {
	catalog := make(map[version.Package]*packageState, len(in.Releases))
	for pkg, releases := range sortedReleases(in.Releases) {
		catalog[pkg] = &packageState{releases: releases, moves: map[string]*move{}}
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

// position returns where v is, or would be, among the releases.
func (p *packageState) position(v version.Version) int {
	i, _ := slices.BinarySearchFunc(p.releases, v, func(r Release, v version.Version) int {
		return r.Version.Compare(v)
	})
	return i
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
				from = p.position(*r.Introduced)
			}
			if r.Fixed != nil {
				to = p.position(*r.Fixed)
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

// from describes the running version. Its best release is, among the newer ones
// a plan may move to that close an exposure, or among all of those if none does,
// the one with the least risk, and the newest of equals.
func (p *packageState) from(running version.Version) *move {
	if m, ok := p.moves[running.Key()]; ok {
		return m
	}
	m := &move{held: p.containing(running), next: newerThan(p.releases, running), best: -1}
	m.risk = p.weigh(m.held)
	for i := m.next; i < len(p.releases); i++ {
		if p.releases[i].Yanked {
			continue
		}
		closes := m.held.exceeds(p.cover[i])
		better := m.best < 0 ||
			(closes && !m.closes) ||
			(closes == m.closes && p.risk[i] <= p.risk[m.best])
		if better {
			m.best, m.closes = i, closes
		}
	}
	if m.best >= 0 && !m.closes && p.risk[m.best] > m.risk {
		m.best = -1
	}
	p.moves[running.Key()] = m
	return m
}
