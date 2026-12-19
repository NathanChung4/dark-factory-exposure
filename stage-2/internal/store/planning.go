package store

import (
	"maps"
	"slices"

	"exposure/internal/planner"
	"exposure/internal/version"
)

// Planned reports whether the day already has its plan.
func (s *State) Planned(day int64) bool {
	_, ok := s.plans[day]
	return ok
}

// PlanInput gathers what a plan for the day is decided from. Lists are in a
// fixed order, so that equal states give equal plans.
func (s *State) PlanInput(day, slots int64) planner.Input {
	in := planner.Input{Day: day, Slots: slots, Releases: make(map[string][]planner.Release, len(s.releases))}
	for name, versions := range s.releases {
		list := make([]planner.Release, 0, len(versions))
		for _, v := range slices.SortedFunc(maps.Keys(versions), version.Version.Compare) {
			list = append(list, planner.Release{Version: v, Day: versions[v]})
		}
		in.Releases[name] = list
	}
	for _, id := range slices.Sorted(maps.Keys(s.advisories)) {
		a := s.advisories[id]
		in.Advisories = append(in.Advisories, planner.Advisory{
			ID:           id,
			Package:      a.doc.Package,
			Ranges:       a.ranges,
			Severity:     a.doc.Severity,
			Likelihood:   a.doc.Likelihood,
			PublishedDay: a.doc.PublishedDay,
			ExploitedDay: a.doc.ExploitedDay,
		})
	}
	for _, id := range s.deploymentIDs {
		d := s.deployments[id]
		in.Deployments = append(in.Deployments, planner.Deployment{
			ID:          id,
			Criticality: d.criticality,
			Windows:     d.windows,
			Packages:    d.packages,
		})
		for _, e := range d.exposures {
			in.Exposures = append(in.Exposures, planner.Exposure{
				DeploymentID: id,
				AdvisoryID:   e.Advisory,
				Package:      s.advisories[e.Advisory].doc.Package,
				OpenedDay:    e.Opened,
				FixBy:        e.FixBy,
			})
		}
	}
	return in
}
