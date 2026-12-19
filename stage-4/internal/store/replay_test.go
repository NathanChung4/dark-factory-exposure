package store

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// The model in this file answers a read the slow way, as the specification
// words it: it keeps every accepted request, and for a day of knowledge it
// replays those accepted before the first with a later day, in the order of
// days and then of acceptance (D42, D44).

const (
	replayPackages = 3
	replayVersions = 5
)

var replayDeployments = []string{"d1", "d2", "d3", "d4"}

type modelAdvisory struct {
	pkg       string
	ranges    []Range
	severity  int64
	published int64
	withdrawn bool
}

type modelKey struct{ deployment, advisory string }

// modelDay is the model's fleet at the end of one day.
type modelDay struct {
	advisories  map[string]modelAdvisory
	installed   map[string]map[string]string // deployment, package, version
	lastScan    map[string]int64
	criticality map[string]int64
	opened      map[modelKey]int64
}

func (d *modelDay) clone() modelDay {
	c := modelDay{
		advisories:  map[string]modelAdvisory{},
		installed:   map[string]map[string]string{},
		lastScan:    map[string]int64{},
		criticality: map[string]int64{},
		opened:      map[modelKey]int64{},
	}
	for k, v := range d.advisories {
		c.advisories[k] = v
	}
	for k, v := range d.installed {
		c.installed[k] = v
	}
	for k, v := range d.lastScan {
		c.lastScan[k] = v
	}
	for k, v := range d.criticality {
		c.criticality[k] = v
	}
	for k, v := range d.opened {
		c.opened[k] = v
	}
	return c
}

// ordinal reads the versions of these tests, "1.0.0" to "5.0.0".
func ordinal(v string) int { return int(v[0] - '0') }

func inside(v string, ranges []Range) bool {
	return slices.ContainsFunc(ranges, func(r Range) bool {
		return (r.Introduced == nil || ordinal(v) >= ordinal(*r.Introduced)) &&
			(r.Fixed == nil || ordinal(v) < ordinal(*r.Fixed))
	})
}

// settle opens and closes exposures after a request of the given day.
func (d *modelDay) settle(day int64) {
	for _, deployment := range replayDeployments {
		for id, a := range d.advisories {
			key := modelKey{deployment, id}
			v, runs := d.installed[deployment][a.pkg]
			holds := runs && !a.withdrawn && inside(v, a.ranges)
			if _, open := d.opened[key]; holds && !open {
				d.opened[key] = day
			} else if !holds && open {
				delete(d.opened, key)
			}
		}
	}
}

func (d *modelDay) apply(c Change) {
	switch {
	case c.Advisory != nil:
		d.advisories[c.Advisory.ID] = modelAdvisory{c.Advisory.Package, c.Advisory.Ranges, c.Advisory.Severity, c.Day, false}
	case c.Revision != nil:
		a := d.advisories[c.Revision.AdvisoryID]
		if c.Revision.Ranges != nil {
			a.ranges = c.Revision.Ranges
		}
		if c.Revision.Severity != nil {
			a.severity = *c.Revision.Severity
		}
		a.withdrawn = c.Revision.Withdrawn
		d.advisories[c.Revision.AdvisoryID] = a
	case c.Scan != nil:
		running := map[string]string{}
		for _, p := range c.Scan.Packages {
			running[p.Package] = p.Version
		}
		d.installed[c.Scan.DeploymentID] = running
		d.lastScan[c.Scan.DeploymentID] = c.Day
	case c.Amendment != nil:
		d.criticality[c.Amendment.DeploymentID] = *c.Amendment.Criticality
	}
	d.settle(c.Day)
}

// answers is what reads of one day say, as text.
type answers struct{ exposures, summary, deployments string }

// modelAnswers answers for every day up to known, as known at the end of it.
func modelAnswers(requests []Change, known, highest int64) []answers {
	cut := len(requests)
	if i := slices.IndexFunc(requests, func(c Change) bool { return c.Day > known }); i >= 0 {
		cut = i
	}
	before := slices.Clone(requests[:cut])
	flagged := map[string]int64{} // advisory to since
	var accepted []Acceptance
	for _, c := range before {
		if c.Exploited != "" {
			since := c.Day
			if c.Since != nil {
				since = *c.Since
			}
			flagged[c.Exploited] = since
		}
		if c.Acceptance != nil {
			accepted = append(accepted, *c.Acceptance)
		}
	}
	slices.SortStableFunc(before, func(a, b Change) int { return cmp.Compare(a.Day, b.Day) })

	state := modelDay{}
	state = state.clone()
	for _, id := range replayDeployments {
		state.criticality[id] = 3
	}
	var found []answers
	next := 0
	for day := int64(0); day <= known; day++ {
		for ; next < len(before) && before[next].Day <= day; next++ {
			state.apply(before[next])
		}
		found = append(found, state.answer(day, flagged, accepted))
	}
	return found
}

func (d *modelDay) answer(day int64, flagged map[string]int64, accepted []Acceptance) answers {
	var keys []modelKey
	for key := range d.opened {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b modelKey) int {
		return cmp.Or(strings.Compare(a.deployment, b.deployment), strings.Compare(a.advisory, b.advisory))
	})
	exposures := []Exposure{}
	sum := Summary{Day: day}
	for _, key := range keys {
		a := d.advisories[key.advisory]
		since, known := flagged[key.advisory]
		exploited := known && since <= day
		var until *int64
		for _, x := range accepted {
			if x.DeploymentID == key.deployment && x.AdvisoryID == key.advisory && x.From <= day && day <= x.Until &&
				(until == nil || x.Until > *until) {
				end := x.Until
				until = &end
			}
		}
		fixBy := d.opened[key] + fixDays(a.severity)
		e := Exposure{
			DeploymentID: key.deployment, AdvisoryID: key.advisory, Ecosystem: "plain", Package: a.pkg,
			Version: d.installed[key.deployment][a.pkg], OpenedDay: d.opened[key], FixBy: fixBy,
			Exploited: exploited, Overdue: until == nil && day > fixBy, Via: []string{a.pkg}, AcceptedUntil: until,
		}
		exposures = append(exposures, e)
		weight := d.criticality[key.deployment] * a.severity
		sum.OpenExposures++
		if exploited {
			sum.ExploitedOpen++
			weight *= 10
		}
		if e.Overdue {
			sum.Overdue++
			weight *= 5
		}
		if until != nil {
			weight = 0
		}
		sum.Risk += weight
	}
	var deployments []string
	for _, id := range replayDeployments {
		var last any
		if scanned, ok := d.lastScan[id]; ok {
			last = scanned
		}
		var running []string
		for pkg, v := range d.installed[id] {
			running = append(running, pkg+"@"+v)
		}
		slices.Sort(running)
		deployments = append(deployments, fmt.Sprint(id, d.criticality[id], last, running))
	}
	return answers{asText(exposures), asText(sum), strings.Join(deployments, "\n")}
}

func asText(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// stateAnswers reads the store's state for one day, as known at the end of another.
func stateAnswers(s *State, asOf, known *int64) answers {
	page, _ := s.Exposures(ExposureQuery{Limit: math.MaxInt, AsOf: asOf, Known: known})
	found := answers{exposures: asText(page), summary: asText(s.Summary(asOf, known))}
	if known == nil {
		var deployments []string
		for _, id := range replayDeployments {
			d, _ := s.Deployment(id, asOf)
			var last any
			if d.LastScanDay != nil {
				last = *d.LastScanDay
			}
			var running []string
			for _, p := range d.Packages {
				running = append(running, p.Package+"@"+p.Version)
			}
			slices.Sort(running)
			deployments = append(deployments, fmt.Sprint(id, d.Criticality, last, running))
		}
		found.deployments = strings.Join(deployments, "\n")
	}
	return found
}

// history makes one random request the state allows now.
type randomHistory struct {
	r          *rand.Rand
	state      *State
	advisories []string
}

func (h *randomHistory) ranges() []Range {
	var ranges []Range
	for range 1 + h.r.IntN(2) {
		low, high := 1+h.r.IntN(replayVersions), 2+h.r.IntN(replayVersions)
		var found Range
		if h.r.IntN(5) > 0 {
			text := fmt.Sprintf("%d.0.0", min(low, high-1))
			found.Introduced = &text
		}
		if h.r.IntN(4) > 0 && high <= replayVersions {
			text := fmt.Sprintf("%d.0.0", high)
			found.Fixed = &text
		}
		ranges = append(ranges, found)
	}
	return ranges
}

func (h *randomHistory) next() Change {
	day := h.state.Day
	if h.r.IntN(5) == 0 {
		day += 1 + int64(h.r.IntN(3))
	}
	pick := func() string { return h.advisories[h.r.IntN(len(h.advisories))] }
	deployment := replayDeployments[h.r.IntN(len(replayDeployments))]
	for {
		switch n := h.r.IntN(20); {
		case n == 0 || len(h.advisories) == 0:
			if len(h.advisories) >= 12 {
				continue
			}
			id := fmt.Sprintf("A%02d", h.r.IntN(100))
			if _, taken := h.state.Advisory(id); taken {
				continue
			}
			h.advisories = append(h.advisories, id)
			return Change{Day: day, Advisory: &Publication{
				ID: id, Ecosystem: "plain", Package: fmt.Sprintf("p%d", h.r.IntN(replayPackages)),
				Ranges: h.ranges(), Severity: int64(h.r.IntN(101)), PublishedDay: day,
			}}
		case n <= 3:
			id := pick()
			if a, _ := h.state.Advisory(id); a.WithdrawnDay != nil {
				continue
			}
			revision := Revision{AdvisoryID: id, Withdrawn: n == 3 && h.r.IntN(3) == 0}
			if !revision.Withdrawn {
				if h.r.IntN(3) > 0 {
					revision.Ranges = h.ranges()
				}
				if revision.Ranges == nil || h.r.IntN(2) == 0 {
					severity := int64(h.r.IntN(101))
					revision.Severity = &severity
				}
			}
			return Change{Day: day, Revision: &revision}
		case n == 4:
			id := pick()
			a, _ := h.state.Advisory(id)
			if a.WithdrawnDay != nil || a.ExploitedDay != nil {
				continue
			}
			change := Change{Day: day, Exploited: id}
			if h.r.IntN(2) == 0 {
				since := a.PublishedDay + h.r.Int64N(day-a.PublishedDay+1)
				change.Since = &since
			}
			return change
		case n == 5:
			level := int64(1 + h.r.IntN(5))
			return Change{Day: day, Amendment: &Amendment{DeploymentID: deployment, Criticality: &level}}
		case n == 6:
			return Change{Day: day, Acceptance: &Acceptance{deployment, pick(), day, day + h.r.Int64N(10)}}
		default:
			if h.r.IntN(2) == 0 {
				day = max(0, h.state.Day-h.r.Int64N(lateDays+1)) // arrives late, perhaps
				day = max(day, h.state.EarliestScan())
			}
			scan := Scan{DeploymentID: deployment, Packages: []Package{}}
			for i := range replayPackages {
				if h.r.IntN(4) > 0 {
					scan.Packages = append(scan.Packages, Package{"plain", fmt.Sprintf("p%d", i), fmt.Sprintf("%d.0.0", 1+h.r.IntN(replayVersions))})
				}
			}
			return Change{Day: day, Scan: &scan}
		}
	}
}

// reimported returns the state that an export of this one imports as.
func reimported(t *testing.T, s *State) *State {
	t.Helper()
	encoded, err := json.Marshal(s.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	restored, _, err := decodeDocument(writeBlocks(encoded, []string{}))
	if err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(restored.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encoded) {
		t.Fatalf("an imported state is written otherwise:\n%s\n%s", again, encoded)
	}
	return restored
}

func replayFleet() Fleet {
	fleet := Fleet{FeedToken: "feed", ScannerToken: "scan", OpsToken: "ops", Teams: []TeamToken{{"t1", "team-1"}}}
	for _, id := range replayDeployments {
		fleet.Deployments = append(fleet.Deployments, FleetDeployment{id, "t1", 3, []int64{0}})
	}
	return fleet
}

func TestReadsMatchAReplayOfEveryRequest(t *testing.T) {
	seeds := uint64(150)
	if testing.Short() {
		seeds = 15
	}
	for seed := range seeds {
		r := rand.New(rand.NewPCG(seed, 4))
		h := &randomHistory{r: r, state: newState(replayFleet())}
		for i := range replayPackages {
			for v := range replayVersions {
				h.state.apply(Change{Release: &Release{Ecosystem: "plain", Package: fmt.Sprintf("p%d", i), Version: fmt.Sprintf("%d.0.0", v+1)}})
			}
		}
		var requests []Change
		// What the service answered for each day, just before it first accepted
		// a request with a day after known.
		seen := map[[2]int64]answers{}
		for range 100 + r.IntN(200) {
			change := h.next()
			if change.Day > h.state.Day {
				for known := h.state.Day; known < change.Day; known++ {
					for asOf := range h.state.Day + 1 {
						seen[[2]int64{asOf, known}] = stateAnswers(h.state, &asOf, nil)
					}
				}
			}
			requests = append(requests, change)
			h.state.apply(change)
			if r.IntN(60) == 0 {
				h.state = reimported(t, h.state)
			}
			// Summaries are kept between changes, and today's counts from
			// what each open exposure holds: after any change they must still
			// say what counting afresh and a replay of everything say.
			now := h.state.Day
			for _, asOf := range []int64{0, now / 2, max(0, now-2), now} {
				for _, known := range []*int64{nil, &asOf, &now} {
					kept := h.state.Summary(&asOf, known)
					if fresh := h.state.count(h.state.reading(&asOf, known)); kept != fresh {
						t.Fatalf("seed %d after %+v, as_of %d: kept %+v, counted %+v", seed, change, asOf, kept, fresh)
					}
				}
			}
			if r.IntN(10) == 0 {
				day := h.state.Day
				if got, want := stateAnswers(h.state, nil, nil), modelAnswers(requests, day, day)[day]; got != want {
					t.Fatalf("seed %d after %+v:\n got %+v\nwant %+v", seed, change, got, want)
				}
			}
		}

		highest := h.state.Day
		for known := range highest + 1 {
			want := modelAnswers(requests, known, highest)
			for asOf := range known + 1 {
				got := stateAnswers(h.state, &asOf, &known)
				expected := answers{exposures: want[asOf].exposures, summary: want[asOf].summary}
				if got != expected {
					t.Fatalf("seed %d, as_of %d known %d:\n got %+v\nwant %+v", seed, asOf, known, got, expected)
				}
				// The service may have answered before the day existed.
				if was, ok := seen[[2]int64{asOf, known}]; ok && asOf <= known {
					if got.exposures != was.exposures || got.summary != was.summary {
						t.Fatalf("seed %d, as_of %d known %d:\n got %+v\nanswered then %+v", seed, asOf, known, got, was)
					}
				}
			}
		}
		want := modelAnswers(requests, highest, highest)
		for asOf := range highest + 1 {
			if got := stateAnswers(h.state, &asOf, nil); got != want[asOf] {
				t.Fatalf("seed %d, as_of %d:\n got %+v\nwant %+v", seed, asOf, got, want[asOf])
			}
		}
		if got := stateAnswers(h.state, nil, nil); got != want[highest] {
			t.Fatalf("seed %d, now:\n got %+v\nwant %+v", seed, got, want[highest])
		}
	}
}
