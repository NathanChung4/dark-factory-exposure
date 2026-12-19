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
)

// An export is one JSON document: a format name, a digest, the state and the
// remembered replies, which travel packed in blocks. The digest covers the
// canonical encoding of the state and the blocks. An import takes a document
// that says, member for member, what the service would write and whose digest
// holds: it survives being parsed and written again by a client, while one that
// was altered or made elsewhere does not import.
const (
	format = "exposure-state-3"
	// stageTwoFormat is what stage 2 exported: the same, without the past.
	stageTwoFormat = "exposure-state-2"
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

	// The past, which older formats do not have: the first day it can be read
	// for, and the package lists the histories name, packed.
	Since int64    `json:"since,omitempty"`
	Lists []string `json:"lists,omitempty"`

	Acceptances []Acceptance `json:"acceptances,omitempty"`
	Attempts    []Attempt    `json:"attempts,omitempty"`
}

type deploymentSnapshot struct {
	Deployment
	Exposures []exposure `json:"exposures"`
	Freezes   []freeze   `json:"freezes,omitempty"`
	History   string     `json:"history,omitempty"` // packed historySnapshot
}

// historySnapshot is a deployment's history. A scan is its day and the position
// of its list among the snapshot's lists.
type historySnapshot struct {
	Scans    [][2]int64 `json:"scans"`
	Settings []setting  `json:"settings"`
	Openings []openings `json:"openings"`
}

type releaseSnapshot struct {
	Release
	YankedDay *int64 `json:"yanked_day,omitempty"`
}

// Export returns the document from which Import restores the store.
func (s *Store) Export() ([]byte, error) {
	// Only the copy needs the lock: replies never change once they are kept.
	s.exporting.Lock()
	defer s.exporting.Unlock()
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
	return writeDocument(format, blockDigest(format, state, blocks), state, quoted(blocks))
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
// produce, now or in an earlier stage, is ErrDocument and changes nothing.
func (s *Store) Import(data []byte) error {
	state, kept, err := decodeDocument(data)
	if err != nil {
		return err
	}
	// The journal gets the document as this service writes it, which for one
	// from an earlier stage is smaller and quicker to read back.
	encoded, err := json.Marshal(state.snapshot())
	if err != nil {
		return err
	}
	entry, err := json.Marshal(record{Import: writeBlocks(encoded, kept.current()())})
	if err != nil {
		return err
	}
	s.writing.Lock()
	defer s.writing.Unlock()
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
	case format, stageTwoFormat:
		kept, written, err = blockReplies(doc.Format, state, doc.Replies, doc.Digest)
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
	restored, err := doc.State.restore(doc.Format == format)
	if err != nil {
		return nil, replies{}, ErrDocument
	}
	return restored, kept, nil
}

// blockReplies reads the replies of a document whose digest is sum.
func blockReplies(format string, state []byte, encoded []json.RawMessage, sum string) (replies, [][]byte, error) {
	blocks := make([]string, len(encoded))
	for i, data := range encoded {
		if err := json.Unmarshal(data, &blocks[i]); err != nil {
			return replies{}, nil, err
		}
	}
	if blockDigest(format, state, blocks) != sum {
		return replies{}, nil, ErrDocument
	}
	var kept replies
	if err := kept.loadBlocks(blocks); err != nil {
		return replies{}, nil, err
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

func blockDigest(format string, state []byte, blocks []string) string {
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
		Since:        s.since,
		Lists:        s.installs.log.current()(),
		Acceptances:  s.acceptances.all,
		Attempts:     s.attempts,
	}
	for caller, token := range s.tokens.current {
		if caller.Role == Team {
			shot.Teams = append(shot.Teams, TeamToken{caller.Team, token})
		}
	}
	slices.SortFunc(shot.Teams, func(a, b TeamToken) int { return cmp.Compare(a.TeamID, b.TeamID) })
	for _, id := range s.deploymentIDs {
		d := s.deployments[id]
		shot.Deployments = append(shot.Deployments, deploymentSnapshot{
			d.document(s.at(d, nil)), d.exposures, d.freezes, d.history.pack(),
		})
	}
	for _, id := range sortedPackages(s.releases) {
		for _, r := range s.orderedReleases(id) {
			release := Release{string(id.Ecosystem), id.Name, r.version.String(), r.day, r.document()}
			shot.Releases = append(shot.Releases, releaseSnapshot{release, r.yanked})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(s.advisories)) {
		shot.Advisories = append(shot.Advisories, s.advisories[id].doc)
	}
	return shot
}

// pack returns the history as an export writes it. The caller must hold the
// store's export lock, since it remembers the result.
func (h *history) pack() string {
	if h.packed == "" {
		shot := historySnapshot{Scans: make([][2]int64, len(h.scans)), Settings: h.settings, Openings: h.openings}
		for i, scan := range h.scans {
			shot.Scans[i] = [2]int64{scan.day, int64(scan.list.index)}
		}
		data, err := json.Marshal(shot)
		if err != nil {
			panic("store: a history cannot be encoded: " + err.Error())
		}
		h.packed = pack([][]byte{data})
	}
	return h.packed
}

func (s *State) unpackHistory(block string) (history, error) {
	values, err := unpack(block)
	if err != nil {
		return history{}, err
	}
	var shot historySnapshot
	if err := json.Unmarshal(values[0], &shot); err != nil {
		return history{}, err
	}
	h := history{settings: shot.Settings, openings: shot.Openings, packed: block}
	h.scans = make([]scanDay, len(shot.Scans))
	for i, scan := range shot.Scans {
		if scan[1] < 0 || scan[1] >= int64(len(s.installs.all)) {
			return history{}, ErrDocument
		}
		h.scans[i] = scanDay{scan[0], s.installs.all[scan[1]]}
	}
	for i := range h.openings {
		if h.openings[i].of = s.advisories[h.openings[i].Advisory]; h.openings[i].of == nil {
			return history{}, ErrDocument
		}
	}
	return h, nil
}

// restore rebuilds the state of a snapshot the digest has vouched for. One
// without the past, from an earlier stage, can be read from its last day on.
func (shot snapshot) restore(withPast bool) (*State, error) {
	s := newState(Fleet{
		Teams:        shot.Teams,
		FeedToken:    shot.FeedToken,
		ScannerToken: shot.ScannerToken,
		OpsToken:     shot.OpsToken,
	})
	s.Day = shot.Day
	s.since = shot.Since
	if !withPast {
		s.since = shot.Day
	}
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
	if err := s.installs.load(shot.Lists); err != nil {
		return nil, err
	}
	for _, d := range shot.Deployments {
		restored := &deployment{
			id:          d.DeploymentID,
			team:        d.TeamID,
			criticality: d.Criticality,
			windows:     d.Windows,
			lastScan:    d.LastScanDay,
			exposures:   d.Exposures,
			freezes:     d.Freezes,
		}
		if d.LastScanDay != nil {
			restored.installed = s.installs.intern(d.Packages)
			restored.running = restored.installed.packages()
		}
		if withPast {
			h, err := s.unpackHistory(d.History)
			if err != nil {
				return nil, err
			}
			restored.history = h
		} else {
			restored.history.changed(s.since, d.Criticality, d.Windows)
			if d.LastScanDay != nil {
				restored.history.scanned(*d.LastScanDay, restored.installed)
			}
			for _, e := range d.Exposures {
				restored.history.opened(s.advisories[e.Advisory], e.Opened)
			}
		}
		s.deployments[restored.id] = restored
		s.deploymentIDs = append(s.deploymentIDs, restored.id)
	}
	for _, a := range shot.Acceptances {
		s.acceptances.add(a)
	}
	s.attempts = shot.Attempts
	for _, day := range shot.PlannedDays {
		s.planned[day] = true
	}
	if shot.Plans != nil {
		for _, p := range *shot.Plans {
			s.planned[p.Day] = true
		}
	}
	return s, nil
}
