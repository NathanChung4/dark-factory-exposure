package version

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func must(t *testing.T, e Ecosystem, s string) Version {
	t.Helper()
	v, err := Parse(e, s)
	if err != nil {
		t.Fatalf("Parse(%s, %q): %v", e, s, err)
	}
	return v
}

var valid = map[Ecosystem][]string{
	Plain: {"0.0.0", "1.2.3", "999999999.999999999.999999999"},
	Wren: {"1.4.0", "1.4.0-rc.2", "1.4.0+exp.7", "1.4.0-rc.2+exp.7", "1.0.0-0", "1.0.0--", "1.0.0-01a",
		"1.0.0-a-b.c", "1.0.0+007", "1.0.0+0.00", "1.0.0-x+y", "1.0.0-999999999"},
	Heron: {"2.0", "1.4.2", "1!0.3", "2.0rc1", "2.0.post3", "3.1.dev0", "0", "1.2.3.4.5", "0!1", "1a0", "1b9",
		"999999999!999999999.999999999rc999999999"},
	Crane: {"1.2", "1.2-3", "2:0.9~rc1-1", "1.10+dfsg.1", "0", "0:0", "1.007", "1a", "1-a", "1-.", "1-~",
		"1~~", "000000001", "1.2-000000000", "5+", "1..2"},
}

var invalid = map[Ecosystem][]string{
	Plain: {"", "1.2", "1.2.3.4", "01.2.3", "1.2.3-rc1", "1000000000.0.0", " 1.2.3", "1.2.3\n", "v1.2.3"},
	Wren: {"", "1.4", "1.4.0.1", "1.04.0", "1.4.0-", "1.4.0+", "1.4.0-rc..2", "1.4.0-.a", "1.4.0-a.",
		"1.4.0-01", "1.4.0-00", "1.4.0-1000000000", "1.4.0-a_b", "1.4.0+a+b", "1.4.0+a_b", "v1.4.0",
		"1.4.0-é", "1.4.0 ", "01.4.0", "1.4.0rc1"},
	Heron: {"", "!1", "1!", "01!1", "1!2!3", "1.2.3.4.5.6", "01.2", "1.02", "1.", ".1", "1..2", "2.0rc", "2.0rc01",
		"2.0.rc1", "2.0c1", "2.0alpha1", "2.0post1", "2.0dev1", "2.0.post", "2.0a1.post1", "2.0.post1.dev1",
		"2.0RC1", "2.0-1", "2.0+1", "v2.0", "2.0 ", "1000000000", "2.0.dev1000000000"},
	Crane: {"", "a1", "~1", ".1", "-1", "1-", "1-2-3", "01:1", ":1", "a:1", "1:", "1:2:3", "1000000000:1",
		"1000000000", "0000000001", "1-1234567890", "1_2", "1 2", "1/2", "1é", "1.2\n"},
}

func TestGrammar(t *testing.T) {
	for e, list := range valid {
		for _, s := range list {
			if v, err := Parse(e, s); err != nil {
				t.Errorf("Parse(%s, %q): %v", e, s, err)
			} else if v.String() != s {
				t.Errorf("Parse(%s, %q).String() = %q", e, s, v.String())
			}
		}
	}
	for e, list := range invalid {
		for _, s := range list {
			if _, err := Parse(e, s); err == nil {
				t.Errorf("Parse(%s, %q) accepted", e, s)
			}
		}
	}
}

func TestLength(t *testing.T) {
	// The heron and plain grammars keep their versions under the limit.
	for e, long := range map[Ecosystem]string{
		Wren: "1.0.0-" + strings.Repeat("a", 58), Crane: "1" + strings.Repeat("a", 63),
	} {
		if _, err := Parse(e, long); err != nil || len(long) != maxLength {
			t.Errorf("%s: %d characters refused: %v", e, len(long), err)
		}
		if _, err := Parse(e, long+"a"); err == nil {
			t.Errorf("%s: 65 characters accepted", e)
		}
	}
}

// Each list is in increasing order; versions joined by "=" are the same.
var ordered = map[Ecosystem][]string{
	Plain: {"0.0.0", "0.0.1", "1.9.0", "1.10.0", "2.0.0"},
	Wren: {"1.0.0-alpha", "1.0.0-alpha.beta", "1.0.0-alpha.1", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11",
		"1.0.0-rc.1", "1.0.0-0", "1.0.0-1=1.0.0-1+x", "1.0.0=1.0.0+build.5=1.0.0+a", "1.0.1-a", "1.0.1", "1.9.0", "1.10.0"},
	Heron: {"0.9", "1.0.dev0", "1.0.dev1", "1.0a1", "1.0a2", "1.0b1", "1.0rc1", "1.0=1=1.0.0.0.0=0!1.0", "1.0.post0",
		"1.0.post1", "1.0.1.dev0", "1.0.1", "1.9", "1.10", "1!0.1.dev0", "1!0.1", "2!0"},
	Crane: {"1~~", "1~~a", "1~", "1=1-0=0:1=01=1-00=1-000", "1-a", "1-.", "1-+", "1A", "1Z", "1a=1a0", "1a1", "1az", "1.0~rc1",
		"1.0=1.=1.00=1.0-0", "1.0-1", "1.0.1", "1.0+", "1.2", "1.10", "1.10+dfsg.1", "1+", "2", "10", "1:0~", "1:0", "2:0"},
}

func TestOrder(t *testing.T) {
	for e, list := range ordered {
		var all []Version
		var rank []int
		for i, group := range list {
			for _, s := range strings.Split(group, "=") {
				all, rank = append(all, must(t, e, s)), append(rank, i)
			}
		}
		for i, a := range all {
			for j, b := range all {
				want := 0
				if rank[i] < rank[j] {
					want = -1
				} else if rank[i] > rank[j] {
					want = 1
				}
				if got := a.Compare(b); got != want {
					t.Errorf("%s: Compare(%s, %s) = %d, want %d", e, a, b, got, want)
				}
				if (a.Key() == b.Key()) != (want == 0) {
					t.Errorf("%s: Key of %s and %s", e, a, b)
				}
			}
		}
	}
}

// craneCompare is the specification's comparison of two crane parts, written out
// run by run, to check the sort keys against.
func craneCompare(a, b string) int {
	cut := func(s string, digit bool) (string, string) {
		i := 0
		for i < len(s) && isDigit(s[i]) == digit {
			i++
		}
		return s[:i], s[i:]
	}
	order := func(s string, i int) int {
		if i >= len(s) {
			return 0
		}
		switch c := s[i]; {
		case c == '~':
			return -1
		case isLetter(c):
			return int(c)
		case c == '.':
			return 200
		default:
			return 201
		}
	}
	for a != "" || b != "" {
		var x, y string
		x, a = cut(a, false)
		y, b = cut(b, false)
		for i := 0; i < len(x) || i < len(y); i++ {
			if p, q := order(x, i), order(y, i); p != q {
				if p < q {
					return -1
				}
				return 1
			}
		}
		x, a = cut(a, true)
		y, b = cut(b, true)
		x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
		if len(x) != len(y) || x != y {
			if len(x) < len(y) || len(x) == len(y) && x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func TestCraneKeysFollowTheRuns(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	part := func(first string) string {
		const alphabet = "0011229aAzZ.+~"
		b := []byte(first)
		for range r.IntN(6) {
			b = append(b, alphabet[r.IntN(len(alphabet))])
		}
		return string(b)
	}
	for range 200000 {
		a, b := part("1"), part("1")
		if got, want := must(t, Crane, a).Compare(must(t, Crane, b)), craneCompare(a, b); got != want {
			t.Fatalf("upstream %q and %q: %d, want %d", a, b, got, want)
		}
		x, y := part("a"), part("")
		if y == "" {
			y = "0"
		}
		if got, want := must(t, Crane, "1-"+x).Compare(must(t, Crane, "1-"+y)), craneCompare(x, y); got != want {
			t.Fatalf("revision %q and %q: %d, want %d", x, y, got, want)
		}
	}
}

// generate returns a random valid version of the ecosystem.
func generate(r *rand.Rand, e Ecosystem) string {
	pick := func(list ...string) string { return list[r.IntN(len(list))] }
	num := func() string { return pick("0", "1", "2", "10") }
	word := func() string { return pick("0", "1", "11", "a", "rc", "1a", "-", "B") }
	switch e {
	case Plain:
		return num() + "." + num() + "." + num()
	case Wren:
		s := num() + "." + num() + "." + num()
		if r.IntN(2) == 0 {
			s += "-" + word() + pick("", "."+word(), "."+word()+"."+word())
		}
		return s + pick("", "", "+x", "+1.2")
	case Heron:
		s := pick("", "", "0!", "1!") + num()
		for range r.IntN(5) {
			s += "." + num()
		}
		return s + pick("", "", "a"+num(), "b"+num(), "rc"+num(), ".post"+num(), ".dev"+num())
	default:
		s := pick("", "", "0:", "1:") + num()
		for range r.IntN(3) {
			s += pick(".", "~", "+", "a", "Z", "") + pick(num(), "")
		}
		return s + pick("", "", "-0", "-1", "-a", "-~", "-1.2")
	}
}

func TestOrderLaws(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for _, e := range []Ecosystem{Plain, Wren, Heron, Crane} {
		for range 100000 {
			a, b, c := must(t, e, generate(r, e)), must(t, e, generate(r, e)), must(t, e, generate(r, e))
			if a.Compare(b) != -b.Compare(a) || a.Compare(a) != 0 {
				t.Fatalf("%s: antisymmetry of %s and %s", e, a, b)
			}
			if a.Compare(b) <= 0 && b.Compare(c) <= 0 && a.Compare(c) > 0 {
				t.Fatalf("%s: transitivity of %s, %s, %s", e, a, b, c)
			}
			if (a.Compare(b) == 0) != (a.Key() == b.Key()) {
				t.Fatalf("%s: keys of %s and %s", e, a, b)
			}
		}
	}
}

func TestEcosystemsAndPackages(t *testing.T) {
	for _, s := range []string{"plain", "wren", "heron", "crane"} {
		if e, err := ParseEcosystem(s); err != nil || string(e) != s {
			t.Errorf("ParseEcosystem(%q) = %q, %v", s, e, err)
		}
	}
	for _, s := range []string{"", "Plain", "WREN", " crane", "npm"} {
		if _, err := ParseEcosystem(s); err == nil {
			t.Errorf("ParseEcosystem(%q) accepted", s)
		}
	}
	ordered := []Package{{Crane, "z"}, {Heron, "a"}, {Plain, "a"}, {Plain, "b"}, {Wren, "a"}}
	for i := 1; i < len(ordered); i++ {
		if ordered[i-1].Compare(ordered[i]) >= 0 || ordered[i].Compare(ordered[i-1]) <= 0 {
			t.Errorf("%v should sort before %v", ordered[i-1], ordered[i])
		}
	}
}

func TestRanges(t *testing.T) {
	low, high := must(t, Heron, "1.0"), must(t, Heron, "2.0")
	r := []Range{{&low, &high}}
	for s, want := range map[string]bool{"1.0.0": true, "1.0.dev1": false, "2.0rc1": true, "2.0.0": false, "2": false} {
		if got := Inside(must(t, Heron, s), r); got != want {
			t.Errorf("%s inside [1.0, 2.0) = %v", s, got)
		}
	}
}
