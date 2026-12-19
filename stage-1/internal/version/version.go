// Package version implements the versions and ranges of the specification (§3).
package version

import (
	"cmp"
	"errors"
	"strconv"
	"strings"
)

// maxDigits bounds each component of a version.
const maxDigits = 9

var errInvalid = errors.New("version must be MAJOR.MINOR.PATCH")

// Version is a MAJOR.MINOR.PATCH version.
type Version struct{ Major, Minor, Patch int64 }

// Parse accepts exactly three dot-separated non-negative integers of at most
// nine ASCII digits each, without leading zeros.
func Parse(s string) (Version, error) {
	var parts [3]int64
	rest := s
	for i := range parts {
		digits, tail, dotted := strings.Cut(rest, ".")
		// The first two components are followed by a dot, the last by nothing.
		if dotted != (i < len(parts)-1) {
			return Version{}, errInvalid
		}
		n, ok := component(digits)
		if !ok {
			return Version{}, errInvalid
		}
		parts[i], rest = n, tail
	}
	return Version{parts[0], parts[1], parts[2]}, nil
}

func component(s string) (int64, bool) {
	if len(s) == 0 || len(s) > maxDigits || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	var n int64
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int64(s[i]-'0')
	}
	return n, true
}

// Compare returns -1, 0 or +1 as v is older than, equal to or newer than o.
func (v Version) Compare(o Version) int {
	return cmp.Or(
		cmp.Compare(v.Major, o.Major),
		cmp.Compare(v.Minor, o.Minor),
		cmp.Compare(v.Patch, o.Patch),
	)
}

// String returns the MAJOR.MINOR.PATCH form.
func (v Version) String() string {
	return strconv.FormatInt(v.Major, 10) + "." +
		strconv.FormatInt(v.Minor, 10) + "." +
		strconv.FormatInt(v.Patch, 10)
}

// Range is the half-open interval [Introduced, Fixed). A nil end is unbounded.
type Range struct{ Introduced, Fixed *Version }

// Contains reports whether v is inside the range.
func (r Range) Contains(v Version) bool {
	return (r.Introduced == nil || v.Compare(*r.Introduced) >= 0) &&
		(r.Fixed == nil || v.Compare(*r.Fixed) < 0)
}

// Inside reports whether v is inside any of the ranges.
func Inside(v Version, rs []Range) bool {
	for _, r := range rs {
		if r.Contains(v) {
			return true
		}
	}
	return false
}
