package store

// Change is the effect of one accepted request. Exactly one field besides Day
// is set.
type Change struct {
	Day     int64        `json:"day"`
	Token   *TokenChange `json:"token,omitempty"`
	Release *Release     `json:"release,omitempty"`

	Advisory  *Publication `json:"advisory,omitempty"`
	Revision  *Revision    `json:"revision,omitempty"`
	Exploited string       `json:"exploited,omitempty"` // advisory flagged on Day,
	Since     *int64       `json:"since,omitempty"`     // as exploited since then
	Scan      *Scan        `json:"scan,omitempty"`
	Amendment *Amendment   `json:"amendment,omitempty"`
	Planned   bool         `json:"planned,omitempty"`  // Day has its plan
	Upgrades  []Upgrade    `json:"upgrades,omitempty"` // and these are its upgrades
	Yank      *Release     `json:"yank,omitempty"`
	Freeze    *Freeze      `json:"freeze,omitempty"`

	Acceptance *Acceptance `json:"acceptance,omitempty"`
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

// reach is the earliest day whose summary the change can alter: its own, or for
// a flag the day since which the advisory has been exploited.
func (c Change) reach() int64 {
	if c.Since != nil {
		return min(*c.Since, c.Day)
	}
	return c.Day
}

// apply carries out a change the request's checks have already allowed.
func (s *State) apply(c Change) {
	s.Day = max(s.Day, c.Day) // a late scan has an earlier day
	s.summaries.forget(c.reach())
	switch {
	case c.Token != nil:
		s.tokens.give(c.Token.caller(), c.Token.Token)
	case c.Release != nil:
		s.release(*c.Release)
	case c.Advisory != nil:
		s.publish(*c.Advisory)
	case c.Revision != nil:
		s.amendAdvisory(c.Day, *c.Revision)
	case c.Exploited != "":
		s.flag(c.Exploited, c.Day, c.Since)
	case c.Scan != nil:
		s.scan(c.Day, *c.Scan)
	case c.Amendment != nil:
		s.amend(*c.Amendment)
	case c.Planned:
		s.plan(c.Day, c.Upgrades)
	case c.Yank != nil:
		s.yank(*c.Yank)
	case c.Acceptance != nil:
		s.accept(*c.Acceptance)
	case c.Freeze != nil:
		d := s.deployments[c.Freeze.DeploymentID]
		d.freezes = append(d.freezes, freeze{c.Freeze.From, c.Freeze.Until})
	}
}

func (s *State) amend(a Amendment) {
	d := s.deployments[a.DeploymentID]
	if a.Criticality != nil {
		d.criticality = *a.Criticality
	}
	if a.Windows != nil {
		d.windows = a.Windows
	}
	d.history.changed(s.Day, d.criticality, d.windows)
}
