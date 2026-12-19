package store

import (
	"slices"
	"sort"

	"exposure/internal/version"
)

// An advisory is what was published and every change the feed made to it since.
type advisory struct {
	doc     Advisory // as it stands
	pkg     version.Package
	number  int     // of the package
	terms   []terms // as published, then after each amendment or withdrawal
	flagged int64   // day of the request that flagged it, when it is flagged
}

// terms are what an advisory says from one change to it until the next.
type terms struct {
	event    int // position of the change among all changes to advisories
	day      int64
	written  []Range         // the ranges as the feed gave them
	ranges   []version.Range // what is covered: nothing once withdrawn
	severity int64
}

// change is one publication, amendment or withdrawal. The advisories are at
// moment n when the first n changes have been made.
type change struct {
	day int64
	of  *advisory
}

// parseRanges reads ranges that were validated before they were stored.
func parseRanges(ecosystem version.Ecosystem, written []Range) []version.Range {
	ranges := make([]version.Range, len(written))
	for i, r := range written {
		ranges[i] = version.Range{Introduced: bound(ecosystem, r.Introduced), Fixed: bound(ecosystem, r.Fixed)}
	}
	return ranges
}

func bound(ecosystem version.Ecosystem, text *string) *version.Version {
	if text == nil {
		return nil
	}
	v := mustParse(ecosystem, *text)
	return &v
}

// termsAt returns what the advisory says at the moment, or nil if it is not
// published then.
func (a *advisory) termsAt(moment int) *terms {
	for i := len(a.terms) - 1; i >= 0; i-- {
		if a.terms[i].event < moment {
			return &a.terms[i]
		}
	}
	return nil
}

// covers reports whether running its package at v, if it runs at all, is an
// exposure to the advisory at the moment.
func (a *advisory) covers(moment int, v version.Version, runs bool) bool {
	if !runs {
		return false
	}
	t := a.termsAt(moment)
	return t != nil && version.Inside(v, t.ranges)
}

// exploitedBy reports whether the advisory had been exploited by day, as far as
// was known at the end of day known.
func (a *advisory) exploitedBy(day, known int64) bool {
	return a.doc.ExploitedDay != nil && *a.doc.ExploitedDay <= day && a.flagged <= known
}

// momentAfter returns the moment the advisories are at once day is over.
func (s *State) momentAfter(day int64) int {
	return sort.Search(len(s.changes), func(i int) bool { return s.changes[i].day > day })
}

func (s *State) publish(published Publication) {
	id := packageID(published.Ecosystem, published.Package)
	published.Ecosystem = string(id.Ecosystem)
	a := &advisory{doc: Advisory{Publication: published}, pkg: id, number: s.installs.number(id)}
	s.advisories[published.ID] = a
	s.byPackage[id] = append(s.byPackage[id], a)
	s.revise(a, terms{
		day:      published.PublishedDay,
		written:  published.Ranges,
		ranges:   parseRanges(id.Ecosystem, published.Ranges),
		severity: published.Severity,
	})
}

// flag records that the feed learned on day that the advisory has been
// exploited since the given day, or since that one when none is given.
func (s *State) flag(id string, day int64, since *int64) {
	a := s.advisories[id]
	a.flagged = day
	if since == nil {
		since = &day
	}
	a.doc.ExploitedDay = since
}

func (s *State) amendAdvisory(day int64, r Revision) {
	a := s.advisories[r.AdvisoryID]
	next := a.terms[len(a.terms)-1]
	next.day = day
	if r.Withdrawn {
		a.doc.WithdrawnDay = &day
		next.ranges = nil
	} else {
		a.doc.AmendedDay = &day
		if r.Ranges != nil {
			next.written, next.ranges = r.Ranges, parseRanges(a.pkg.Ecosystem, r.Ranges)
			a.doc.Ranges = r.Ranges
		}
		if r.Severity != nil {
			next.severity = *r.Severity
			a.doc.Severity = next.severity
		}
	}
	s.revise(a, next)
}

// revise makes the advisory say next from now on, closing and opening the
// exposures that this changes.
func (s *State) revise(a *advisory, next terms) {
	next.event = len(s.changes)
	a.terms = append(a.terms, next)
	s.changes = append(s.changes, change{next.day, a})
	for _, d := range s.deployments {
		v, runs := d.running[a.pkg]
		holds := a.covers(len(s.changes), v, runs)
		i, open := findExposure(d.exposures, a.doc.ID)
		switch {
		case holds && !open:
			d.history.start(a, s.Day, s.Day)
			d.exposures = slices.Insert(d.exposures, i, s.exposureOf(d.id, a, s.Day))
		case !holds && open:
			d.exposures = slices.Delete(d.exposures, i, i+1)
		}
	}
}

// Advisory returns a published advisory as it stands.
func (s *State) Advisory(id string) (Advisory, bool) {
	a, ok := s.advisories[id]
	if !ok {
		return Advisory{}, false
	}
	return a.doc, true
}
