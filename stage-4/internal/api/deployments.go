package api

import (
	"net/http"

	"exposure/internal/store"
)

type deploymentResponse struct {
	Deployment store.Deployment `json:"deployment"`
}

func findDeployment(state *store.State, id string) *apiError {
	if _, ok := state.DeploymentTeam(id); !ok {
		return errNotFound
	}
	return nil
}

// visible refuses a deployment that does not exist or, to a team, is another's.
func visible(state *store.State, caller store.Caller, id string) *apiError {
	team, ok := state.DeploymentTeam(id)
	if !ok || (caller.Role == store.Team && team != caller.Team) {
		return errNotFound
	}
	return nil
}

func readDeployment(state *store.State, caller store.Caller, r *http.Request, id string) (any, *apiError) {
	if refusal := visible(state, caller, id); refusal != nil {
		return nil, refusal
	}
	day, refusal := asOf(state, r.URL.Query())
	if refusal != nil {
		return nil, refusal
	}
	deployment, _ := state.Deployment(id, day)
	return deploymentResponse{deployment}, nil
}

// changeDeployment applies a change to a deployment and answers with its record.
func changeDeployment(tx *store.Tx, id string, change store.Change) (any, *apiError) {
	tx.Apply(change)
	deployment, _ := tx.State.Deployment(id, nil)
	return deploymentResponse{deployment}, nil
}

func (s *Server) scans() endpoint {
	return endpoint{
		allow:  store.Scanner,
		status: http.StatusOK,
		find:   findDeployment,
		// A scan may arrive late.
		earliest: (*store.State).EarliestScan,
		parse: func(value any, req request) (command, *apiError) {
			id := req.id
			var c check
			body := c.object(value, "day", "packages")
			day := body.day()
			scan := store.Scan{DeploymentID: id, Packages: []store.Package{}}
			listed := unique{c: &c, what: "a package"}
			var running []release
			for _, item := range body.list("packages") {
				entry := c.object(item, "ecosystem", "package", "version")
				pkg := entry.pkg()
				r := release{pkg, entry.version("version", pkg.Ecosystem)}
				listed.add(string(pkg.Ecosystem) + " " + pkg.Name)
				running = append(running, r)
				scan.Packages = append(scan.Packages, store.Package{
					Ecosystem: string(pkg.Ecosystem), Package: pkg.Name, Version: r.version.String(),
				})
			}
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				for _, r := range running {
					if _, _, ok := tx.State.Released(r.pkg, r.version); !ok {
						return nil, conflict("unknown_release", "that package and version are not released")
					}
				}
				return changeDeployment(tx, id, store.Change{Day: day, Scan: &scan})
			}}, c.problem
		},
	}
}

func (s *Server) amendments() endpoint {
	return endpoint{
		allow:  store.Ops,
		status: http.StatusOK,
		find:   findDeployment,
		parse: func(value any, req request) (command, *apiError) {
			id := req.id
			var c check
			body := c.object(value, "day", "criticality", "windows")
			day := body.day()
			amendment := store.Amendment{DeploymentID: id}
			if body.has("criticality") {
				level := criticality(body)
				amendment.Criticality = &level
			}
			if body.has("windows") {
				amendment.Windows = windows(body)
			}
			if !body.has("criticality") && !body.has("windows") {
				c.fail("name criticality, windows or both")
			}
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				return changeDeployment(tx, id, store.Change{Day: day, Amendment: &amendment})
			}}, c.problem
		},
	}
}
