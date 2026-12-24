package draw

import "testing"

func TestSight(t *testing.T) {
	for _, tt := range []struct {
		name     string
		top      int
		n, room  int
		head, at int
		want     int
	}{
		{"in sight", 3, 20, 5, 6, 6, 3},
		{"above", 8, 20, 5, 6, 6, 6},
		{"below", 0, 20, 5, 6, 6, 2},
		{"past the end", 18, 20, 5, 19, 19, 15},
		{"fewer rows", 9, 3, 5, 2, 2, 0},
		{"no rows", 4, 0, 5, 0, 0, 0},
		{"the heading above", 6, 20, 5, 5, 6, 5},
		{"the heading above, going down", 0, 20, 5, 5, 6, 2},
		{"room for one of the two", 9, 20, 1, 5, 6, 6},
		{"no room", 9, 20, 0, 5, 6, 9},
	} {
		s := Sight{Top: tt.top}
		if s.KeepBoth(tt.n, tt.room, tt.head, tt.at); s.Top != tt.want {
			t.Errorf("%s: the first row is %d, want %d", tt.name, s.Top, tt.want)
		}
	}
}

// TestSightByHand has the rows stay where they were moved to until something is
// chosen.
func TestSightByHand(t *testing.T) {
	var s Sight
	at := func(want int, what string) {
		t.Helper()
		if s.Top != want {
			t.Errorf("%s: the first row is %d, want %d", what, s.Top, want)
		}
	}
	s.Move(20, 5, 99)
	at(15, "moved past the end")
	s.Keep(20, 5, 0)
	at(15, "a change of the list")
	s.Keep(10, 5, 0)
	at(5, "fewer rows")
	s.Choose()
	s.Keep(10, 5, 2)
	at(2, "chosen")
	s.Move(10, 5, -3)
	at(0, "moved past the start")
}
