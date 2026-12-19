package store

import "exposure/internal/version"

// The types here are the JSON forms shared by the API, the journal and exports.
//
// Fields that stage 1 did not have are omitted when empty, so that a document a
// stage-1 service exported still encodes as it did and passes its digest. The
// service itself never leaves an ecosystem empty.

// Fleet is what a reset provides.
type Fleet struct {
	Teams        []TeamToken       `json:"teams"`
	Deployments  []FleetDeployment `json:"deployments"`
	FeedToken    string            `json:"feed_token"`
	ScannerToken string            `json:"scanner_token"`
	OpsToken     string            `json:"ops_token"`
}

// TeamToken is a team and its token.
type TeamToken struct {
	TeamID string `json:"team_id"`
	Token  string `json:"token"`
}

// FleetDeployment is a deployment as a reset describes it.
type FleetDeployment struct {
	DeploymentID string  `json:"deployment_id"`
	TeamID       string  `json:"team_id"`
	Criticality  int64   `json:"criticality"`
	Windows      []int64 `json:"windows"`
}

// Release is a published version of a package. A yank is told the same way, with
// the day of the yank.
type Release struct {
	Ecosystem string `json:"ecosystem,omitempty"`
	Package   string `json:"package"`
	Version   string `json:"version"`
	Day       int64  `json:"day"`

	// Requires lists what the release works with. A yank has none.
	Requires []Requirement `json:"requires,omitempty"`
}

// Requirement names another package of a release's ecosystem and the versions
// of it that the release works with.
type Requirement struct {
	Package string `json:"package"`
	Range   Range  `json:"range"`
}

// Range is a half-open range of versions; a nil end is unbounded.
type Range struct {
	Introduced *string `json:"introduced"`
	Fixed      *string `json:"fixed"`
}

// Publication is an advisory as the feed publishes it, with the day since which
// it has been exploited.
type Publication struct {
	ID           string  `json:"advisory_id"`
	Ecosystem    string  `json:"ecosystem,omitempty"`
	Package      string  `json:"package"`
	Ranges       []Range `json:"ranges"`
	Severity     int64   `json:"severity"`
	Likelihood   int64   `json:"likelihood"`
	PublishedDay int64   `json:"published_day"`
	ExploitedDay *int64  `json:"exploited_day"`
}

// Advisory is an advisory as it stands: its ranges and severity are those of its
// last amendment.
type Advisory struct {
	Publication
	AmendedDay   *int64 `json:"amended_day"`
	WithdrawnDay *int64 `json:"withdrawn_day"`
}

// Revision amends or withdraws an advisory. Nil fields are left as they are.
type Revision struct {
	AdvisoryID string  `json:"advisory_id"`
	Ranges     []Range `json:"ranges,omitempty"`
	Severity   *int64  `json:"severity,omitempty"`
	Withdrawn  bool    `json:"withdrawn,omitempty"`
}

// Package is a package at the version a deployment runs.
type Package struct {
	Ecosystem string `json:"ecosystem,omitempty"`
	Package   string `json:"package"`
	Version   string `json:"version"`
}

// Deployment is a deployment with what its latest scan reported.
type Deployment struct {
	DeploymentID string    `json:"deployment_id"`
	TeamID       string    `json:"team_id"`
	Criticality  int64     `json:"criticality"`
	Windows      []int64   `json:"windows"`
	Packages     []Package `json:"packages"`
	LastScanDay  *int64    `json:"last_scan_day"`
}

// Upgrade moves one package of one deployment to a newer version.
type Upgrade struct {
	DeploymentID string `json:"deployment_id"`
	Ecosystem    string `json:"ecosystem,omitempty"`
	Package      string `json:"package"`
	Version      string `json:"version"`
}

// Plan is the upgrades of one day.
type Plan struct {
	Day      int64     `json:"day"`
	Slots    int64     `json:"slots"`
	Upgrades []Upgrade `json:"upgrades"`
}

// PlanResponse is the response to the request that made a plan.
type PlanResponse struct {
	Plan Plan `json:"plan"`
}

// Exposure is an open exposure as callers see it.
type Exposure struct {
	DeploymentID string `json:"deployment_id"`
	AdvisoryID   string `json:"advisory_id"`
	Ecosystem    string `json:"ecosystem"`
	Package      string `json:"package"`
	Version      string `json:"version"`
	OpenedDay    int64  `json:"opened_day"`
	FixBy        int64  `json:"fix_by"`
	Exploited    bool   `json:"exploited"`
	Overdue      bool   `json:"overdue"`
	// Via names the top-level packages that bring the exposure's package in.
	Via []string `json:"via"`
	// AcceptedUntil is the last day of the acceptances covering the day read.
	AcceptedUntil *int64 `json:"accepted_until"`
}

// Acceptance takes the risk of a deployment's exposure to an advisory on the
// days from From to Until, both included.
type Acceptance struct {
	DeploymentID string `json:"deployment_id"`
	AdvisoryID   string `json:"advisory_id"`
	From         int64  `json:"from"`
	Until        int64  `json:"until"`
}

// Attempt is an upgrade that a plan of Day asked for.
type Attempt struct {
	Day int64 `json:"day"`
	Upgrade
}

// Summary describes the fleet at the end of a day.
type Summary struct {
	Day           int64 `json:"day"`
	OpenExposures int64 `json:"open_exposures"`
	Overdue       int64 `json:"overdue"`
	ExploitedOpen int64 `json:"exploited_open"`
	Risk          int64 `json:"risk"`
}

// Freeze keeps a deployment out of plans from From to Until, both included. Day
// is when it was asked for.
type Freeze struct {
	DeploymentID string `json:"deployment_id"`
	From         int64  `json:"from"`
	Until        int64  `json:"until"`
	Day          int64  `json:"day"`
}

// packageID names the package of a stored record, where an absent ecosystem is
// plain.
func packageID(ecosystem, name string) version.Package {
	if ecosystem == "" {
		return version.Package{Ecosystem: version.Plain, Name: name}
	}
	return version.Package{Ecosystem: version.Ecosystem(ecosystem), Name: name}
}
