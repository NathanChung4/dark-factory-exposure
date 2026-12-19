package store

import "testing"

func TestAcceptedUntil(t *testing.T) {
	s := newState(Fleet{})
	for _, a := range []Acceptance{
		{"d1", "A1", 10, 30},
		{"d1", "A1", 12, 20}, // inside the first
		{"d1", "A1", 40, 40},
		{"d1", "A1", 41, 50},
	} {
		s.acceptances.add(a)
	}
	s.acceptances.add(Acceptance{"d1", "A2", 10, 99})
	for _, c := range []struct{ day, known, until int64 }{ // -1: none
		{9, 99, -1}, {10, 99, 30}, {15, 99, 30}, {30, 99, 30}, {31, 99, -1},
		{40, 99, 40}, {41, 99, 50}, {50, 99, 50}, {51, 99, -1},
		// Known before the later ones were made.
		{15, 11, 30}, {41, 40, -1}, {40, 39, -1}, {30, 9, -1},
	} {
		got := int64(-1)
		if until := s.AcceptedUntil("d1", "A1", c.day, c.known); until != nil {
			got = *until
		}
		if got != c.until {
			t.Errorf("day %d known %d: until %d, want %d", c.day, c.known, got, c.until)
		}
	}
	if s.AcceptedUntil("d2", "A1", 15, 99) != nil {
		t.Error("another deployment's acceptance counted")
	}
}
