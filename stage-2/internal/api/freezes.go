package api

import (
	"net/http"

	"exposure/internal/store"
)

func (s *Server) freezes() endpoint {
	return endpoint{
		allow:  store.Team | store.Ops,
		status: http.StatusCreated,
		parse: func(value any, req request) (command, *apiError) {
			var c check
			body := c.object(value, "deployment_id", "from", "until", "day")
			freeze := store.Freeze{DeploymentID: body.matching("deployment_id", identifier), Day: body.day()}
			freeze.From = body.integer("from", freeze.Day, maxDay)
			freeze.Until = body.integer("until", freeze.From, maxDay)
			return command{day: freeze.Day, run: func(tx *store.Tx) (any, *apiError) {
				// The deployment is named in the body, so it is looked up here.
				if refusal := visible(tx.State, req.caller, freeze.DeploymentID); refusal != nil {
					return nil, refusal
				}
				tx.Apply(store.Change{Day: freeze.Day, Freeze: &freeze})
				return map[string]store.Freeze{"freeze": freeze}, nil
			}}, c.problem
		},
	}
}
