package planner

import (
	"cmp"
	"slices"

	"exposure/internal/version"
)

// StartingPolicy is the policy of specification §14: the baseline our planner is
// measured against.
func StartingPolicy(in Input) []Upgrade {
	deployments := make(map[string]*Deployment, len(in.Deployments))
	for i := range in.Deployments {
		deployments[in.Deployments[i].ID] = &in.Deployments[i]
	}
	advisories := make(map[string]*Advisory, len(in.Advisories))
	for i := range in.Advisories {
		advisories[in.Advisories[i].ID] = &in.Advisories[i]
	}
	releases := sortedReleases(in.Releases)

	type candidate struct {
		weight                 int64
		deploymentID, advisory string
		upgrade                Upgrade
	}
	var candidates []candidate
	for _, e := range in.Exposures {
		d, a := deployments[e.DeploymentID], advisories[e.AdvisoryID]
		if d == nil || a == nil || !d.open(in.Day) {
			continue
		}
		running, ok := d.Packages[e.Package]
		if !ok {
			continue
		}
		target, ok := oldestOutside(releases[e.Package], running, a.Ranges)
		if !ok {
			continue
		}
		weight := d.Criticality * a.Severity
		if a.exploitedBy(in.Day) {
			weight *= exploitedFactor
		}
		if in.Day > e.FixBy {
			weight *= overdueFactor
		}
		candidates = append(candidates, candidate{weight, d.ID, a.ID, Upgrade{d.ID, e.Package, target}})
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		return cmp.Or(
			cmp.Compare(b.weight, a.weight),
			cmp.Compare(a.deploymentID, b.deploymentID),
			cmp.Compare(a.advisory, b.advisory),
		)
	})

	upgrades := []Upgrade{}
	planned := map[pair]bool{}
	for _, c := range candidates {
		if int64(len(upgrades)) >= in.Slots {
			break
		}
		key := pair{c.deploymentID, c.upgrade.Package}
		if !planned[key] {
			planned[key] = true
			upgrades = append(upgrades, c.upgrade)
		}
	}
	return upgrades
}

// pair names what a plan may upgrade at most once.
type pair struct{ deploymentID, pkg string }

// sortedReleases returns each package's released versions, oldest first.
func sortedReleases(releases map[string][]Release) map[string][]version.Version {
	sorted := make(map[string][]version.Version, len(releases))
	for pkg, list := range releases {
		versions := make([]version.Version, len(list))
		for i, r := range list {
			versions[i] = r.Version
		}
		slices.SortFunc(versions, version.Version.Compare)
		sorted[pkg] = versions
	}
	return sorted
}

// newerThan returns the index of the first of the sorted versions newer than v.
func newerThan(sorted []version.Version, v version.Version) int {
	i, found := slices.BinarySearchFunc(sorted, v, version.Version.Compare)
	if found {
		i++
	}
	return i
}

func oldestOutside(sorted []version.Version, running version.Version, ranges []version.Range) (version.Version, bool) {
	for _, v := range sorted[newerThan(sorted, running):] {
		if !version.Inside(v, ranges) {
			return v, true
		}
	}
	return version.Version{}, false
}
