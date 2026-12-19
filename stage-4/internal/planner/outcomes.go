package planner

import (
	"math"

	"exposure/internal/version"
)

// An upgrade of an earlier plan that no scan shows either failed or has not been
// reported yet: a team may carry nothing out, and a scan may arrive up to
// reportDays late. How likely each is, is estimated from what the attempts and
// the scans of the last weeks show. The priors are weak, so that a few weeks of
// plans outweigh them.
const (
	reportDays = 14 // the most a scan may lag

	// Of the upgrades asked for, those not carried out: priorFailed out of
	// priorOutcomes before anything is seen.
	priorFailed, priorOutcomes = 1.0, 4.0
	// Of the upgrades carried out, those reported late, and the weight of that.
	priorLate, priorLateWeight = 0.2, 3.0
	// The chance that a team carries nothing out on a given day, and that one
	// which did so is still doing it a day later.
	priorBlocked, blockedLasts = 0.05, 0.7
)

// pending is an upgrade that may have run without the service having heard.
type pending struct {
	version version.Version // the newest asked for and not seen
	chance  float64         // that the deployment runs it or newer
}

// outcomes is what the plan believes of the upgrades asked for earlier.
type outcomes struct {
	pending map[pair]pending
	blocked map[string]float64 // by team, the chance that it carries nothing out today
}

// verdict is what the scans say about one upgrade asked for.
type verdict int

const (
	arrived verdict = iota // the deployment runs it, or something newer
	absent                 // a later scan shows the deployment without it
	unheard                // neither
)

type tried struct {
	Attempt
	age  int64
	team string
	verdict
}

// odds are the rates estimated from the attempts.
type odds struct{ failed, late float64 }

// unseen is the chance that an upgrade asked for age days ago, by a team that
// was at work, has not been seen.
func (o odds) unseen(age int64) float64 { return o.failed + o.pendingReport(age) }

// pendingReport is the chance that it was carried out and its report is still to
// come, with the lag of a late one anywhere up to the most.
func (o odds) pendingReport(age int64) float64 {
	return (1 - o.failed) * o.late * float64(max(0, reportDays+1-age)) / reportDays
}

func newOutcomes(in *Input) outcomes {
	attempts := judge(in)
	rates := estimate(attempts)
	return outcomes{pending: pendingUpgrades(attempts, rates), blocked: blockedTeams(in.Day, attempts, rates)}
}

func judge(in *Input) []tried {
	deployments := make(map[string]*Deployment, len(in.Deployments))
	for i := range in.Deployments {
		deployments[in.Deployments[i].ID] = &in.Deployments[i]
	}
	var all []tried
	for _, a := range in.Attempts {
		d, ok := deployments[a.DeploymentID]
		if !ok || a.Day >= in.Day {
			continue
		}
		j := tried{Attempt: a, age: in.Day - a.Day, team: d.Team, verdict: unheard}
		if running, runs := d.Packages[a.Package]; runs && running.Compare(a.Version) >= 0 {
			j.verdict = arrived
		} else if d.LastScan != nil && *d.LastScan > a.Day {
			j.verdict = absent
		}
		all = append(all, j)
	}
	return all
}

// estimate works out the rates: failures from the attempts whose end is known,
// which includes those too old for a report still to come, and late reports
// from how many more of the recent ones are unheard of than failures explain.
func estimate(attempts []tried) odds {
	failed, known := priorFailed, priorOutcomes
	for _, a := range attempts {
		if a.verdict != unheard || a.age > reportDays {
			known++
			if a.verdict != arrived {
				failed++
			}
		}
	}
	rates := odds{failed: failed / known}
	var silent, lag float64
	for _, a := range attempts {
		if a.age > reportDays {
			continue
		}
		if a.verdict == unheard {
			silent++
		}
		silent -= rates.failed
		lag += odds{failed: rates.failed, late: 1}.pendingReport(a.age)
	}
	rates.late = min(1, max(0, silent+priorLate*priorLateWeight)/(lag+priorLateWeight))
	return rates
}

// pendingUpgrades weighs, for each package of a deployment with upgrades unheard
// of, that all of them failed against that the first one carried out is still to
// be reported.
func pendingUpgrades(attempts []tried, rates odds) map[pair]pending {
	type chain struct {
		newest          version.Version
		allFailed, done float64
	}
	chains := map[pair]chain{}
	for _, a := range attempts { // by day, oldest first
		if a.verdict != unheard {
			continue
		}
		key := pair{a.DeploymentID, a.Package}
		c, ok := chains[key]
		if !ok {
			c.newest, c.allFailed = a.Version, 1
		}
		if c.newest.Compare(a.Version) < 0 {
			c.newest = a.Version
		}
		c.done += c.allFailed * rates.pendingReport(a.age)
		c.allFailed *= rates.failed
		chains[key] = c
	}
	found := make(map[pair]pending, len(chains))
	for key, c := range chains {
		if c.done > 0 {
			found[key] = pending{c.newest, c.done / (c.done + c.allFailed)}
		}
	}
	return found
}

// blockedTeams looks at the last plan that asked each team for anything. If
// nothing of it has been heard of, the team may be carrying nothing out, the
// more likely the more deployments that was; and that fades day by day.
func blockedTeams(day int64, attempts []tried, rates odds) map[string]float64 {
	type asked struct {
		day    int64
		unseen map[string]bool // deployments
		heard  bool
	}
	last := map[string]*asked{}
	for _, a := range attempts { // by day, oldest first
		t := last[a.team]
		if t == nil || t.day < a.Day {
			t = &asked{day: a.Day, unseen: map[string]bool{}}
			last[a.team] = t
		}
		if a.verdict == arrived {
			t.heard = true
		} else {
			t.unseen[a.DeploymentID] = true
		}
	}
	found := map[string]float64{}
	for team, t := range last {
		if t.heard {
			continue
		}
		atWork := (1 - priorBlocked) * math.Pow(rates.unseen(day-t.day), float64(len(t.unseen)))
		found[team] = priorBlocked / (priorBlocked + atWork) * math.Pow(blockedLasts, float64(day-t.day))
	}
	return found
}
