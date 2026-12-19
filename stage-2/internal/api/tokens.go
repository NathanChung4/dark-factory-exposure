package api

import (
	"net/http"

	"exposure/internal/store"
)

type givenToken struct {
	Role   string `json:"role,omitempty"`
	TeamID string `json:"team_id,omitempty"`
	Day    int64  `json:"day"`
}

func (s *Server) tokens() endpoint {
	return endpoint{
		allow:  store.Ops,
		status: http.StatusOK,
		parse: func(value any, _ request) (command, *apiError) {
			var c check
			body := c.object(value, "role", "team_id", "token", "day")
			change := store.TokenChange{Token: body.text("token")}
			switch {
			case body.has("role") == body.has("team_id"):
				c.fail("name exactly one of role and team_id")
			case body.has("role"):
				change.Role = body.text("role")
				if change.Role != "feed" && change.Role != "scanner" {
					c.fail("role must be feed or scanner")
				}
			default:
				change.TeamID = body.matching("team_id", identifier)
			}
			day := body.day()
			return command{day: day, run: func(tx *store.Tx) (any, *apiError) {
				if change.TeamID != "" && !tx.State.HasTeam(change.TeamID) {
					return nil, errNotFound
				}
				if tx.State.TokenHeld(change.Token) {
					return nil, conflict("token_taken", "the token is or has been held")
				}
				tx.Apply(store.Change{Day: day, Token: &change})
				return map[string]givenToken{"token": {change.Role, change.TeamID, day}}, nil
			}}, c.problem
		},
	}
}
