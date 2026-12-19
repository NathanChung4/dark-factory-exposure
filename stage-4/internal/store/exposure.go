package store

import (
	"slices"
	"strings"
)

// An exposure is one deployment exposed to one advisory, since the day its
// present run began.
type exposure struct {
	Advisory string
	Opened   int64

	// Kept at hand, since a summary counts every open exposure: the advisory,
	// and for one open now the highest until of its acceptances, -1 without any.
	of       *advisory
	accepted int64
}

func (s *State) exposureOf(deploymentID string, a *advisory, opened int64) exposure {
	e := exposure{Advisory: a.doc.ID, Opened: opened, of: a, accepted: -1}
	if until, ok := s.acceptances.highest(deploymentID, a.doc.ID); ok {
		e.accepted = until
	}
	return e
}

// fixDays is how long an exposure of this severity may stay open (§9).
func fixDays(severity int64) int64 {
	switch {
	case severity >= 90:
		return 7
	case severity >= 70:
		return 30
	case severity >= 40:
		return 90
	default:
		return 180
	}
}

func findExposure(list []exposure, advisoryID string) (int, bool) {
	return slices.BinarySearchFunc(list, advisoryID, func(e exposure, id string) int {
		return strings.Compare(e.Advisory, id)
	})
}

// covering is the advisories that cover something in a list of packages.
type covering struct {
	list []*advisory // in the order of the packages
	has  map[*advisory]bool
}

// covering returns what exposes a deployment that runs the list at the moment.
func (s *State) covering(list *install, moment int) covering {
	found := covering{has: map[*advisory]bool{}}
	for _, c := range list.parts {
		for _, a := range s.byPackage[c.pkg] {
			if a.covers(moment, c.version, true) {
				found.list = append(found.list, a)
				found.has[a] = true
			}
		}
	}
	return found
}

// run is an exposure beginning on a day.
type run struct {
	of  *advisory
	day int64
}

// scan records what a deployment ran on day, which may be earlier than days
// already accepted: the scan then holds until the next later one, and the runs
// of exposures from that day on are worked out again.
func (s *State) scan(day int64, scan Scan) {
	d := s.deployments[scan.DeploymentID]
	list := s.installs.intern(scan.Packages)
	// The scan comes after every request of its day accepted before it.
	moment := s.momentAfter(day)
	var before covering
	if last, ok := d.history.lastScan(day, forever); ok {
		before = s.covering(last.list, moment)
	}
	at := d.history.insert(scanned{day: day, learned: s.Day, moment: len(s.changes), list: list})
	holding := s.covering(list, moment)
	for _, a := range holding.list {
		if !before.has[a] {
			d.history.start(a, day, s.Day)
		}
	}

	// What happened on later days, in the order of days and then of acceptance.
	later := d.history.scans[at+1:]
	var runs []run // begun after the scan's day
	installed := list
	for moment < len(s.changes) || len(later) > 0 {
		if moment < len(s.changes) && (len(later) == 0 || later[0].follows(s.changes[moment], moment)) {
			c := s.changes[moment]
			moment++
			v, runsIt := installed.version(c.of.pkg)
			holds := c.of.covers(moment, v, runsIt)
			if holds && !holding.has[c.of] {
				runs = append(runs, run{c.of, c.day})
			}
			holding.has[c.of] = holds
		} else {
			next := s.covering(later[0].list, moment)
			for _, a := range next.list {
				if !holding.has[a] {
					runs = append(runs, run{a, later[0].day})
				}
			}
			holding, installed, later = next, later[0].list, later[1:]
		}
	}
	d.history.redo(day, runs, s.Day)
	s.settle(d)
}

// settle brings what a deployment runs and its open exposures up to date with
// its history.
func (s *State) settle(d *deployment) {
	last := d.history.scans[len(d.history.scans)-1]
	d.installed, d.running, d.lastScan = last.list, last.list.packages(), &last.day
	// A new slice: an export may still be reading the old one.
	d.exposures = nil
	for _, a := range s.covering(last.list, len(s.changes)).list {
		opened, _ := d.history.opening(a).latest(s.Day, s.Day)
		d.exposures = append(d.exposures, s.exposureOf(d.id, a, opened))
	}
	slices.SortFunc(d.exposures, func(a, b exposure) int { return strings.Compare(a.Advisory, b.Advisory) })
}

// Exposed reports whether the deployment has an open exposure to the advisory.
func (s *State) Exposed(deploymentID, advisoryID string) bool {
	d, ok := s.deployments[deploymentID]
	if !ok {
		return false
	}
	_, open := findExposure(d.exposures, advisoryID)
	return open
}
