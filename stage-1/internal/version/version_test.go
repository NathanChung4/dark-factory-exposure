package version

import "testing"

func TestParseAccepts(t *testing.T) {
	for _, s := range []string{"0.0.0", "1.2.3", "10.0.100", "999999999.999999999.999999999"} {
		v, err := Parse(s)
		if err != nil {
			t.Errorf("Parse(%q): %v", s, err)
		} else if v.String() != s {
			t.Errorf("Parse(%q).String() = %q", s, v.String())
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, s := range []string{
		"", "1", "1.2", "1.2.3.4", "1.2.", ".1.2", "1..2", "01.2.3", "1.02.3", "1.2.03", "00.0.0",
		"1000000000.0.0", "0.1000000000.0", "0.0.1000000000", "99999999999999999999.0.0",
		"-1.0.0", "+1.0.0", " 1.0.0", "1.0.0 ", "1.0.0\n", "v1.0.0", "1.0.0-rc1", "1.0.0+b",
		"1.0.x", "1,0,0", "1.0.１", "١.0.0", "1.0.0\x00", "1e1.0.0", "0x1.0.0",
	} {
		if v, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) = %v, want error", s, v)
		}
	}
}

func TestCompareIsNumeric(t *testing.T) {
	ordered := []string{"0.0.0", "0.0.1", "0.1.0", "1.0.0", "1.9.0", "1.10.0", "2.0.0", "10.0.0"}
	for i, a := range ordered {
		for j, b := range ordered {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := must(t, a).Compare(must(t, b)); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", a, b, got, want)
			}
		}
	}
}

func TestRangesAreHalfOpen(t *testing.T) {
	lo, hi := must(t, "1.0.0"), must(t, "1.2.0")
	cases := []struct {
		r    Range
		v    string
		want bool
	}{
		{Range{&lo, &hi}, "0.9.9", false},
		{Range{&lo, &hi}, "1.0.0", true},
		{Range{&lo, &hi}, "1.1.999", true},
		{Range{&lo, &hi}, "1.2.0", false},
		{Range{nil, &hi}, "0.0.0", true},
		{Range{nil, &hi}, "1.2.0", false},
		{Range{&lo, nil}, "0.9.9", false},
		{Range{&lo, nil}, "999.0.0", true},
		{Range{nil, nil}, "3.0.0", true},
	}
	for _, c := range cases {
		if got := c.r.Contains(must(t, c.v)); got != c.want {
			t.Errorf("%v.Contains(%s) = %v", c.r, c.v, got)
		}
	}
	two := []Range{{&lo, &hi}, {Introduced: &Version{2, 0, 0}}}
	if !Inside(must(t, "1.0.0"), two) || Inside(must(t, "1.5.0"), two) || !Inside(must(t, "2.0.0"), two) {
		t.Error("Inside does not follow the union of the ranges")
	}
	if Inside(must(t, "1.0.0"), nil) {
		t.Error("Inside of no ranges")
	}
}

func must(t *testing.T, s string) Version {
	t.Helper()
	v, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return v
}
