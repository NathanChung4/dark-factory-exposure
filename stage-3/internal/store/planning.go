package store

import (
	"maps"
	"slices"

	"exposure/internal/planner"
	"exposure/internal/version"
)

// Planned reports whether the day already has its plan.
func (s *State) Planned(day int64) bool {
	return s.planned[day]
}

// PlanInput gathers what a plan for the day is decided from. Lists are in a
// fixed order, so that equal states give equal plans.
func (s *State) PlanInput(day, slots int64) planner.Input {
	in := planner.Input{Day: day, Slots: slots, Releases: make(map[version.Package][]planner.Release, len(s.releases))}
	for id := range s.releases {
		var list []planner.Release
		for _, r := range s.orderedReleases(id) {
			var requires []planner.Requirement
			for _, q := range r.requires {
				requires = append(requires, planner.Requirement{Package: q.pkg, Range: q.allowed})
			}
			list = append(list, planner.Release{Version: r.version, Day: r.day, Yanked: r.yanked != nil, Requires: requires})
		}
		in.Releases[id] = list
	}
	for _, id := range slices.Sorted(maps.Keys(s.advisories)) {
		a := s.advisories[id]
		in.Advisories = append(in.Advisories, planner.Advisory{
			ID:           id,
			Package:      a.pkg,
			Ranges:       a.ranges,
			Severity:     a.doc.Severity,
			Likelihood:   a.doc.Likelihood,
			PublishedDay: a.doc.PublishedDay,
			ExploitedDay: a.doc.ExploitedDay,
		})
	}
	for _, id := range s.deploymentIDs {
		d := s.deployments[id]
		var freezes []planner.Freeze
		for _, f := range d.freezes {
			freezes = append(freezes, planner.Freeze{From: f.From, Until: f.Until})
		}
		in.Deployments = append(in.Deployments, planner.Deployment{
			ID:          id,
			Criticality: d.criticality,
			Windows:     d.windows,
			Freezes:     freezes,
			Packages:    d.packages(),
		})
		for _, e := range d.exposures {
			in.Exposures = append(in.Exposures, planner.Exposure{
				DeploymentID: id,
				AdvisoryID:   e.Advisory,
				Package:      s.advisories[e.Advisory].pkg,
				OpenedDay:    e.Opened,
				FixBy:        e.FixBy,
			})
		}
	}
	return in
}

// orderedReleases returns a package's releases, oldest version first.
func (s *State) orderedReleases(id version.Package) []*released {
	return slices.SortedFunc(maps.Values(s.releases[id]), func(a, b *released) int {
		return a.version.Compare(b.version)
	})
}
