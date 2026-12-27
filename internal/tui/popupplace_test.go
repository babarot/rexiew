package tui

import (
	"testing"

	"github.com/babarot/rexiew/internal/tui/keyhelp"
)

// TestCentered has a popup in the middle of the screen until it comes to a sixth of
// the screen from its edges, where it grows no more.
func TestCentered(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		width, rows, need int
		want              area
	}{
		"one row":             {146, 41, 1, area{29, 19, 88, 3}},
		"some":                {146, 41, 12, area{29, 13, 88, 14}},
		"as many as fit":      {146, 41, 25, area{29, 7, 88, 27}},
		"one too many":        {146, 41, 26, area{29, 7, 88, 27}},
		"far too many":        {146, 41, 500, area{29, 7, 88, 27}},
		"a low screen":        {146, 12, 500, area{29, 1, 88, 10}},
		"hardly any rows":     {146, 5, 500, area{29, 1, 88, 4}},
		"one row of a screen": {146, 1, 500, area{29, 1, 88, 0}},
		"no rows":             {146, 0, 500, area{29, 0, 88, 0}},
		"not as wide":         {90, 41, 1, area{4, 19, 82, 3}},
		"narrow":              {50, 41, 1, area{0, 2, 50, 3}},
		"narrow, too many":    {50, 41, 500, area{0, 2, 50, 39}},
	} {
		if got := (&model{width: tt.width}).centered(tt.rows, commitsWidth, tt.need); got != tt.want {
			t.Errorf("%s: at %v, not at %v", name, got, tt.want)
		}
	}
}

// TestPopupsInTheMiddle has each list in the middle of the screen.
func TestPopupsInTheMiddle(t *testing.T) {
	t.Parallel()
	in(t, 146, 24, nil, func(w *world) {
		scoped(w)
		w.comments("sum := 0", "SKU ==")
		for _, key := range []string{"G", "B", "C", "S"} {
			w.keys(key)
			if w.m.over == nil {
				t.Fatalf("%s opens nothing", key)
			}
			rows := w.m.popupRows(w.m.over)
			at := w.m.framedPopup()
			if below := rows - at.y - at.h; at.y < 4 || below < 4 || below-at.y > 1 || below < at.y {
				t.Errorf("%s: %d rows above the popup and %d below it", key, at.y, below)
			}
			w.keys("esc")
		}
	})
}

// TestPopupsLeaveRoom has every popup of a wide screen leave a sixth of it free above
// and below, but for the two that have a reason not to. TestWheelEverywhere sees to
// it that turnedOnes has all popups.
func TestPopupsLeaveRoom(t *testing.T) {
	t.Parallel()
	free := map[string]string{
		"searchPopup":   "a file is read in it",
		"settingsPopup": "what the settings change is in sight beside it",
	}
	for _, c := range turnedOnes() {
		if c.narrow == 2 {
			continue // a narrow screen only
		}
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			in(t, 170, max(c.height, 24), nil, func(w *world) {
				c.open(w)
				if w.m.over == nil || free[c.of[0]] != "" {
					return
				}
				rows := w.m.popupRows(w.m.over)
				at, most := w.m.framedPopup(), w.m.centered(rows, w.m.over.widest(), everyRow)
				if at.y < most.y || at.y+at.h > most.y+most.h {
					t.Errorf("it is at %v, and may be at %v", at, most)
				}
			})
		})
	}
}

// TestBasesStay has the box of the branches stay where it is while one types, also
// when the base in use is no branch and has a row of its own.
func TestBasesStay(t *testing.T) {
	t.Parallel()
	for _, height := range []int{30, 31} {
		for _, base := range []string{"main", "0a9d3f5"} {
			in(t, 146, height, nil, func(w *world) {
				scoped(w)
				w.m.base = base
				w.keys("B")
				w.want("base branch (6)")
				was := w.m.framedPopup()
				w.types("m")
				if at := w.m.framedPopup(); at != was {
					t.Errorf("with %s in %d rows the box went from %v to %v", base, height, was, at)
				}
			})
		}
	}
}

// TestTextsStay has the keys and the release notes leave the same room above and
// below as a long list, also when a section is folded.
func TestTextsStay(t *testing.T) {
	t.Parallel()
	in(t, 146, 42, nil, func(w *world) {
		w.files(shop()...)
		w.keys("?")
		rows := w.m.popupRows(w.m.over)
		want := w.m.centered(rows, keyhelp.Width, 500)
		if at := w.m.framedPopup(); at != want || at.y < 6 {
			t.Errorf("the keys are at %v, not at %v", at, want)
		}
		w.keys("enter")
		if at := w.m.framedPopup(); at != want {
			t.Errorf("with a section folded the keys are at %v, not at %v", at, want)
		}
		w.keys("w")
		if _, ok := w.m.over.(*notesPopup); !ok {
			t.Fatalf("w opens %T", w.m.over)
		}
		if at := w.m.framedPopup(); at != want {
			t.Errorf("the release notes are at %v, not at %v", at, want)
		}
	})
}
