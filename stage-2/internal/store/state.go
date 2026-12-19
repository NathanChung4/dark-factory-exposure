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
	deploymentIDs []string                                 // sorted
	releases      map[version.Package]map[string]*released // by version key
	advisories    map[string]*advisory
	byPackage     map[version.Package][]*advisory
	planned       map[int64]bool // days that have their plan
}

type deployment struct {
	id          string
	team        string
	criticality int64
	windows     []int64
	packages    map[version.Package]version.Version // as last scanned
	lastScan    *int64
	exposures   []exposure // open ones, by advisory id
	freezes     []freeze
}

type freeze struct {
	From  int64 `json:"from"`
	Until int64 `json:"until"`
}

func newState(f Fleet) *State {
	s := &State{
		tokens:      newTokens(),
		deployments: make(map[string]*deployment, len(f.Deployments)),
		releases:    map[version.Package]map[string]*released{},
		advisories:  map[string]*advisory{},
		byPackage:   map[version.Package][]*advisory{},
		planned:     map[int64]bool{},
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
	for _, id := range sortedPackages(d.packages) {
		packages = append(packages, Package{string(id.Ecosystem), id.Name, d.packages[id].String()})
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

// sortedPackages returns the keys in ecosystem then name order.
func sortedPackages[V any](byPackage map[version.Package]V) []version.Package {
	return slices.SortedFunc(maps.Keys(byPackage), version.Package.Compare)
}
