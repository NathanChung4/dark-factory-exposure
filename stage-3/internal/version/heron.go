package version

import "strings"

// releaseParts is the most numbers a heron release has.
const releaseParts = 5

// The order of the heron suffixes; a version without one has plainRelease.
const (
	devSuffix byte = iota + 1
	aSuffix
	bSuffix
	rcSuffix
	plainRelease
	postSuffix
)

// heronSuffixes are tried in turn, so a marker comes before any it ends with.
var heronSuffixes = []struct {
	marker string
	rank   byte
}{
	{".post", postSuffix},
	{".dev", devSuffix},
	{"rc", rcSuffix},
	{"a", aSuffix},
	{"b", bSuffix},
}

// heronKey encodes [epoch!]release[suffix].
func heronKey(key []byte, text string) ([]byte, bool) {
	var epoch uint32
	if before, after, found := strings.Cut(text, "!"); found {
		n, ok := number(before)
		if !ok {
			return nil, false
		}
		epoch, text = n, after
	}
	rank, suffix := plainRelease, uint32(0)
	for _, s := range heronSuffixes {
		if before, after, found := strings.Cut(text, s.marker); found {
			n, ok := number(after)
			if !ok {
				return nil, false
			}
			rank, suffix, text = s.rank, n, before
			break
		}
	}
	key, ok := appendNumbers(appendNumber(key, epoch), text, 1, releaseParts)
	if !ok {
		return nil, false
	}
	return appendNumber(append(key, rank), suffix), true
}
