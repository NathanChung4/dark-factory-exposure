// Package version implements the four ecosystems' versions, their order and
// advisory ranges (stage-2 specification, "Ecosystems" and "Versions").
package version

import (
	"cmp"
	"encoding/binary"
	"errors"
	"strings"
)

// Ecosystem says how a package's versions are written and ordered.
type Ecosystem string

// The ecosystems.
const (
	Plain Ecosystem = "plain"
	Wren  Ecosystem = "wren"
	Heron Ecosystem = "heron"
	Crane Ecosystem = "crane"
)

var (
	errEcosystem = errors.New("ecosystem must be plain, wren, heron or crane")
	errVersion   = errors.New("not a version of the package's ecosystem")
)

// ParseEcosystem accepts exactly the four ecosystem names. A request that leaves
// the ecosystem out means Plain, which is for the caller to apply.
func ParseEcosystem(s string) (Ecosystem, error) {
	switch e := Ecosystem(s); e {
	case Plain, Wren, Heron, Crane:
		return e, nil
	}
	return "", errEcosystem
}

// Package is a package: a name in an ecosystem.
type Package struct {
	Ecosystem Ecosystem
	Name      string
}

// Compare orders packages by ecosystem name, then package name.
func (p Package) Compare(o Package) int {
	return cmp.Or(cmp.Compare(p.Ecosystem, o.Ecosystem), cmp.Compare(p.Name, o.Name))
}

// maxLength bounds a version's text.
const maxLength = 64

// Version is a version of one ecosystem. Two versions that are written
// differently may be the same version, so compare them with Compare or Key, not
// with ==.
type Version struct {
	text string // as written
	key  string // sorts, byte by byte, in the ecosystem's order
}

// Parse reads text as a version of the ecosystem.
func Parse(e Ecosystem, text string) (Version, error) {
	encode := map[Ecosystem]func([]byte, string) ([]byte, bool){
		Plain: plainKey, Wren: wrenKey, Heron: heronKey, Crane: craneKey,
	}[e]
	if encode == nil {
		return Version{}, errEcosystem
	}
	if len(text) > maxLength {
		return Version{}, errVersion
	}
	key, ok := encode(make([]byte, 0, 32), text)
	if !ok {
		return Version{}, errVersion
	}
	return Version{text: text, key: string(key)}, nil
}

// Compare returns -1, 0 or +1 as v is older than, the same as or newer than o,
// a version of the same ecosystem.
func (v Version) Compare(o Version) int { return strings.Compare(v.key, o.key) }

// Key is equal for two versions of an ecosystem exactly when they are the same
// version.
func (v Version) Key() string { return v.key }

// String returns the version as it was written.
func (v Version) String() string { return v.text }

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

// maxDigits bounds a number and a run of digits.
const maxDigits = 9

// number reads a non-negative integer of at most nine digits with no leading
// zero.
func number(s string) (uint32, bool) {
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	return digits(s)
}

// digits reads one to nine ASCII digits.
func digits(s string) (uint32, bool) {
	if len(s) == 0 || len(s) > maxDigits {
		return 0, false
	}
	var n uint32
	for i := range len(s) {
		if !isDigit(s[i]) {
			return 0, false
		}
		n = n*10 + uint32(s[i]-'0')
	}
	return n, true
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

// appendNumber appends n so that keys sort numerically.
func appendNumber(key []byte, n uint32) []byte { return binary.BigEndian.AppendUint32(key, n) }

// appendNumbers appends the dot-separated numbers of s, of which there must be
// between low and high, padded with zeros to high.
func appendNumbers(key []byte, s string, low, high int) ([]byte, bool) {
	parts := strings.SplitN(s, ".", high+1)
	if len(parts) < low || len(parts) > high {
		return nil, false
	}
	for i := range high {
		var n uint32
		if i < len(parts) {
			var ok bool
			if n, ok = number(parts[i]); !ok {
				return nil, false
			}
		}
		key = appendNumber(key, n)
	}
	return key, true
}
