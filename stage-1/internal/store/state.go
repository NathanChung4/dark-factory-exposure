package store

import "exposure/internal/version"

// State is everything the service knows.
type State struct {
	Day int64 // highest day accepted

	tokens      tokens
	deployments map[string]*deployment
	releases    map[string]map[version.Version]int64 // package to version to release day
}

type deployment struct {
	id          string
	team        string
	criticality int64
	windows     []int64
}

func newState(f Fleet) *State {
	s := &State{
		tokens:      newTokens(),
		deployments: make(map[string]*deployment, len(f.Deployments)),
		releases:    map[string]map[version.Version]int64{},
	}
	for _, team := range f.Teams {
		s.tokens.give(Caller{Role: Team, Team: team.TeamID}, team.Token)
	}
	for _, service := range []struct {
		role  Role
		token string
	}{{Feed, f.FeedToken}, {Scanner, f.ScannerToken}, {Ops, f.OpsToken}} {
		if service.token != "" {
			s.tokens.give(Caller{Role: service.role}, service.token)
		}
	}
	for _, d := range f.Deployments {
		s.deployments[d.DeploymentID] = &deployment{
			id:          d.DeploymentID,
			team:        d.TeamID,
			criticality: d.Criticality,
			windows:     d.Windows,
		}
	}
	return s
}
