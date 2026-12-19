package planner

import (
	"cmp"
	"slices"

	"exposure/internal/version"
)

// StartingPolicy is the starting policy of the specification (§14, with the
// changes of stage 2): the baseline our planner is measured against.
func StartingPolicy(in Input) []Upgrade {
	deployments := make(map[string]*Deployment, len(in.Deployments))
	for i := range in.Deployments {
		deployments[in.Deployments[i].ID] = &in.Deployments[i]
	}
	advisories := make(map[string]*Advisory, len(in.Advisories))
	for i := range in.Advisories {
		advisories[in.Advisories[i].ID] = &in.Advisories[i]
	}
	type candidate struct {
		weight int64
		d      *Deployment
		a      *Advisory
	}
	var candidates []candidate
	for _, e := range in.Exposures {
		d, a := deployments[e.DeploymentID], advisories[e.AdvisoryID]
		if d == nil || a == nil || !d.available(in.Day) {
			continue
		}
		if _, runs := d.Packages[e.Package]; !runs {
			continue
		}
		weight := d.Criticality * a.Severity
		if a.exploitedBy(in.Day) {
			weight *= exploitedFactor
		}
		if in.Day > e.FixBy {
			weight *= overdueFactor
		}
		candidates = append(candidates, candidate{weight, d, a})
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		return cmp.Or(
			cmp.Compare(b.weight, a.weight),
			cmp.Compare(a.d.ID, b.d.ID),
			cmp.Compare(a.a.ID, b.a.ID),
		)
	})

	releases := sortedReleases(in.Releases)
	closers := closerIndex{releases: releases, oldest: map[closerKey]int{}}
	upgrades := []Upgrade{}
	planned := map[pair]bool{}
	taken := map[slot]bool{}
	held := map[version.Package][]version.Version{} // versions holding a shared slot
	for _, c := range candidates {
		key := pair{c.d.ID, c.a.Package}
		if planned[key] {
			continue
		}
		running := c.d.Packages[c.a.Package]
		var target version.Version
		var found bool
		if int64(len(taken)) < in.Slots {
			// With a slot free every closing release fits, so the oldest does.
			target, found = closers.after(c.a, running)
		} else {
			// Without one, only a release that already holds a slot fits.
			for _, v := range held[c.a.Package] {
				if v.Compare(running) > 0 && !version.Inside(v, c.a.Ranges) && (!found || v.Compare(target) < 0) {
					target, found = v, true
				}
			}
		}
		if !found {
			continue
		}
		planned[key] = true
		if s := slotOf(c.d.ID, c.a.Package, target); !taken[s] {
			taken[s] = true
			if c.a.Package.Ecosystem != version.Plain {
				held[c.a.Package] = append(held[c.a.Package], target)
			}
		}
		upgrades = append(upgrades, Upgrade{c.d.ID, c.a.Package, target})
	}
	return upgrades
}

type closerKey struct {
	a       *Advisory
	running string
}

// closerIndex finds, once for each advisory and running version, the oldest
// release a plan may move to that closes the advisory's exposure.
type closerIndex struct {
	releases map[version.Package][]Release
	oldest   map[closerKey]int // index of that release, or the number of releases
}

func (c *closerIndex) after(a *Advisory, running version.Version) (version.Version, bool) {
	list := c.releases[a.Package]
	key := closerKey{a, running.Key()}
	i, ok := c.oldest[key]
	if !ok {
		for i = newerThan(list, running); i < len(list); i++ {
			if !list[i].Yanked && !version.Inside(list[i].Version, a.Ranges) {
				break
			}
		}
		c.oldest[key] = i
	}
	if i == len(list) {
		return version.Version{}, false
	}
	return list[i].Version, true
}

// pair names what a plan may upgrade at most once.
type pair struct {
	deploymentID string
	pkg          version.Package
}

// sortedReleases returns each package's releases, oldest first.
func sortedReleases(releases map[version.Package][]Release) map[version.Package][]Release {
	sorted := make(map[version.Package][]Release, len(releases))
	for pkg, list := range releases {
		list = slices.Clone(list)
		slices.SortFunc(list, func(a, b Release) int { return a.Version.Compare(b.Version) })
		sorted[pkg] = list
	}
	return sorted
}

// newerThan returns the index of the first of the sorted releases newer than v.
func newerThan(sorted []Release, v version.Version) int {
	i, found := slices.BinarySearchFunc(sorted, v, func(r Release, v version.Version) int {
		return r.Version.Compare(v)
	})
	if found {
		i++
	}
	return i
}
