// Command planbridge runs the planner over JSON lines, so that tools/quarters.py
// can play whole quarters without a running service. Each input line is a
// request; each output line is the upgrades of its plan.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"exposure/internal/planner"
	"exposure/internal/version"
)

// Packages are written "<ecosystem>/<name>", as the simulator writes them.
type request struct {
	Policy      string `json:"policy"` // "plan" or "starting"
	Day         int64  `json:"day"`
	Slots       int64  `json:"slots"`
	Deployments []struct {
		ID          string            `json:"deployment_id"`
		Team        string            `json:"team_id"`
		LastScan    *int64            `json:"last_scan_day"`
		Criticality int64             `json:"criticality"`
		Windows     []int64           `json:"windows"`
		Freezes     [][2]int64        `json:"freezes"`
		Packages    map[string]string `json:"packages"`
	} `json:"deployments"`
	Releases map[string][]struct {
		Version  string `json:"version"`
		Day      int64  `json:"day"`
		Yanked   bool   `json:"yanked"`
		Requires []struct {
			Package string `json:"package"`
			Range   span   `json:"range"`
		} `json:"requires"`
	} `json:"releases"`
	Advisories []struct {
		ID           string `json:"advisory_id"`
		Package      string `json:"package"`
		Ranges       []span `json:"ranges"`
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
		// AcceptedUntil is set when an acceptance covers the plan's day.
		AcceptedUntil *int64 `json:"accepted_until"`
	} `json:"exposures"`
	// Attempts are the upgrades of the plans of the last 28 days.
	Attempts []struct {
		Day          int64  `json:"day"`
		DeploymentID string `json:"deployment_id"`
		Package      string `json:"package"`
		Version      string `json:"version"`
	} `json:"attempts"`
}

// span is a range of versions as the specification writes it.
type span struct {
	Introduced *string `json:"introduced"`
	Fixed      *string `json:"fixed"`
}

type upgrade struct {
	DeploymentID string `json:"deployment_id"`
	Ecosystem    string `json:"ecosystem"`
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
			upgrades = append(upgrades, upgrade{u.DeploymentID, string(u.Package.Ecosystem), u.Package.Name, u.Version.String()})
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
	in := planner.Input{Day: req.Day, Slots: req.Slots, Releases: map[version.Package][]planner.Release{}}
	for _, d := range req.Deployments {
		packages := map[version.Package]version.Version{}
		for key, v := range d.Packages {
			p := pkg(key)
			packages[p] = parse(p, v)
		}
		var freezes []planner.Freeze
		for _, f := range d.Freezes {
			freezes = append(freezes, planner.Freeze{From: f[0], Until: f[1]})
		}
		in.Deployments = append(in.Deployments, planner.Deployment{
			ID: d.ID, Team: d.Team, LastScan: d.LastScan,
			Criticality: d.Criticality, Windows: d.Windows, Freezes: freezes, Packages: packages,
		})
	}
	for key, releases := range req.Releases {
		p := pkg(key)
		for _, r := range releases {
			release := planner.Release{Version: parse(p, r.Version), Day: r.Day, Yanked: r.Yanked}
			for _, asked := range r.Requires {
				on := pkg(asked.Package)
				release.Requires = append(release.Requires, planner.Requirement{Package: on, Range: rangeOf(on, asked.Range)})
			}
			in.Releases[p] = append(in.Releases[p], release)
		}
	}
	for _, a := range req.Advisories {
		p := pkg(a.Package)
		var ranges []version.Range
		for _, r := range a.Ranges {
			ranges = append(ranges, rangeOf(p, r))
		}
		in.Advisories = append(in.Advisories, planner.Advisory{
			ID: a.ID, Package: p, Ranges: ranges, Severity: a.Severity,
			Likelihood: a.Likelihood, PublishedDay: a.PublishedDay, ExploitedDay: a.ExploitedDay,
		})
	}
	for _, e := range req.Exposures {
		in.Exposures = append(in.Exposures, planner.Exposure{
			DeploymentID: e.DeploymentID, AdvisoryID: e.AdvisoryID, Package: pkg(e.Package),
			OpenedDay: e.OpenedDay, FixBy: e.FixBy, AcceptedUntil: e.AcceptedUntil,
		})
	}
	for _, a := range req.Attempts {
		p := pkg(a.Package)
		in.Attempts = append(in.Attempts, planner.Attempt{
			Day: a.Day, DeploymentID: a.DeploymentID, Package: p, Version: parse(p, a.Version),
		})
	}
	return in
}

func pkg(key string) version.Package {
	ecosystem, name, _ := strings.Cut(key, "/")
	e, err := version.ParseEcosystem(ecosystem)
	if err != nil {
		fail(err)
	}
	return version.Package{Ecosystem: e, Name: name}
}

func parse(p version.Package, s string) version.Version {
	v, err := version.Parse(p.Ecosystem, s)
	if err != nil {
		fail(err)
	}
	return v
}

func rangeOf(p version.Package, s span) version.Range {
	return version.Range{Introduced: bound(p, s.Introduced), Fixed: bound(p, s.Fixed)}
}

func bound(p version.Package, s *string) *version.Version {
	if s == nil {
		return nil
	}
	v := parse(p, *s)
	return &v
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "planbridge:", err)
	os.Exit(1)
}
