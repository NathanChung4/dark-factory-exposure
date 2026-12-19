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

	since    int64 // the first day the past can be read for
	installs installs
	past     *pastCache
}

type deployment struct {
	id          string
	team        string
	criticality int64
	windows     []int64
	installed   *install // as last scanned; nil before the first scan
	lastScan    *int64
	exposures   []exposure // open ones, by advisory id
	freezes     []freeze
	history     history
}

// packages returns what the deployment runs, which callers must not change.
func (d *deployment) packages() map[version.Package]version.Version {
	if d.installed == nil {
		return nil
	}
	return d.installed.packages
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
		installs:    newInstalls(),
		past:        &pastCache{},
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
		s.deployments[d.DeploymentID].history.changed(0, d.Criticality, d.Windows)
	}
	s.deploymentIDs = slices.Sorted(maps.Keys(s.deployments))
	return s
}

// DeploymentTeam returns the team that owns a deployment.
func (s *State) DeploymentTeam(id string) (string, bool) {
	d, ok := s.deployments[id]
	if !ok {
		return "", false
	}
	return d.team, true
}

// sortedPackages returns the keys in ecosystem then name order.
func sortedPackages[V any](byPackage map[version.Package]V) []version.Package {
	return slices.SortedFunc(maps.Keys(byPackage), version.Package.Compare)
}
