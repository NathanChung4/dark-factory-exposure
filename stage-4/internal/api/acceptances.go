package api

import (
	"net/http"

	"exposure/internal/store"
)

func (s *Server) acceptances() endpoint {
	return endpoint{
		allow:  store.Team | store.Ops,
		status: http.StatusCreated,
		parse: func(value any, req request) (command, *apiError) {
			var c check
			body := c.object(value, "deployment_id", "advisory_id", "until", "day")
			acceptance := store.Acceptance{
				DeploymentID: body.matching("deployment_id", identifier),
				AdvisoryID:   body.matching("advisory_id", identifier),
				From:         body.day(),
			}
			acceptance.Until = body.integer("until", acceptance.From, maxDay)
			return command{day: acceptance.From, run: func(tx *store.Tx) (any, *apiError) {
				// The deployment is named in the body, so it is looked up here.
				if refusal := visible(tx.State, req.caller, acceptance.DeploymentID); refusal != nil {
					return nil, refusal
				}
				if !tx.State.Exposed(acceptance.DeploymentID, acceptance.AdvisoryID) {
					return nil, conflict("not_exposed", "the deployment has no open exposure to that advisory")
				}
				tx.Apply(store.Change{Day: acceptance.From, Acceptance: &acceptance})
				return map[string]store.Acceptance{"acceptance": acceptance}, nil
			}}, c.problem
		},
	}
}
