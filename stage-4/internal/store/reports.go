package store

import (
	"slices"
	"sort"
)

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
	// AsOf asks for the exposures open at the end of that day, and not now,
	// and Known with it for what was known of that day at the end of a later one.
	AsOf, Known *int64
}

// Since is the first day the past can be read for.
func (s *State) Since() int64 { return s.since }

// Exposures returns a page of open exposures in deployment then advisory order,
// and whether more follow it.
func (s *State) Exposures(q ExposureQuery) (page []Exposure, more bool) {
	page = []Exposure{}
	r := s.reading(q.AsOf, q.Known)
	first, _ := slices.BinarySearch(s.deploymentIDs, q.AfterDeployment)
	for _, id := range s.deploymentIDs[first:] {
		d := s.deployments[id]
		if (q.Team != "" && d.team != q.Team) || (q.Deployment != "" && id != q.Deployment) {
			continue
		}
		then := s.at(d, r)
		list := then.exposures
		if id == q.AfterDeployment {
			i, found := findExposure(list, q.AfterAdvisory)
			if found {
				i++
			}
			list = list[i:]
		}
		for _, e := range list {
			if q.Ecosystem != "" && string(e.of.pkg.Ecosystem) != q.Ecosystem {
				continue
			}
			if len(page) == q.Limit {
				return page, true
			}
			page = append(page, s.exposureView(id, then, e, r))
		}
	}
	return page, false
}

// reading is what a read describes: the end of a day, as far as it was known at
// the end of day known.
type reading struct {
	day, known int64
	moment     int // of the advisories once day was over
	past       bool
}

// reading takes the day asked for, by default the highest accepted one, and the
// day of knowledge, by default the same.
func (s *State) reading(asOf, known *int64) reading {
	if asOf == nil || *asOf >= s.Day {
		return reading{day: s.Day, known: s.Day, moment: len(s.changes)}
	}
	r := reading{day: *asOf, known: s.Day, moment: s.momentAfter(*asOf), past: true}
	if known != nil {
		r.known = *known
	}
	return r
}

// standing is a deployment as it stood at the end of a day.
type standing struct {
	criticality int64
	windows     []int64
	installed   *install // nil when it had not been scanned
	lastScan    *int64
	exposures   []exposure // by advisory id
}

// at returns the deployment as the reading has it.
func (s *State) at(d *deployment, r reading) standing {
	if !r.past {
		return standing{d.criticality, d.windows, d.installed, d.lastScan, d.exposures}
	}
	then := d.history.before(r)
	if then.installed != nil {
		d.history.openOn(r, then.installed, make([]*component, len(s.installs.numbers)), func(_ *advisory, e exposure) {
			then.exposures = append(then.exposures, e)
		})
	}
	return then
}

// before returns how the deployment stood in a past reading, without its
// exposures.
func (h *history) before(r reading) standing {
	var then standing
	if i := sort.Search(len(h.settings), func(i int) bool { return h.settings[i].Day > r.day }); i > 0 {
		then.criticality, then.windows = h.settings[i-1].Criticality, h.settings[i-1].Windows
	}
	if scan, ok := h.lastScan(r.day, r.known); ok {
		then.installed, then.lastScan = scan.list, &scan.day
	}
	return then
}

func (s *State) exposureView(deploymentID string, then standing, e exposure, r reading) Exposure {
	a := e.of
	terms := a.termsAt(r.moment)
	version, _ := then.installed.version(a.pkg)
	via := s.via(then.installed, a.pkg)
	if via == nil {
		via = []string{}
	}
	fixBy := e.Opened + fixDays(terms.severity)
	accepted := s.AcceptedUntil(deploymentID, e.Advisory, r.day, r.known)
	return Exposure{
		DeploymentID:  deploymentID,
		AdvisoryID:    e.Advisory,
		Ecosystem:     a.doc.Ecosystem,
		Package:       a.doc.Package,
		Version:       version.String(),
		OpenedDay:     e.Opened,
		FixBy:         fixBy,
		Exploited:     a.exploitedBy(r.day, r.known),
		Overdue:       accepted == nil && r.day > fixBy,
		Via:           via,
		AcceptedUntil: accepted,
	}
}

// Summary counts and weighs the exposures open in a reading of the fleet; asOf
// and known are as in an ExposureQuery.
func (s *State) Summary(asOf, known *int64) Summary {
	r := s.reading(asOf, known)
	if r.past {
		return s.count(r)
	}
	// Many reads ask for it between two changes, some beside a plan.
	if kept := s.today.Load(); kept != nil {
		return *kept
	}
	sum := s.count(r)
	s.today.Store(&sum)
	return sum
}

// count works out the summary of a reading.
func (s *State) count(r reading) Summary {
	sum := Summary{Day: r.day}
	var criticality int64 // of the deployment being counted
	add := func(e exposure, severity int64, accepted bool) {
		weight := criticality * severity
		sum.OpenExposures++
		if e.of.exploitedBy(r.day, r.known) {
			sum.ExploitedOpen++
			weight *= exploitedFactor
		}
		switch {
		case accepted:
			weight = 0 // still open, and no risk
		case r.day > e.Opened+fixDays(severity):
			sum.Overdue++
			weight *= overdueFactor
		}
		sum.Risk += weight
	}
	var acceptedOf map[string][]reach                       // the same deployment's acceptances
	byNumber := make([]*component, len(s.installs.numbers)) // for openOn
	past := func(a *advisory, e exposure) {
		terms := a.termsAt(r.moment)
		accepted := false
		if acceptedOf != nil {
			_, accepted = covered(acceptedOf[e.Advisory], r.day, r.known)
		}
		add(e, terms.severity, accepted)
	}
	for _, d := range s.deployments {
		if !r.past {
			criticality = d.criticality
			for _, e := range d.exposures {
				// No acceptance is made from a day later than the highest.
				add(e, e.of.doc.Severity, e.accepted >= r.day)
			}
			continue
		}
		// Counted as they are found, since no list of them is wanted.
		then := d.history.before(r)
		if then.installed != nil {
			criticality = then.criticality
			acceptedOf = s.acceptances.byDeployment[d.id]
			d.history.openOn(r, then.installed, byNumber, past)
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
	return d.document(s.at(d, s.reading(asOf, nil))), true
}

func (d *deployment) document(then standing) Deployment {
	running := []Package{}
	if then.installed != nil {
		for _, c := range then.installed.parts {
			running = append(running, Package{string(c.pkg.Ecosystem), c.pkg.Name, c.version.String()})
		}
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
