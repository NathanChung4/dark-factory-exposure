package api

import (
	"net/http"

	"exposure/internal/store"
)

const maxSlots = 1000

func (s *Server) plans() endpoint {
	return endpoint{
		allow:  store.Ops,
		status: http.StatusCreated,
		parse: func(value any, _ request) (command, *apiError) {
			var c check
			body := c.object(value, "day", "slots")
			day, slots := body.day(), body.integer("slots", 0, maxSlots)
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				if tx.State.Planned(day) {
					return nil, conflict("already_planned", "that day already has a plan")
				}
				plan := store.Plan{Day: day, Slots: slots, Upgrades: []store.Upgrade{}}
				s.reads.planning.Store(true)
				defer s.reads.planning.Store(false)
				for _, u := range s.policy(tx.State.PlanInput(day, slots)) {
					plan.Upgrades = append(plan.Upgrades, store.Upgrade{
						DeploymentID: u.DeploymentID,
						Ecosystem:    string(u.Package.Ecosystem),
						Package:      u.Package.Name,
						Version:      u.Version.String(),
					})
				}
				tx.Apply(store.Change{Day: day, Planned: true, Upgrades: plan.Upgrades})
				return map[string]store.Plan{"plan": plan}, nil
			}}, c.problem
		},
	}
}
