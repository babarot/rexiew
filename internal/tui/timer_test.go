package tui

import (
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
)

// TestTimer has only the last wait of a timer do something, and only once.
func TestTimer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var w timer
		done := ""
		does := func(s string) func() tea.Cmd {
			return func() tea.Cmd {
				if w.runs {
					t.Errorf("%s: it still waits", s)
				}
				done += s
				return nil
			}
		}
		over := func(c tea.Cmd) timeUpMsg {
			msg, ok := c().(timeUpMsg)
			if !ok {
				t.Fatal("no end of a wait")
			}
			return msg
		}
		want := func(s string, runs bool) {
			t.Helper()
			if done != s || w.runs != runs {
				t.Errorf("it did %q and waits: %v, want %q and %v", done, w.runs, s, runs)
			}
		}
		first := over(w.after(time.Second, does("a")))
		second := over(w.after(time.Second, does("b")))
		onTimeUp(first)
		want("", true)
		onTimeUp(second)
		onTimeUp(second)
		want("b", false)
		third := over(w.after(time.Second, does("c")))
		w.stop()
		onTimeUp(third)
		want("b", false)
	})
}
