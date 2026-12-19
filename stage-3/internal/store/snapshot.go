package store

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"exposure/internal/version"
)

// An export is one JSON document: a format name, a digest, the state and the
// remembered replies, which travel packed in blocks. The digest covers the
// canonical encoding of the state and the blocks. An import takes a document
// that says, member for member, what the service would write and whose digest
// holds: it survives being parsed and written again by a client, while one that
// was altered or made elsewhere does not import.
const (
	format = "exposure-state-2"
	// stageOneFormat is what stage 1 exported: the same state, with each reply
	// written out as an object.
	stageOneFormat = "exposure-state-1"
)

// ErrDocument refuses a document this service did not produce.
var ErrDocument = errors.New("store: not a document this service exported")

type document struct {
	Format  string            `json:"format"`
	Digest  string            `json:"digest"`
	State   snapshot          `json:"state"`
	Replies []json.RawMessage `json:"replies"` // blocks, or stage 1's objects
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
	// Stage 1 wrote its plans whole. Only the days matter to the state: what a
	// plan said is in the reply to the request that made it.
	Plans       *[]Plan `json:"plans,omitempty"`
	PlannedDays []int64 `json:"planned_days,omitempty"`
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
	// Only the copy needs the lock: replies never change once they are kept.
	s.mu.RLock()
	state, err := json.Marshal(s.state.snapshot())
	current := s.replies.current()
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}

	return writeBlocks(state, current()), nil
}

// writeBlocks writes the document of a state and its blocks of replies.
func writeBlocks(state []byte, blocks []string) []byte {
	return writeDocument(format, blockDigest(state, blocks), state, quoted(blocks))
}

// quoted makes each block a JSON string; base64 needs no escaping.
func quoted(blocks []string) [][]byte {
	encoded := make([][]byte, len(blocks))
	for i, block := range blocks {
		encoded[i] = []byte(`"` + block + `"`)
	}
	return encoded
}

// writeDocument writes a document whose state and replies are already encoded.
func writeDocument(format, digest string, state []byte, replies [][]byte) []byte {
	size := len(state) + 256
	for _, reply := range replies {
		size += len(reply) + 1
	}
	var out bytes.Buffer
	out.Grow(size)
	out.WriteString(`{"format":"` + format + `","digest":"` + digest + `","state":`)
	out.Write(state)
	out.WriteString(`,"replies":[`)
	for i, reply := range replies {
		if i > 0 {
			out.WriteByte(',')
		}
		out.Write(reply)
	}
	out.WriteString(`]}`)
	return out.Bytes()
}

// Import replaces all state with the document's. Anything Export did not
// produce, now or in stage 1, is ErrDocument and changes nothing.
func (s *Store) Import(data []byte) error {
	state, kept, err := decodeDocument(data)
	if err != nil {
		return err
	}
	// The journal gets the document as this service writes it, which for one
	// from stage 1 is far smaller and quicker to read back.
	encoded, err := json.Marshal(state.snapshot())
	if err != nil {
		return err
	}
	entry, err := json.Marshal(record{Import: writeBlocks(encoded, kept.current()())})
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

func decodeDocument(data []byte) (*State, replies, error) {
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, replies{}, ErrDocument
	}
	state, err := json.Marshal(doc.State)
	if err != nil {
		return nil, replies{}, ErrDocument
	}
	var kept replies
	var written [][]byte // the replies as the service writes them
	switch doc.Format {
	case format:
		kept, written, err = blockReplies(state, doc.Replies, doc.Digest)
	case stageOneFormat:
		kept, written, err = stageOneReplies(state, doc.Replies, doc.Digest)
	default:
		err = ErrDocument
	}
	// Decoding overlooks some edits, such as a member added, left out or
	// spelled in other letters.
	if err != nil || !sameValue(data, writeDocument(doc.Format, doc.Digest, state, written)) {
		return nil, replies{}, ErrDocument
	}
	return doc.State.restore(), kept, nil
}

// blockReplies reads the replies of a document whose digest is sum.
func blockReplies(state []byte, encoded []json.RawMessage, sum string) (replies, [][]byte, error) {
	blocks := make([]string, len(encoded))
	for i, data := range encoded {
		if err := json.Unmarshal(data, &blocks[i]); err != nil {
			return replies{}, nil, err
		}
	}
	if blockDigest(state, blocks) != sum {
		return replies{}, nil, ErrDocument
	}
	var kept replies
	for _, block := range blocks {
		if err := kept.loadBlock(block); err != nil {
			return replies{}, nil, err
		}
	}
	return kept, quoted(blocks), nil
}

// stageOneReplies is blockReplies for a stage 1 document.
func stageOneReplies(state []byte, encoded []json.RawMessage, sum string) (replies, [][]byte, error) {
	var kept replies
	written := make([][]byte, len(encoded))
	hash := sha256.New()
	hash.Write(state)
	for i, data := range encoded {
		var reply Reply
		if err := json.Unmarshal(data, &reply); err != nil {
			return replies{}, nil, err
		}
		written[i] = kept.add(reply)
		hash.Write(newline)
		hash.Write(written[i])
	}
	if hex.EncodeToString(hash.Sum(nil)) != sum {
		return replies{}, nil, ErrDocument
	}
	return kept, written, nil
}

func blockDigest(state []byte, blocks []string) string {
	hash := sha256.New()
	hash.Write([]byte(format))
	hash.Write(newline)
	hash.Write(state)
	for _, block := range blocks {
		hash.Write(newline)
		hash.Write([]byte(block))
	}
	return hex.EncodeToString(hash.Sum(nil))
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
		PlannedDays:  slices.Sorted(maps.Keys(s.planned)),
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
	for _, day := range shot.PlannedDays {
		s.planned[day] = true
	}
	if shot.Plans != nil {
		for _, p := range *shot.Plans {
			s.planned[p.Day] = true
		}
	}
	return s
}
