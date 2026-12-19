package store

// The types here are the JSON forms shared by the API, the journal and exports.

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

// Release is a published version of a package.
type Release struct {
	Package string `json:"package"`
	Version string `json:"version"`
	Day     int64  `json:"day"`
}

// Range is a half-open range of versions; a nil end is unbounded.
type Range struct {
	Introduced *string `json:"introduced"`
	Fixed      *string `json:"fixed"`
}

// Advisory is a published advisory.
type Advisory struct {
	ID           string  `json:"advisory_id"`
	Package      string  `json:"package"`
	Ranges       []Range `json:"ranges"`
	Severity     int64   `json:"severity"`
	Likelihood   int64   `json:"likelihood"`
	PublishedDay int64   `json:"published_day"`
	ExploitedDay *int64  `json:"exploited_day"`
}

// Package is a package at the version a deployment runs.
type Package struct {
	Package string `json:"package"`
	Version string `json:"version"`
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
	Package      string `json:"package"`
	Version      string `json:"version"`
}

// Plan is the upgrades of one day.
type Plan struct {
	Day      int64     `json:"day"`
	Slots    int64     `json:"slots"`
	Upgrades []Upgrade `json:"upgrades"`
}

// Exposure is an open exposure as callers see it.
type Exposure struct {
	DeploymentID string `json:"deployment_id"`
	AdvisoryID   string `json:"advisory_id"`
	Package      string `json:"package"`
	Version      string `json:"version"`
	OpenedDay    int64  `json:"opened_day"`
	FixBy        int64  `json:"fix_by"`
	Exploited    bool   `json:"exploited"`
	Overdue      bool   `json:"overdue"`
}

// Summary describes the fleet as of the highest accepted day.
type Summary struct {
	Day           int64 `json:"day"`
	OpenExposures int64 `json:"open_exposures"`
	Overdue       int64 `json:"overdue"`
	ExploitedOpen int64 `json:"exploited_open"`
	Risk          int64 `json:"risk"`
}
