package store

// acceptances holds every acceptance made since the reset, in the order made.
type acceptances struct {
	all []Acceptance
}

func (a *acceptances) add(acceptance Acceptance) {
	a.all = append(a.all, acceptance)
}

// AcceptedUntil returns the highest until among the acceptances of the
// deployment and advisory that cover day, as known at the end of day known, or
// nil when none covers it. Every read of an exposure asks it.
func (s *State) AcceptedUntil(deploymentID, advisoryID string, day, known int64) *int64 {
	return nil
}
