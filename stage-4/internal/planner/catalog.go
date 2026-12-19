package planner

import (
	"fmt"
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
				if i, out := p.release(*r.Fixed); out && p.releases[i].Day > a.PublishedDay {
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
	num        int               // the package's place among those with releases
	releases   []Release         // oldest first
	advisories []*Advisory       // by id
	weights    []float64         // expected weight of each advisory
	cover      []bitset          // per release, the advisories containing it
	risk       []float64         // per release, the summed weight of those
	needs      [][]need          // per release, what it asks of other packages
	kinds      []kind            // per release, what tells it apart to a requirement
	requires   []version.Package // that some release requires
	moves      map[string]*move
}

// need is one requirement of a release, with the releases of the required
// package that meet it: those from lo up to hi.
type need struct {
	pkg    version.Package
	id     int // the package's place among those required, the same for all releases
	rng    version.Range
	lo, hi int
}

// kind is equal for two releases of a package that meet the same requirements
// and ask for the same.
type kind struct{ segment, asks int }

// move is what there is to choose from at one running version of a package.
type move struct {
	held bitset // advisories containing the running version
	risk float64
	next int // index of the first newer release
}

func newCatalog(in *Input) (map[version.Package]*packageState, map[version.Package]int) {
	catalog := make(map[version.Package]*packageState, len(in.Releases))
	for pkg, releases := range sortedReleases(in.Releases) {
		catalog[pkg] = &packageState{num: len(catalog), releases: releases, moves: map[string]*move{}}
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
	return catalog, link(catalog)
}

// link places every requirement among the releases of the package it names, and
// numbers the packages that are required.
func link(catalog map[version.Package]*packageState) map[version.Package]int {
	required := map[version.Package]int{}
	bounds := map[version.Package][]int{} // where some requirement starts or ends
	for _, p := range catalog {
		p.needs = make([][]need, len(p.releases))
		for i, r := range p.releases {
			for _, asked := range r.Requires {
				id, named := required[asked.Package]
				if !named {
					id = len(required)
					required[asked.Package] = id
				}
				n := need{pkg: asked.Package, id: id, rng: asked.Range}
				if on := catalog[asked.Package]; on != nil {
					n.lo, n.hi = on.between(asked.Range)
					bounds[asked.Package] = append(bounds[asked.Package], n.lo, n.hi)
				}
				p.needs[i] = append(p.needs[i], n)
				if !slices.Contains(p.requires, n.pkg) {
					p.requires = append(p.requires, n.pkg)
				}
			}
		}
	}
	for pkg, p := range catalog {
		marks := bounds[pkg]
		slices.Sort(marks)
		asks := map[string]int{}
		p.kinds = make([]kind, len(p.releases))
		for i := range p.releases {
			var text strings.Builder
			for _, n := range p.needs[i] {
				fmt.Fprintf(&text, "%s %s %d %d;", n.pkg.Ecosystem, n.pkg.Name, n.lo, n.hi)
			}
			id, ok := asks[text.String()]
			if !ok {
				id = len(asks)
				asks[text.String()] = id
			}
			segment, _ := slices.BinarySearch(marks, i+1)
			p.kinds[i] = kind{segment, id}
		}
	}
	return required
}

// between returns the run of releases inside the range.
func (p *packageState) between(r version.Range) (lo, hi int) {
	hi = len(p.releases)
	if r.Introduced != nil {
		lo = p.position(*r.Introduced)
	}
	if r.Fixed != nil {
		hi = p.position(*r.Fixed)
	}
	return lo, max(lo, hi)
}

// position returns where v is, or would be, among the releases.
func (p *packageState) position(v version.Version) int {
	i, _ := slices.BinarySearchFunc(p.releases, v, func(r Release, v version.Version) int {
		return r.Version.Compare(v)
	})
	return i
}

// release returns the place of version v, and whether it has been released.
func (p *packageState) release(v version.Version) (int, bool) {
	i := p.position(v)
	return i, i < len(p.releases) && p.releases[i].Version.Compare(v) == 0
}

// index works out which advisories contain each release, sweeping the releases
// once: every range covers one run of them.
func (p *packageState) index() {
	type edge struct{ advisory, step int }
	edges := make([][]edge, len(p.releases)+1)
	for i, a := range p.advisories {
		for _, r := range a.Ranges {
			if from, to := p.between(r); from < to {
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

// number returns the advisory's place among the package's, which are by id.
func (p *packageState) number(id string) (int, bool) {
	return slices.BinarySearchFunc(p.advisories, id, func(a *Advisory, id string) int { return strings.Compare(a.ID, id) })
}

// without returns the set less the advisories named.
func (p *packageState) without(set bitset, ids []string) bitset {
	if len(ids) == 0 {
		return set
	}
	set = slices.Clone(set)
	for _, id := range ids {
		if i, known := p.number(id); known {
			set.remove(i)
		}
	}
	return set
}

// byNumber keys by the advisories' numbers what is keyed by their ids.
func (p *packageState) byNumber(days map[string]int64) map[int]int64 {
	if len(days) == 0 {
		return nil
	}
	numbered := make(map[int]int64, len(days))
	for id, day := range days {
		if i, known := p.number(id); known {
			numbered[i] = day
		}
	}
	return numbered
}

// from describes the running version.
func (p *packageState) from(running version.Version) *move {
	if m, ok := p.moves[running.Key()]; ok {
		return m
	}
	m := &move{held: p.containing(running), next: newerThan(p.releases, running)}
	m.risk = p.weigh(m.held)
	p.moves[running.Key()] = m
	return m
}
