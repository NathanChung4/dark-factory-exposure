package store

import "sort"

// acceptances holds every acceptance made since the reset.
type acceptances struct {
	all []Acceptance // in the order made
	// byDeployment lists the acceptances of each deployment's advisories by
	// From, which is the order they are made in, since none may be dated before
	// the highest day. Each entry has the highest until up to it.
	byDeployment map[string]map[string][]reach
}

type reach struct{ from, until int64 }

func (a *acceptances) add(acceptance Acceptance) {
	a.all = append(a.all, acceptance)
	if a.byDeployment == nil {
		a.byDeployment = map[string]map[string][]reach{}
	}
	of := a.byDeployment[acceptance.DeploymentID]
	if of == nil {
		of = map[string][]reach{}
		a.byDeployment[acceptance.DeploymentID] = of
	}
	until := acceptance.Until
	if highest, ok := a.highest(acceptance.DeploymentID, acceptance.AdvisoryID); ok {
		until = max(until, highest)
	}
	of[acceptance.AdvisoryID] = append(of[acceptance.AdvisoryID], reach{acceptance.From, until})
}

// highest returns the highest until among all the acceptances of the deployment
// and advisory.
func (a *acceptances) highest(deploymentID, advisoryID string) (int64, bool) {
	list := a.byDeployment[deploymentID][advisoryID]
	if len(list) == 0 {
		return 0, false
	}
	return list[len(list)-1].until, true
}

// accept records an acceptance, and marks the exposure it is of.
func (s *State) accept(acceptance Acceptance) {
	s.acceptances.add(acceptance)
	d, ok := s.deployments[acceptance.DeploymentID]
	if !ok {
		return
	}
	if i, open := findExposure(d.exposures, acceptance.AdvisoryID); open {
		d.exposures[i] = s.exposureOf(d.id, d.exposures[i].of, d.exposures[i].Opened)
	}
}

// AcceptedUntil returns the highest until among the acceptances of the
// deployment and advisory that cover day, as known at the end of day known, or
// nil when none covers it. Every read of an exposure asks it.
func (s *State) AcceptedUntil(deploymentID, advisoryID string, day, known int64) *int64 {
	until, ok := covered(s.acceptances.byDeployment[deploymentID][advisoryID], day, known)
	if !ok {
		return nil
	}
	kept := until // only now worth a place on the heap
	return &kept
}

// covered is AcceptedUntil for the list of one deployment and advisory.
func covered(list []reach, day, known int64) (int64, bool) {
	// Those made from a later day do not cover day, and those of a day after
	// known had not been made.
	last := min(day, known)
	n := sort.Search(len(list), func(i int) bool { return list[i].from > last })
	if n == 0 || list[n-1].until < day {
		return 0, false
	}
	return list[n-1].until, true
}
