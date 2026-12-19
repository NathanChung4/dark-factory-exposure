package store

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"

	"exposure/internal/version"
)

// An export is one JSON document: a format name, a digest, the state and the
// remembered replies. The digest covers the canonical encoding of the state and
// replies, so a document survives being parsed and written again by a client,
// while one that was altered or made elsewhere does not import.
const format = "exposure-state-1"

// ErrDocument refuses a document this service did not produce.
var ErrDocument = errors.New("store: not a document this service exported")

type document struct {
	Format  string   `json:"format"`
	Digest  string   `json:"digest"`
	State   snapshot `json:"state"`
	Replies []Reply  `json:"replies"`
}

type snapshot struct {
	Day          int64                `json:"day"`
	Teams        []TeamToken          `json:"teams"`
	FeedToken    string               `json:"feed_token"`
	ScannerToken string               `json:"scanner_token"`
	OpsToken     string               `json:"ops_token"`
	HeldTokens   []string             `json:"held_tokens"`
	Deployments  []deploymentSnapshot `json:"deployments"`
	Releases     []releaseSnapshot    `json:"releases"`
	Advisories   []Advisory           `json:"advisories"`
	Plans        []Plan               `json:"plans"`
}

type deploymentSnapshot struct {
	Deployment
	Exposures []exposure `json:"exposures"`
	Freezes   []freeze   `json:"freezes,omitempty"`
}

type releaseSnapshot struct {
	Release
	YankedDay *int64 `json:"yanked_day,omitempty"`
}

// Export returns the document from which Import restores the store.
func (s *Store) Export() ([]byte, error) {
	// Only the copy needs the lock. Encoded replies are never changed once
	// added, so the slice as it stands now can be written out afterwards.
	s.mu.RLock()
	state, err := json.Marshal(s.state.snapshot())
	kept := s.replies.encoded
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}

	size := len(state) + 256
	for _, reply := range kept {
		size += len(reply) + 1
	}
	var out bytes.Buffer
	out.Grow(size)
	out.WriteString(`{"format":"` + format + `","digest":"` + digest(state, kept) + `","state":`)
	out.Write(state)
	out.WriteString(`,"replies":[`)
	for i, reply := range kept {
		if i > 0 {
			out.WriteByte(',')
		}
		out.Write(reply)
	}
	out.WriteString(`]}`)
	return out.Bytes(), nil
}

// Import replaces all state with the document's. Anything Export did not
// produce is ErrDocument and changes nothing.
func (s *Store) Import(data []byte) error {
	state, kept, err := decodeDocument(data)
	if err != nil {
		return err
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		return ErrDocument
	}
	entry, err := json.Marshal(record{Import: compact.Bytes()})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.journal.Replace([][]byte{entry}); err != nil {
		return err
	}
	s.state, s.replies = state, kept
	return nil
}

func digest(state []byte, kept [][]byte) string {
	hash := sha256.New()
	hash.Write(state)
	for _, reply := range kept {
		hash.Write([]byte{'\n'})
		hash.Write(reply)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func decodeDocument(data []byte) (*State, replies, error) {
	var doc document
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return nil, replies{}, ErrDocument
	}
	if _, err := decoder.Token(); err != io.EOF || doc.Format != format {
		return nil, replies{}, ErrDocument
	}
	state, err := json.Marshal(doc.State)
	if err != nil {
		return nil, replies{}, ErrDocument
	}
	var kept replies
	for _, reply := range doc.Replies {
		kept.add(reply)
	}
	if digest(state, kept.encoded) != doc.Digest {
		return nil, replies{}, ErrDocument
	}
	return doc.State.restore(), kept, nil
}

func (s *State) snapshot() snapshot {
	shot := snapshot{
		Day:          s.Day,
		Teams:        []TeamToken{},
		FeedToken:    s.tokens.current[Caller{Role: Feed}],
		ScannerToken: s.tokens.current[Caller{Role: Scanner}],
		OpsToken:     s.tokens.current[Caller{Role: Ops}],
		HeldTokens:   slices.Sorted(maps.Keys(s.tokens.held)),
		Deployments:  []deploymentSnapshot{},
		Releases:     []releaseSnapshot{},
		Advisories:   []Advisory{},
		Plans:        []Plan{},
	}
	for caller, token := range s.tokens.current {
		if caller.Role == Team {
			shot.Teams = append(shot.Teams, TeamToken{caller.Team, token})
		}
	}
	slices.SortFunc(shot.Teams, func(a, b TeamToken) int { return cmp.Compare(a.TeamID, b.TeamID) })
	for _, id := range s.deploymentIDs {
		d := s.deployments[id]
		shot.Deployments = append(shot.Deployments, deploymentSnapshot{d.document(), d.exposures, d.freezes})
	}
	for _, id := range sortedPackages(s.releases) {
		for _, r := range s.orderedReleases(id) {
			release := Release{string(id.Ecosystem), id.Name, r.version.String(), r.day}
			shot.Releases = append(shot.Releases, releaseSnapshot{release, r.yanked})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(s.advisories)) {
		shot.Advisories = append(shot.Advisories, s.advisories[id].doc)
	}
	for _, day := range slices.Sorted(maps.Keys(s.plans)) {
		shot.Plans = append(shot.Plans, s.plans[day])
	}
	return shot
}

// restore rebuilds the state of a snapshot the digest has vouched for.
func (shot snapshot) restore() *State {
	s := newState(Fleet{
		Teams:        shot.Teams,
		FeedToken:    shot.FeedToken,
		ScannerToken: shot.ScannerToken,
		OpsToken:     shot.OpsToken,
	})
	s.Day = shot.Day
	for _, token := range shot.HeldTokens {
		s.tokens.held[token] = true
	}
	for _, r := range shot.Releases {
		s.release(r.Release)
		if r.YankedDay != nil {
			yank := r.Release
			yank.Day = *r.YankedDay
			s.yank(yank)
		}
	}
	for _, a := range shot.Advisories {
		s.publish(a)
	}
	for _, d := range shot.Deployments {
		restored := &deployment{
			id:          d.DeploymentID,
			team:        d.TeamID,
			criticality: d.Criticality,
			windows:     d.Windows,
			packages:    make(map[version.Package]version.Version, len(d.Packages)),
			lastScan:    d.LastScanDay,
			exposures:   d.Exposures,
			freezes:     d.Freezes,
		}
		for _, p := range d.Packages {
			id := packageID(p.Ecosystem, p.Package)
			restored.packages[id] = mustParse(id.Ecosystem, p.Version)
		}
		s.deployments[restored.id] = restored
		s.deploymentIDs = append(s.deploymentIDs, restored.id)
	}
	for _, p := range shot.Plans {
		for i, u := range p.Upgrades {
			p.Upgrades[i].Ecosystem = string(packageID(u.Ecosystem, u.Package).Ecosystem)
		}
		s.plans[p.Day] = p
	}
	return s
}
