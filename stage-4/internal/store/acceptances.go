package store

import "sort"

// acceptances holds every acceptance made since the reset.
type acceptances struct {
	all []Acceptance // in the order made
	// byExposure lists the acceptances of each deployment and advisory by From,
	// which is the order they are made in, since none may be dated before the
	// highest day. Each entry has the highest until up to it.
	byExposure map[exposureKey][]reach
}

type exposureKey struct{ deployment, advisory string }

type reach struct{ from, until int64 }

func (a *acceptances) add(acceptance Acceptance) {
	a.all = append(a.all, acceptance)
	if a.byExposure == nil {
		a.byExposure = map[exposureKey][]reach{}
	}
	key := exposureKey{acceptance.DeploymentID, acceptance.AdvisoryID}
	list, until := a.byExposure[key], acceptance.Until
	if len(list) > 0 {
		until = max(until, list[len(list)-1].until)
	}
	a.byExposure[key] = append(list, reach{acceptance.From, until})
}

// AcceptedUntil returns the highest until among the acceptances of the
// deployment and advisory that cover day, as known at the end of day known, or
// nil when none covers it. Every read of an exposure asks it.
func (s *State) AcceptedUntil(deploymentID, advisoryID string, day, known int64) *int64 {
	list := s.acceptances.byExposure[exposureKey{deploymentID, advisoryID}]
	// Those made from a later day do not cover day, and those of a day after
	// known had not been made.
	last := min(day, known)
	n := sort.Search(len(list), func(i int) bool { return list[i].from > last })
	if n == 0 || list[n-1].until < day {
		return nil
	}
	until := list[n-1].until
	return &until
}
