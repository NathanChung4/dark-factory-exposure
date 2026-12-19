package store

import "slices"

// Weight factors of the specification (§11).
const (
	exploitedFactor = 10
	overdueFactor   = 5
)

// ExposureQuery selects a page of open exposures. Empty strings select all.
type ExposureQuery struct {
	Team       string // only this team's deployments
	Deployment string // only this deployment
	Ecosystem  string // only packages of this ecosystem
	// AfterDeployment and AfterAdvisory name the position the page follows.
	AfterDeployment, AfterAdvisory string
	Limit                          int
	// AsOf asks for the exposures open at the end of that day, and not now.
	AsOf *int64
}

// Since is the first day the past can be read for.
func (s *State) Since() int64 { return s.since }

// Exposures returns a page of open exposures in deployment then advisory order,
// and whether more follow it.
func (s *State) Exposures(q ExposureQuery) (page []Exposure, more bool) {
	page = []Exposure{}
	day := s.day(q.AsOf)
	first, _ := slices.BinarySearch(s.deploymentIDs, q.AfterDeployment)
	for _, id := range s.deploymentIDs[first:] {
		d := s.deployments[id]
		if (q.Team != "" && d.team != q.Team) || (q.Deployment != "" && id != q.Deployment) {
			continue
		}
		then := s.at(d, q.AsOf)
		list := then.exposures
		if id == q.AfterDeployment {
			i, found := findExposure(list, q.AfterAdvisory)
			if found {
				i++
			}
			list = list[i:]
		}
		for _, e := range list {
			if q.Ecosystem != "" && string(s.advisories[e.Advisory].pkg.Ecosystem) != q.Ecosystem {
				continue
			}
			if len(page) == q.Limit {
				return page, true
			}
			page = append(page, s.exposureView(id, then, e, day))
		}
	}
	return page, false
}

// day is the day a read describes.
func (s *State) day(asOf *int64) int64 {
	if asOf != nil {
		return *asOf
	}
	return s.Day
}

// exploitedBy reports whether the advisory had been flagged by the end of day.
func (a *advisory) exploitedBy(day int64) bool {
	return a.doc.ExploitedDay != nil && *a.doc.ExploitedDay <= day
}

func (s *State) exposureView(deploymentID string, then standing, e exposure, day int64) Exposure {
	a := s.advisories[e.Advisory]
	via := s.viaOf(then.installed)[a.pkg]
	if via == nil {
		via = []string{}
	}
	return Exposure{
		DeploymentID: deploymentID,
		AdvisoryID:   e.Advisory,
		Ecosystem:    a.doc.Ecosystem,
		Package:      a.doc.Package,
		Version:      then.installed.packages[a.pkg].String(),
		OpenedDay:    e.Opened,
		FixBy:        e.FixBy,
		Exploited:    a.exploitedBy(day),
		Overdue:      day > e.FixBy,
		Via:          via,
	}
}

// Summary counts and weighs the exposures open at the end of a day, by default
// the highest accepted one.
func (s *State) Summary(asOf *int64) Summary {
	if !s.isPast(asOf) {
		return s.summarize(nil)
	}
	if kept, ok := s.past.summaries.Load(*asOf); ok {
		return kept.(Summary)
	}
	sum := s.summarize(asOf)
	s.past.summaries.Store(*asOf, sum)
	return sum
}

func (s *State) summarize(asOf *int64) Summary {
	day := s.day(asOf)
	sum := Summary{Day: day}
	for _, d := range s.deployments {
		then := s.at(d, asOf)
		for _, e := range then.exposures {
			a := s.advisories[e.Advisory]
			weight := then.criticality * a.doc.Severity
			sum.OpenExposures++
			if a.exploitedBy(day) {
				sum.ExploitedOpen++
				weight *= exploitedFactor
			}
			if day > e.FixBy {
				sum.Overdue++
				weight *= overdueFactor
			}
			sum.Risk += weight
		}
	}
	return sum
}

// Deployment returns the record of a deployment at the end of a day, by default
// as it stands.
func (s *State) Deployment(id string, asOf *int64) (Deployment, bool) {
	d, ok := s.deployments[id]
	if !ok {
		return Deployment{}, false
	}
	return d.document(s.at(d, asOf)), true
}

func (d *deployment) document(then standing) Deployment {
	var running []Package
	if then.installed != nil {
		for _, id := range sortedPackages(then.installed.packages) {
			running = append(running, Package{string(id.Ecosystem), id.Name, then.installed.packages[id].String()})
		}
	}
	if running == nil {
		running = []Package{}
	}
	return Deployment{
		DeploymentID: d.id,
		TeamID:       d.team,
		Criticality:  then.criticality,
		Windows:      then.windows,
		Packages:     running,
		LastScanDay:  then.lastScan,
	}
}
