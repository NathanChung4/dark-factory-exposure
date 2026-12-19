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

// attemptDays is how long the upgrades of a plan are remembered.
const attemptDays = 28

// plan records that the day has its plan, and what the plan asked for.
func (s *State) plan(day int64, upgrades []Upgrade) {
	s.planned[day] = true
	// A new slice: a plan input may still be reading the old one.
	var kept []Attempt
	for _, a := range s.attempts {
		if a.Day >= day-attemptDays {
			kept = append(kept, a)
		}
	}
	for _, u := range upgrades {
		kept = append(kept, Attempt{day, u})
	}
	s.attempts = kept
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
		if a.doc.WithdrawnDay != nil {
			continue
		}
		in.Advisories = append(in.Advisories, planner.Advisory{
			ID:           id,
			Package:      a.pkg,
			Ranges:       a.terms[len(a.terms)-1].ranges,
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
			Team:        d.team,
			Criticality: d.criticality,
			Windows:     d.windows,
			Freezes:     freezes,
			Packages:    d.running,
			LastScan:    d.lastScan,
		})
		for _, e := range d.exposures {
			in.Exposures = append(in.Exposures, planner.Exposure{
				DeploymentID:  id,
				AdvisoryID:    e.Advisory,
				Package:       s.advisories[e.Advisory].pkg,
				OpenedDay:     e.Opened,
				FixBy:         e.Opened + fixDays(s.advisories[e.Advisory].doc.Severity),
				AcceptedUntil: s.AcceptedUntil(id, e.Advisory, day, day),
			})
		}
	}
	for _, a := range s.attempts {
		if a.Day >= day-attemptDays {
			pkg := packageID(a.Ecosystem, a.Package)
			in.Attempts = append(in.Attempts, planner.Attempt{
				Day: a.Day, DeploymentID: a.DeploymentID, Package: pkg, Version: mustParse(pkg.Ecosystem, a.Version),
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
