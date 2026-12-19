// Command planbridge runs the planner over JSON lines, so that tools/quarters.py
// can play whole quarters without a running service. Each input line is a
// request; each output line is the upgrades of its plan.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"

	"exposure/internal/planner"
	"exposure/internal/version"
)

type request struct {
	Policy      string `json:"policy"` // "plan" or "starting"
	Day         int64  `json:"day"`
	Slots       int64  `json:"slots"`
	Deployments []struct {
		ID          string            `json:"deployment_id"`
		Criticality int64             `json:"criticality"`
		Windows     []int64           `json:"windows"`
		Packages    map[string]string `json:"packages"`
	} `json:"deployments"`
	Releases map[string][]struct {
		Version string `json:"version"`
		Day     int64  `json:"day"`
	} `json:"releases"`
	Advisories []struct {
		ID      string `json:"advisory_id"`
		Package string `json:"package"`
		Ranges  []struct {
			Introduced *string `json:"introduced"`
			Fixed      *string `json:"fixed"`
		} `json:"ranges"`
		Severity     int64  `json:"severity"`
		Likelihood   int64  `json:"likelihood"`
		PublishedDay int64  `json:"published_day"`
		ExploitedDay *int64 `json:"exploited_day"`
	} `json:"advisories"`
	Exposures []struct {
		DeploymentID string `json:"deployment_id"`
		AdvisoryID   string `json:"advisory_id"`
		Package      string `json:"package"`
		OpenedDay    int64  `json:"opened_day"`
		FixBy        int64  `json:"fix_by"`
	} `json:"exposures"`
}

type upgrade struct {
	DeploymentID string `json:"deployment_id"`
	Package      string `json:"package"`
	Version      string `json:"version"`
}

func main() {
	lines := bufio.NewScanner(os.Stdin)
	lines.Buffer(nil, 1<<26)
	out := json.NewEncoder(os.Stdout)
	for lines.Scan() {
		var req request
		if err := json.Unmarshal(lines.Bytes(), &req); err != nil {
			fail(err)
		}
		policy := planner.Plan
		if req.Policy == "starting" {
			policy = planner.StartingPolicy
		}
		upgrades := []upgrade{}
		for _, u := range policy(input(&req)) {
			upgrades = append(upgrades, upgrade{u.DeploymentID, u.Package, u.Version.String()})
		}
		if err := out.Encode(upgrades); err != nil {
			fail(err)
		}
	}
	if err := lines.Err(); err != nil {
		fail(err)
	}
}

func input(req *request) planner.Input {
	in := planner.Input{Day: req.Day, Slots: req.Slots, Releases: map[string][]planner.Release{}}
	for _, d := range req.Deployments {
		packages := map[string]version.Version{}
		for name, v := range d.Packages {
			packages[name] = parse(v)
		}
		in.Deployments = append(in.Deployments, planner.Deployment{
			ID: d.ID, Criticality: d.Criticality, Windows: d.Windows, Packages: packages,
		})
	}
	for pkg, releases := range req.Releases {
		for _, r := range releases {
			in.Releases[pkg] = append(in.Releases[pkg], planner.Release{Version: parse(r.Version), Day: r.Day})
		}
	}
	for _, a := range req.Advisories {
		var ranges []version.Range
		for _, r := range a.Ranges {
			ranges = append(ranges, version.Range{Introduced: bound(r.Introduced), Fixed: bound(r.Fixed)})
		}
		in.Advisories = append(in.Advisories, planner.Advisory{
			ID: a.ID, Package: a.Package, Ranges: ranges, Severity: a.Severity,
			Likelihood: a.Likelihood, PublishedDay: a.PublishedDay, ExploitedDay: a.ExploitedDay,
		})
	}
	for _, e := range req.Exposures {
		in.Exposures = append(in.Exposures, planner.Exposure{
			DeploymentID: e.DeploymentID, AdvisoryID: e.AdvisoryID, Package: e.Package,
			OpenedDay: e.OpenedDay, FixBy: e.FixBy,
		})
	}
	return in
}

func parse(s string) version.Version {
	v, err := version.Parse(s)
	if err != nil {
		fail(err)
	}
	return v
}

func bound(s *string) *version.Version {
	if s == nil {
		return nil
	}
	v := parse(*s)
	return &v
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "planbridge:", err)
	os.Exit(1)
}
