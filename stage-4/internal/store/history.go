package store

import (
	"cmp"
	"slices"
	"sort"
	"sync"

	"exposure/internal/version"
)

// history is what a deployment has been, one entry per day that changed it.
// Together with the advisories it says which exposures were open at the end of
// any day, and since when.
type history struct {
	scans    []scanDay  // by day
	settings []setting  // by day
	openings []openings // by advisory id

	// packed is the history as an export writes it, until it changes again.
	packed string
}

type scanDay struct {
	day  int64
	list *install // what the day's last scan reported
}

type setting struct {
	Day         int64   `json:"day"`
	Criticality int64   `json:"criticality"`
	Windows     []int64 `json:"windows"`
}

// openings are the days on which an exposure to one advisory opened.
type openings struct {
	Advisory string  `json:"advisory_id"`
	Days     []int64 `json:"days"`

	of *advisory // the one Advisory names
}

func (h *history) scanned(day int64, list *install) {
	h.packed = ""
	if n := len(h.scans); n > 0 && h.scans[n-1].day == day {
		h.scans[n-1].list = list
		return
	}
	h.scans = append(h.scans, scanDay{day, list})
}

func (h *history) changed(day, criticality int64, windows []int64) {
	h.packed = ""
	entry := setting{day, criticality, windows}
	if n := len(h.settings); n > 0 && h.settings[n-1].Day == day {
		h.settings[n-1] = entry
		return
	}
	h.settings = append(h.settings, entry)
}

func (h *history) opened(a *advisory, day int64) {
	i, known := slices.BinarySearchFunc(h.openings, a.doc.ID, func(o openings, id string) int {
		return cmp.Compare(o.Advisory, id)
	})
	if !known {
		h.openings = slices.Insert(h.openings, i, openings{Advisory: a.doc.ID, of: a})
	}
	// An exposure that closed and opened again on one day is one opening.
	if days := h.openings[i].Days; len(days) == 0 || days[len(days)-1] != day {
		h.openings[i].Days = append(days, day)
		h.packed = ""
	}
}

// standing is a deployment as it stood at the end of a day.
type standing struct {
	criticality int64
	windows     []int64
	installed   *install // nil when it had not been scanned
	lastScan    *int64
	exposures   []exposure // by advisory id
}

// isPast reports whether asOf names a day before the current one.
func (s *State) isPast(asOf *int64) bool { return asOf != nil && *asOf < s.Day }

// at returns the deployment as it stood at the end of asOf, or as it stands.
func (s *State) at(d *deployment, asOf *int64) standing {
	if !s.isPast(asOf) {
		return standing{d.criticality, d.windows, d.installed, d.lastScan, d.exposures}
	}
	then := d.history.before(*asOf)
	if then.installed != nil {
		d.history.openOn(*asOf, then.installed.packages(), func(_ *advisory, e exposure) {
			then.exposures = append(then.exposures, e)
		})
	}
	return then
}

// before returns how the deployment stood at the end of day, without its
// exposures.
func (h *history) before(day int64) standing {
	var then standing
	if i := sort.Search(len(h.settings), func(i int) bool { return h.settings[i].Day > day }); i > 0 {
		then.criticality, then.windows = h.settings[i-1].Criticality, h.settings[i-1].Windows
	}
	if i := sort.Search(len(h.scans), func(i int) bool { return h.scans[i].day > day }); i > 0 {
		scan := h.scans[i-1]
		then.installed, then.lastScan = scan.list, &scan.day
	}
	return then
}

// openOn calls found, by advisory id, for each exposure that was open at the end
// of day, when the deployment was running these versions.
func (h *history) openOn(day int64, running map[version.Package]version.Version, found func(*advisory, exposure)) {
	for i := range h.openings {
		o := &h.openings[i]
		if o.of.doc.PublishedDay > day {
			continue
		}
		if v, runs := running[o.of.pkg]; !o.of.covers(v, runs) {
			continue
		}
		// It was open then, since the latest day it had opened by then.
		if n, _ := slices.BinarySearch(o.Days, day+1); n > 0 {
			found(o.of, o.of.open(o.Days[n-1]))
		}
	}
}

// pastCache keeps the summaries of days gone by, which nothing can change.
type pastCache struct {
	summaries sync.Map // day to Summary
}
