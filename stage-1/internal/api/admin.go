package api

import (
	"log"
	"net/http"

	"exposure/internal/store"
)

// maxFleet bounds a reset body, far above the largest fleet of §2.
const maxFleet = 16 << 20

func (s *Server) reset(w http.ResponseWriter, r *http.Request, _ string) {
	data, refusal := readBody(w, r, maxFleet)
	var fleet store.Fleet
	if refusal == nil {
		fleet, refusal = parseFleet(data)
	}
	if refusal != nil {
		writeError(w, refusal)
		return
	}
	if err := s.store.Reset(fleet); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fail answers a fault of the service itself.
func fail(w http.ResponseWriter, err error) {
	log.Printf("api: %v", err)
	writeError(w, refuse(http.StatusInternalServerError, "internal", "internal error"))
}

// parseFleet validates a reset body.
func parseFleet(data []byte) (store.Fleet, *apiError) {
	value, err := parseJSON(data)
	if err != nil {
		return store.Fleet{}, invalid(err.Error())
	}
	var c check
	body := c.object(value, "teams", "deployments", "feed_token", "scanner_token", "ops_token")
	fleet := store.Fleet{
		Teams:        []store.TeamToken{},
		Deployments:  []store.FleetDeployment{},
		FeedToken:    body.text("feed_token"),
		ScannerToken: body.text("scanner_token"),
		OpsToken:     body.text("ops_token"),
	}
	tokens := unique{c: &c, what: "token"}
	tokens.add(fleet.FeedToken)
	tokens.add(fleet.ScannerToken)
	tokens.add(fleet.OpsToken)

	teams := unique{c: &c, what: "team_id"}
	for _, item := range body.list("teams") {
		entry := c.object(item, "team_id", "token")
		team := store.TeamToken{TeamID: entry.matching("team_id", identifier), Token: entry.text("token")}
		teams.add(team.TeamID)
		tokens.add(team.Token)
		fleet.Teams = append(fleet.Teams, team)
	}

	deployments := unique{c: &c, what: "deployment_id"}
	for _, item := range body.list("deployments") {
		entry := c.object(item, "deployment_id", "team_id", "criticality", "windows")
		d := store.FleetDeployment{
			DeploymentID: entry.matching("deployment_id", identifier),
			TeamID:       entry.matching("team_id", identifier),
			Criticality:  criticality(entry),
			Windows:      windows(entry),
		}
		deployments.add(d.DeploymentID)
		if !teams.seen[d.TeamID] {
			c.fail("team_id of a deployment must be a listed team")
		}
		fleet.Deployments = append(fleet.Deployments, d)
	}
	return fleet, c.problem
}

// unique refuses a repeated value.
type unique struct {
	c    *check
	what string
	seen map[string]bool
}

func (u *unique) add(value string) {
	if u.seen == nil {
		u.seen = map[string]bool{}
	}
	if u.seen[value] {
		u.c.fail(u.what + " must be unique")
	}
	u.seen[value] = true
}

func criticality(o object) int64 { return o.integer("criticality", 1, 5) }

// windows reads a non-empty list of distinct weekdays, keeping its order.
func windows(o object) []int64 {
	list := o.list("windows")
	if len(list) == 0 {
		o.check.fail("windows must not be empty")
	}
	var seen [7]bool
	days := make([]int64, 0, len(list))
	for _, item := range list {
		day := o.check.integer(item, "windows", 0, 6)
		if seen[day] {
			o.check.fail("windows must be distinct")
		}
		seen[day] = true
		days = append(days, day)
	}
	return days
}
