package store

import (
	"maps"
	"slices"

	"exposure/internal/version"
)

// State is everything the service knows.
type State struct {
	Day int64 // highest day accepted

	tokens        tokens
	deployments   map[string]*deployment
	deploymentIDs []string                             // sorted
	releases      map[string]map[version.Version]int64 // package to version to release day
	advisories    map[string]*advisory
	byPackage     map[string][]*advisory
	plans         map[int64]Plan // by day
}

type deployment struct {
	id          string
	team        string
	criticality int64
	windows     []int64
	packages    map[string]version.Version // as last scanned
	lastScan    *int64
	exposures   []exposure // open ones, by advisory id
}

func newState(f Fleet) *State {
	s := &State{
		tokens:      newTokens(),
		deployments: make(map[string]*deployment, len(f.Deployments)),
		releases:    map[string]map[version.Version]int64{},
		advisories:  map[string]*advisory{},
		byPackage:   map[string][]*advisory{},
		plans:       map[int64]Plan{},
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
	s.deploymentIDs = slices.Sorted(maps.Keys(s.deployments))
	return s
}

// Deployment returns the record of a deployment.
func (s *State) Deployment(id string) (Deployment, bool) {
	d, ok := s.deployments[id]
	if !ok {
		return Deployment{}, false
	}
	return d.document(), true
}

// DeploymentTeam returns the team that owns a deployment.
func (s *State) DeploymentTeam(id string) (string, bool) {
	d, ok := s.deployments[id]
	if !ok {
		return "", false
	}
	return d.team, true
}

func (d *deployment) document() Deployment {
	packages := make([]Package, 0, len(d.packages))
	for _, name := range slices.Sorted(maps.Keys(d.packages)) {
		packages = append(packages, Package{name, d.packages[name].String()})
	}
	return Deployment{
		DeploymentID: d.id,
		TeamID:       d.team,
		Criticality:  d.criticality,
		Windows:      d.windows,
		Packages:     packages,
		LastScanDay:  d.lastScan,
	}
}
