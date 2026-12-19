package store

import "exposure/internal/version"

// released is one release of a package. Releases are told apart by what version
// they are, not by how it was written.
type released struct {
	version version.Version // as released
	day     int64
	yanked  *int64 // day of the yank
}

func (s *State) release(r Release) {
	id := packageID(r.Ecosystem, r.Package)
	v := mustParse(id.Ecosystem, r.Version)
	if s.releases[id] == nil {
		s.releases[id] = map[string]*released{}
	}
	s.releases[id][v.Key()] = &released{version: v, day: r.Day}
}

func (s *State) yank(r Release) {
	id := packageID(r.Ecosystem, r.Package)
	day := r.Day
	s.releases[id][mustParse(id.Ecosystem, r.Version).Key()].yanked = &day
}

// Released finds the release of a version, however either is written, and
// reports whether it has been yanked. The version returned is as released.
func (s *State) Released(id version.Package, v version.Version) (as version.Version, yanked, ok bool) {
	r, ok := s.releases[id][v.Key()]
	if !ok {
		return version.Version{}, false, false
	}
	return r.version, r.yanked != nil, true
}

// mustParse reads a version that was validated before it was stored.
func mustParse(ecosystem version.Ecosystem, text string) version.Version {
	v, err := version.Parse(ecosystem, text)
	if err != nil {
		panic("store: stored version is invalid: " + text)
	}
	return v
}
