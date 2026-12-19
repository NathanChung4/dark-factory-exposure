// Package planner decides which upgrades a day's plan holds. It is pure and
// deterministic: the same input always gives the same plan.
package planner

import "exposure/internal/version"

// Release is a released version of a package.
type Release struct {
	Version  version.Version
	Day      int64
	Yanked   bool          // no plan may move to it
	Requires []Requirement // of other packages, each named once
}

// Requirement is what a release asks of another package of its ecosystem: that
// a deployment running the release runs Package at a version inside Range.
type Requirement struct {
	Package version.Package
	Range   version.Range
}

// Advisory is a published advisory.
type Advisory struct {
	ID                                 string
	Package                            version.Package
	Ranges                             []version.Range
	Severity, Likelihood, PublishedDay int64
	ExploitedDay                       *int64
}

// Freeze keeps a deployment out of every plan from one day to another.
type Freeze struct{ From, Until int64 }

// Deployment is a deployment as the service currently knows it.
type Deployment struct {
	ID          string
	Team        string
	Criticality int64
	Windows     []int64
	Freezes     []Freeze
	Packages    map[version.Package]version.Version
	LastScan    *int64 // the highest day of its scans, nil before the first
}

// Exposure is an open exposure.
type Exposure struct {
	DeploymentID, AdvisoryID string
	Package                  version.Package
	OpenedDay, FixBy         int64
	// The highest day of the acceptances that cover the plan's day, nil when
	// none does.
	AcceptedUntil *int64
}

// Attempt is one upgrade of an earlier plan.
type Attempt struct {
	Day          int64
	DeploymentID string
	Package      version.Package
	Version      version.Version
}

// Input is everything a plan is decided from.
type Input struct {
	Day, Slots  int64
	Deployments []Deployment
	Releases    map[version.Package][]Release
	Advisories  []Advisory
	Exposures   []Exposure
	Attempts    []Attempt // the upgrades of the plans of the last 28 days, by day
}

// Upgrade moves one package of one deployment to a newer version, named as it
// was released.
type Upgrade struct {
	DeploymentID string
	Package      version.Package
	Version      version.Version
}

// Weight factors of the specification (§11).
const (
	exploitedFactor = 10
	overdueFactor   = 5
)

// accepted reports whether an acceptance covers the exposure on day. Rule 4
// does not count it then, and it weighs nothing.
func (e *Exposure) accepted(day int64) bool {
	return e.AcceptedUntil != nil && day <= *e.AcceptedUntil
}

// available reports whether a plan for day may upgrade the deployment: its
// windows include the day and it is not frozen.
func (d *Deployment) available(day int64) bool {
	for _, f := range d.Freezes {
		if f.From <= day && day <= f.Until {
			return false
		}
	}
	for _, w := range d.Windows {
		if w == day%7 {
			return true
		}
	}
	return false
}

// exploitedBy reports whether the advisory has been flagged exploited by day.
func (a *Advisory) exploitedBy(day int64) bool {
	return a.ExploitedDay != nil && *a.ExploitedDay <= day
}

// slot identifies what takes one of a plan's slots: a plain upgrade by itself,
// any other ecosystem's upgrades of one package to one version together.
type slot struct {
	pkg          version.Package
	version      string // the version's key
	deploymentID string // set for plain packages only
}

func slotOf(deploymentID string, pkg version.Package, v version.Version) slot {
	s := slot{pkg: pkg, version: v.Key()}
	if pkg.Ecosystem == version.Plain {
		s.deploymentID = deploymentID
	}
	return s
}
