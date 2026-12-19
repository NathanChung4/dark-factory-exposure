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
