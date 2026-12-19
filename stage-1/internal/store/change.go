package store

import "exposure/internal/version"

// Change is the effect of one accepted request. Exactly one field besides Day
// is set.
type Change struct {
	Day     int64        `json:"day"`
	Token   *TokenChange `json:"token,omitempty"`
	Release *Release     `json:"release,omitempty"`

	Advisory  *Advisory  `json:"advisory,omitempty"`
	Exploited string     `json:"exploited,omitempty"` // advisory flagged on Day
	Scan      *Scan      `json:"scan,omitempty"`
	Amendment *Amendment `json:"amendment,omitempty"`
	Plan      *Plan      `json:"plan,omitempty"` // as decided, never recomputed
}

// Scan reports everything a deployment runs.
type Scan struct {
	DeploymentID string    `json:"deployment_id"`
	Packages     []Package `json:"packages"`
}

// Amendment changes a deployment. Nil fields are left as they are.
type Amendment struct {
	DeploymentID string  `json:"deployment_id"`
	Criticality  *int64  `json:"criticality,omitempty"`
	Windows      []int64 `json:"windows,omitempty"`
}

// TokenChange gives a caller a new token. Role is "feed" or "scanner", or empty
// when TeamID names a team.
type TokenChange struct {
	Role   string `json:"role,omitempty"`
	TeamID string `json:"team_id,omitempty"`
	Token  string `json:"token"`
}

func (c TokenChange) caller() Caller {
	switch c.Role {
	case "feed":
		return Caller{Role: Feed}
	case "scanner":
		return Caller{Role: Scanner}
	default:
		return Caller{Role: Team, Team: c.TeamID}
	}
}

// apply carries out a change the request's checks have already allowed.
func (s *State) apply(c Change) {
	s.Day = c.Day
	switch {
	case c.Token != nil:
		s.tokens.give(c.Token.caller(), c.Token.Token)
	case c.Release != nil:
		s.release(*c.Release)
	case c.Advisory != nil:
		s.publish(*c.Advisory)
	case c.Exploited != "":
		day := c.Day
		s.advisories[c.Exploited].doc.ExploitedDay = &day
	case c.Scan != nil:
		s.scan(*c.Scan)
	case c.Amendment != nil:
		s.amend(*c.Amendment)
	case c.Plan != nil:
		s.plans[c.Plan.Day] = *c.Plan
	}
}

func (s *State) release(r Release) {
	v := mustParse(r.Version)
	if s.releases[r.Package] == nil {
		s.releases[r.Package] = map[version.Version]int64{}
	}
	s.releases[r.Package][v] = r.Day
}

// Released reports whether the package has released the version.
func (s *State) Released(name string, v version.Version) bool {
	_, ok := s.releases[name][v]
	return ok
}

// mustParse reads a version that was validated before it was stored.
func mustParse(text string) version.Version {
	v, err := version.Parse(text)
	if err != nil {
		panic("store: stored version is invalid: " + text)
	}
	return v
}

func (s *State) amend(a Amendment) {
	d := s.deployments[a.DeploymentID]
	if a.Criticality != nil {
		d.criticality = *a.Criticality
	}
	if a.Windows != nil {
		d.windows = a.Windows
	}
}
