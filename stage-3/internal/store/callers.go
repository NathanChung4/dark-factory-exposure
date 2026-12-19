package store

// Role is what a token allows its holder to do.
type Role uint8

// The roles of the specification (§5). Values combine to describe who may call.
const (
	Feed Role = 1 << iota
	Scanner
	Ops
	Team
)

// Caller is who holds a token. It outlives the token.
type Caller struct {
	Role Role
	Team string // set for the Team role only
}

// String names the caller, uniquely among all callers.
func (c Caller) String() string {
	switch c.Role {
	case Feed:
		return "feed"
	case Scanner:
		return "scanner"
	case Ops:
		return "ops"
	default:
		return "team:" + c.Team
	}
}

type tokens struct {
	holders map[string]Caller // current token to its caller
	current map[Caller]string
	held    map[string]bool // every token ever held
}

func newTokens() tokens {
	return tokens{holders: map[string]Caller{}, current: map[Caller]string{}, held: map[string]bool{}}
}

func (t *tokens) give(caller Caller, token string) {
	if old, ok := t.current[caller]; ok {
		delete(t.holders, old)
	}
	t.current[caller] = token
	t.holders[token] = caller
	t.held[token] = true
}

// Authenticate returns the caller who holds token now.
func (s *State) Authenticate(token string) (Caller, bool) {
	caller, ok := s.tokens.holders[token]
	return caller, ok
}

// TokenHeld reports whether any caller holds or has held token.
func (s *State) TokenHeld(token string) bool { return s.tokens.held[token] }

// HasTeam reports whether the fleet has the team.
func (s *State) HasTeam(id string) bool {
	_, ok := s.tokens.current[Caller{Role: Team, Team: id}]
	return ok
}
