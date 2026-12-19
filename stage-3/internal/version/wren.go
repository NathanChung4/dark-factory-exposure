package version

import "strings"

// The bytes that order a wren pre-release. Each list of identifiers ends with
// endOfList, which is below every identifier, so a shorter list is older.
const (
	endOfList    = 0x00
	alphanumeric = 0x01 // older than any numeric identifier
	numeric      = 0x02
	endOfWord    = 0x00

	hasPreRelease = 0x01 // older than the release itself
	released      = 0x02
)

// wrenKey encodes MAJOR.MINOR.PATCH[-pre-release][+build]. Build metadata takes
// no part in the order.
func wrenKey(key []byte, text string) ([]byte, bool) {
	text, build, hasBuild := strings.Cut(text, "+")
	if hasBuild && !identifiers(build, func(string) bool { return true }) {
		return nil, false
	}
	core, pre, hasPre := strings.Cut(text, "-")
	key, ok := appendNumbers(key, core, 3, 3)
	if !ok {
		return nil, false
	}
	if !hasPre {
		return append(key, released), true
	}
	key = append(key, hasPreRelease)
	ok = identifiers(pre, func(id string) bool {
		if strings.Trim(id, "0123456789") != "" {
			key = append(append(append(key, alphanumeric), id...), endOfWord)
			return true
		}
		n, ok := number(id)
		key = appendNumber(append(key, numeric), n)
		return ok
	})
	return append(key, endOfList), ok
}

// identifiers reports whether s is dot-separated identifiers that each pass
// accept.
func identifiers(s string, accept func(string) bool) bool {
	for id := range strings.SplitSeq(s, ".") {
		if id == "" {
			return false
		}
		for i := range len(id) {
			if c := id[i]; !isDigit(c) && !isLetter(c) && c != '-' {
				return false
			}
		}
		if !accept(id) {
			return false
		}
	}
	return true
}
