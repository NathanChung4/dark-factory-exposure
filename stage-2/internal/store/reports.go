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
}

// Exposures returns a page of open exposures in deployment then advisory order,
// and whether more follow it.
func (s *State) Exposures(q ExposureQuery) (page []Exposure, more bool) {
	page = []Exposure{}
	first, _ := slices.BinarySearch(s.deploymentIDs, q.AfterDeployment)
	for _, id := range s.deploymentIDs[first:] {
		d := s.deployments[id]
		if (q.Team != "" && d.team != q.Team) || (q.Deployment != "" && id != q.Deployment) {
			continue
		}
		list := d.exposures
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
			page = append(page, s.exposureView(d, e))
		}
	}
	return page, false
}

func (s *State) exposureView(d *deployment, e exposure) Exposure {
	a := s.advisories[e.Advisory]
	return Exposure{
		DeploymentID: d.id,
		AdvisoryID:   e.Advisory,
		Ecosystem:    a.doc.Ecosystem,
		Package:      a.doc.Package,
		Version:      d.packages[a.pkg].String(),
		OpenedDay:    e.Opened,
		FixBy:        e.FixBy,
		Exploited:    a.doc.ExploitedDay != nil,
		Overdue:      s.Day > e.FixBy,
	}
}

// Summary counts and weighs the open exposures on the highest accepted day.
func (s *State) Summary() Summary {
	sum := Summary{Day: s.Day}
	for _, d := range s.deployments {
		for _, e := range d.exposures {
			a := s.advisories[e.Advisory]
			weight := d.criticality * a.doc.Severity
			sum.OpenExposures++
			// A flag's day is an accepted day, so it is never ahead of s.Day.
			if a.doc.ExploitedDay != nil {
				sum.ExploitedOpen++
				weight *= exploitedFactor
			}
			if s.Day > e.FixBy {
				sum.Overdue++
				weight *= overdueFactor
			}
			sum.Risk += weight
		}
	}
	return sum
}
