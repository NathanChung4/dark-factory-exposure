// Package planner decides which upgrades a day's plan holds. It is pure and
// deterministic: the same input always gives the same plan.
package planner

import "exposure/internal/version"

// Release is a released version of a package.
type Release struct {
	Version version.Version
	Day     int64
}

// Advisory is a published advisory.
type Advisory struct {
	ID, Package                        string
	Ranges                             []version.Range
	Severity, Likelihood, PublishedDay int64
	ExploitedDay                       *int64
}

// Deployment is a deployment as the service currently knows it.
type Deployment struct {
	ID          string
	Criticality int64
	Windows     []int64
	Packages    map[string]version.Version
}

// Exposure is an open exposure.
type Exposure struct {
	DeploymentID, AdvisoryID, Package string
	OpenedDay, FixBy                  int64
}

// Input is everything a plan is decided from.
type Input struct {
	Day, Slots  int64
	Deployments []Deployment
	Releases    map[string][]Release
	Advisories  []Advisory
	Exposures   []Exposure
}

// Upgrade moves one package of one deployment to a newer version.
type Upgrade struct {
	DeploymentID, Package string
	Version               version.Version
}

// Weight factors of the specification (§11).
const (
	exploitedFactor = 10
	overdueFactor   = 5
)

// open reports whether the deployment's windows include day.
func (d *Deployment) open(day int64) bool {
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
