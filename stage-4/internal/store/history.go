package store

import (
	"cmp"
	"math"
	"slices"
	"sort"
)

// forever is a day of knowledge that leaves nothing out.
const forever = math.MaxInt64

// history is what a deployment has been. Together with the advisories it says
// which exposures were open at the end of any day, and since when, as far as
// was known at the end of any later day.
type history struct {
	scans    []scanned  // by day, then in the order accepted
	settings []setting  // by day, one for each day that changed them
	openings []openings // by advisory id

	// packed is the history as an export writes it, until it changes again.
	packed string
}

// scanned is one accepted scan.
type scanned struct {
	day     int64
	learned int64 // highest day accepted once the scan was
	moment  int   // of the advisories when it was accepted
	list    *install
}

// follows reports whether the scan comes after the change to the advisories
// that is made at the given moment.
func (scan scanned) follows(c change, moment int) bool {
	return c.day < scan.day || (c.day == scan.day && moment < scan.moment)
}

type setting struct {
	Day         int64   `json:"day"`
	Criticality int64   `json:"criticality"`
	Windows     []int64 `json:"windows"`
}

// openings are the days on which a run of exposure to one advisory began. A
// late scan can move them, and what was known before it is kept.
type openings struct {
	Advisory string `json:"advisory_id"`
	// Days are those known from the day itself on, and still.
	Days []int64 `json:"days"`
	// Revised are the others, as day, from and until: known at the end of the
	// days from from up to but not including until.
	Revised [][3]int64 `json:"revised,omitempty"`

	of *advisory // the one Advisory names
}

// insert puts the scan after every other of its day or an earlier one, and
// returns its position.
func (h *history) insert(scan scanned) int {
	h.packed = ""
	at := h.scansBy(scan.day)
	h.scans = slices.Insert(h.scans, at, scan)
	return at
}

// scansBy counts the scans of day and earlier days.
func (h *history) scansBy(day int64) int {
	return sort.Search(len(h.scans), func(i int) bool { return h.scans[i].day > day })
}

// lastScan returns what the deployment ran at the end of day, as far as was
// known at the end of day known.
func (h *history) lastScan(day, known int64) (scanned, bool) {
	for i := h.scansBy(day) - 1; i >= 0; i-- {
		if h.scans[i].learned <= known {
			return h.scans[i], true
		}
	}
	return scanned{}, false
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

// opening returns the openings of one advisory, adding them if there are none.
func (h *history) opening(a *advisory) *openings {
	i, known := slices.BinarySearchFunc(h.openings, a.doc.ID, func(o openings, id string) int {
		return cmp.Compare(o.Advisory, id)
	})
	if !known {
		h.openings = slices.Insert(h.openings, i, openings{Advisory: a.doc.ID, Days: []int64{}, of: a})
	}
	return &h.openings[i]
}

// start records, as learned at the end of day learned, that a run began on day.
func (h *history) start(a *advisory, day, learned int64) {
	o := h.opening(a)
	if o.has(day) {
		return // a run that ended and began again on one day is one opening
	}
	h.packed = ""
	if learned == day {
		i, _ := slices.BinarySearch(o.Days, day)
		o.Days = slices.Insert(o.Days, i, day)
		return
	}
	o.Revised = append(o.Revised, [3]int64{day, learned, forever})
}

// redo makes the runs that began after day those given, as learned at the end
// of day learned.
func (h *history) redo(day int64, runs []run, learned int64) {
	wanted := make(map[run]bool, len(runs))
	for _, r := range runs {
		wanted[r] = true
	}
	for i := range h.openings {
		o := &h.openings[i]
		for _, begun := range o.after(day) {
			if !wanted[run{o.of, begun}] {
				o.retract(begun, learned)
				h.packed = ""
			}
		}
	}
	for _, r := range runs {
		h.start(r.of, r.day, learned)
	}
}

// has reports whether a run is now known to have begun on day.
func (o *openings) has(day int64) bool {
	if _, ok := slices.BinarySearch(o.Days, day); ok {
		return true
	}
	return slices.ContainsFunc(o.Revised, func(r [3]int64) bool { return r[0] == day && r[2] == forever })
}

// after returns the days later than day on which a run is now known to begin.
func (o *openings) after(day int64) []int64 {
	i, _ := slices.BinarySearch(o.Days, day+1)
	found := slices.Clone(o.Days[i:])
	for _, r := range o.Revised {
		if r[0] > day && r[2] == forever {
			found = append(found, r[0])
		}
	}
	return found
}

// retract records that from the end of day at on, no run is known to have begun
// on day, which one was.
func (o *openings) retract(day, at int64) {
	if i, ok := slices.BinarySearch(o.Days, day); ok {
		o.Days = slices.Delete(o.Days, i, i+1)
		if at > day {
			o.Revised = append(o.Revised, [3]int64{day, day, at})
		}
		return
	}
	i := slices.IndexFunc(o.Revised, func(r [3]int64) bool { return r[0] == day && r[2] == forever })
	if o.Revised[i][1] < at {
		o.Revised[i][2] = at
	} else {
		o.Revised = slices.Delete(o.Revised, i, i+1)
	}
}

// latest returns the last day, up to day, on which a run was known at the end of
// day known to have begun. known is at least day.
func (o *openings) latest(day, known int64) (int64, bool) {
	latest := int64(-1)
	if i, _ := slices.BinarySearch(o.Days, day+1); i > 0 {
		latest = o.Days[i-1]
	}
	for _, r := range o.Revised {
		if r[0] <= day && r[0] > latest && r[1] <= known && known < r[2] {
			latest = r[0]
		}
	}
	return latest, latest >= 0
}

// openOn calls found, by advisory id, for each exposure open in the reading of a
// deployment that then ran the list. byNumber has a nil for every package, and
// has again when openOn returns.
func (h *history) openOn(r reading, list *install, byNumber []*component, found func(*advisory, exposure)) {
	for _, c := range list.parts {
		byNumber[c.number] = c
	}
	for i := range h.openings {
		o := &h.openings[i]
		if c := byNumber[o.of.number]; c == nil || !o.of.covers(r.moment, c.version, true) {
			continue
		}
		if opened, ok := o.latest(r.day, r.known); ok {
			found(o.of, exposure{Advisory: o.Advisory, Opened: opened, of: o.of, accepted: -1})
		}
	}
	for _, c := range list.parts {
		byNumber[c.number] = nil
	}
}
