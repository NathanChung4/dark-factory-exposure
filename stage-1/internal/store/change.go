package store

import "exposure/internal/version"

// Change is the effect of one accepted request. Exactly one field besides Day
// is set.
type Change struct {
	Day     int64        `json:"day"`
	Token   *TokenChange `json:"token,omitempty"`
	Release *Release     `json:"release,omitempty"`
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
