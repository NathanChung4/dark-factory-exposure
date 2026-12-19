package store

import (
	"slices"
	"strings"

	"exposure/internal/version"
)

// An exposure is one deployment exposed to one advisory. It is kept from the day
// the deployment starts to run a version inside the advisory's ranges until the
// day it stops, so its fix-by day is set once.
type exposure struct {
	Advisory string `json:"advisory_id"`
	Opened   int64  `json:"opened_day"`
	FixBy    int64  `json:"fix_by"`
}

type advisory struct {
	doc    Advisory
	pkg    version.Package
	ranges []version.Range
}

func newAdvisory(doc Advisory) *advisory {
	id := packageID(doc.Ecosystem, doc.Package)
	doc.Ecosystem = string(id.Ecosystem)
	a := &advisory{doc: doc, pkg: id, ranges: make([]version.Range, len(doc.Ranges))}
	for i, r := range doc.Ranges {
		a.ranges[i] = version.Range{Introduced: bound(id.Ecosystem, r.Introduced), Fixed: bound(id.Ecosystem, r.Fixed)}
	}
	return a
}

func bound(ecosystem version.Ecosystem, text *string) *version.Version {
	if text == nil {
		return nil
	}
	v := mustParse(ecosystem, *text)
	return &v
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

func (a *advisory) open(day int64) exposure {
	return exposure{Advisory: a.doc.ID, Opened: day, FixBy: day + fixDays(a.doc.Severity)}
}

// covers reports whether running its package at v, if it runs at all, is an
// exposure to the advisory.
func (a *advisory) covers(v version.Version, runs bool) bool {
	return runs && version.Inside(v, a.ranges)
}

func findExposure(list []exposure, advisoryID string) (int, bool) {
	return slices.BinarySearchFunc(list, advisoryID, func(e exposure, id string) int {
		return strings.Compare(e.Advisory, id)
	})
}

func (s *State) publish(doc Advisory) {
	a := newAdvisory(doc)
	s.advisories[doc.ID] = a
	s.byPackage[a.pkg] = append(s.byPackage[a.pkg], a)
	for _, d := range s.deployments {
		v, runs := d.running[a.pkg]
		if a.covers(v, runs) {
			i, _ := findExposure(d.exposures, doc.ID)
			d.exposures = slices.Insert(d.exposures, i, a.open(s.Day))
			d.history.opened(a, s.Day)
		}
	}
}

// scan replaces what a deployment runs, closing the exposures that no longer
// hold and opening the new ones. One that goes on holding is left as it was.
func (s *State) scan(scan Scan) {
	d := s.deployments[scan.DeploymentID]
	d.installed = s.installs.intern(scan.Packages)
	d.running = d.installed.packages()
	day := s.Day
	d.lastScan = &day
	d.history.scanned(day, d.installed)

	var next []exposure
	for id, v := range d.running {
		for _, a := range s.byPackage[id] {
			if !a.covers(v, true) {
				continue
			}
			if i, open := findExposure(d.exposures, a.doc.ID); open {
				next = append(next, d.exposures[i])
			} else {
				next = append(next, a.open(day))
				d.history.opened(a, day)
			}
		}
	}
	slices.SortFunc(next, func(a, b exposure) int { return strings.Compare(a.Advisory, b.Advisory) })
	d.exposures = next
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

// Advisory returns a published advisory.
func (s *State) Advisory(id string) (Advisory, bool) {
	a, ok := s.advisories[id]
	if !ok {
		return Advisory{}, false
	}
	return a.doc, true
}
