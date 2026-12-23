package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

func TestBasePicker(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			scoped(w)
			w.keys("B")
			w.want("base branch (6)", "in use · default · 2d", "current · 5m", "develop", "release/1.4")
			golden(t, fmt.Sprintf("bases-%d", width), w.text())
			if !strings.Contains(w.cursorOf(), "main") {
				t.Errorf("the list is on %q, not on the base in use", w.cursorOf())
			}
			_, bottom := w.at("╰")
			w.types("RE")
			w.want("base branch (1/6)", "release/1.4")
			w.wantNot("develop")
			if _, y := w.at("╰"); y != bottom {
				t.Errorf("the frame went from row %d to %d with the filter", bottom, y)
			}
			golden(t, fmt.Sprintf("bases-filter-%d", width), w.text())
			w.keys("esc")
			w.want("base branch (6)")
			w.keys("esc")
			w.wantNot("base branch")
			w.inScope(changes.Uncommitted{})

			w.keys("B", "down", "down", "up")
			w.types("dev")
			w.keys("enter")
			w.wantNot("base branch")
			w.inScope(changes.Branch{Base: "develop"})
			w.want("develop")
			if w.refs.saved != "develop" {
				t.Errorf("%q is kept as the base", w.refs.saved)
			}
			w.keys("B")
			w.want("in use · 3h")
		})
	}
}

// TestBaseOfPR has the branch that the pull request goes into first, whether the
// list came before the pull request or after it.
func TestBaseOfPR(t *testing.T) {
	t.Parallel()
	in(t, 124, 40, withRefs(func(r *refs) {
		for i, b := range r.branches {
			if b.Name == "develop" {
				r.branches[i].Name = "origin/develop"
			}
		}
	}), func(w *world) {
		scoped(w)
		w.keys("B")
		w.wantNot("pr base")
		pr := shopPR()
		pr.Base = text.Const("develop")
		w.hub.has(pr)
		w.settle()
		w.want("pr base · 3h", "in use · default · 2d")
		w.keys("esc", "B")
		w.want("in use · default · 2d")
		_, first := w.at("pr base · 3h")
		if _, main := w.at("in use · default"); first != main-1 {
			t.Errorf("the two are on the rows %d and %d", first, main)
		}
		w.keys("up", "enter")
		w.inScope(changes.Branch{Base: "origin/develop"})
		w.keys("B")
		w.want("in use · pr base · 3h")
	})
}

// cursorOf is the row of a popup with the cursor.
func (w *world) cursorOf() string {
	w.t.Helper()
	for l := range strings.Lines(w.text()) {
		if strings.Contains(l, "│ ▎") {
			return l
		}
	}
	return ""
}

func TestRevision(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.keys("B")
		w.types("HEAD~")
		w.want("no branches match", "base branch (0/6)")
		w.keys("enter") // there is nothing to use
		w.want("no branches match")
		w.types("2")
		w.want("HEAD~2", "revision e4b19c0")
		w.keys("enter")
		w.inScope(changes.Branch{Base: "HEAD~2"})
		w.want("vs HEAD~2")
		w.keys("B")
		w.want("HEAD~2", "in use")

		// An answer about what the text was before is for nobody.
		w.refs.set(func() { w.refs.wait = time.Second })
		w.types("HEAD~2")
		w.keys("backspace")
		w.pass(3 * time.Second)
		w.want("no branches match")
		// One that was already on its way could not be stopped any more.
		p, ok := w.m.over.(*basesPopup)
		if !ok {
			t.Fatal("the list is closed")
		}
		w.send(revisionMsg{p, p.asks.n - 1, git.Commit{ID: sha("e4b19c0")}})
		w.want("no branches match")
	})
}

// TestFilterKeys has letters be text, the ones that are keys elsewhere too, and
// a paste as well. The terminal's cursor is where they go.
func TestFilterKeys(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.keys("B", "j", "q", "?", "space", "s")
		w.want("› jq? s")
		w.keys("esc")
		w.send(tea.PasteMsg{Content: "ma\nin"})
		w.want("› ma")
		x, y := w.at("› ma")
		p := w.m.screen()
		if p.cursor == nil || p.cursor.Y != y || p.cursor.X <= x+3 {
			t.Errorf("the cursor is at %v, and the text at %d,%d", p.cursor, x, y)
		}
		if w.quit {
			t.Error("a letter quit")
		}
		w.keys("esc", "esc", "B", "日", "本")
		w.want("› 日本", "base branch (1/6)", "old/日本語のブランチ")
	})
}

func TestBaseMouse(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			scoped(w)
			w.keys("B")
			w.clickOn("develop")
			w.want("base branch (6)")
			w.pass(askTime)
			w.clickOn("develop")
			w.want("base branch (6)")
			w.clickOn("develop")
			w.inScope(changes.Branch{Base: "develop"})
			w.keys("B")
			w.click(1, 1)
			w.wantNot("base branch (")
			w.inScope(changes.Branch{Base: "develop"})
		})
	}
}

// TestLateBranches has a list that comes late not open by itself, wherever one
// is by then.
func TestLateBranches(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.refs.set(func() { w.refs.wait = time.Second })
		for _, key := range []string{"B", "G"} {
			w.keys(key)
			w.want("reading the ")
			w.keys("esc")
			w.keys("c")
			w.types("half " + key)
			w.pass(3 * time.Second)
			w.want("half " + key)
			w.wantNot("base branch", "commits on")
			w.keys("enter", "esc", "j", "j")
		}
		// The list of the first time is not for the second one.
		w.keys("B", "esc")
		w.pass(500 * time.Millisecond)
		w.keys("B")
		w.pass(1700 * time.Millisecond)
		w.want("reading the branches…")
		w.pass(time.Second)
		w.want("base branch (6)")
	})
	// What is typed before the branches are there filters them.
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.refs.set(func() { w.refs.wait = time.Second })
		w.keys("B")
		w.types("dev")
		w.keys("enter")
		w.pass(3 * time.Second)
		w.want("base branch (1/6)", "develop")
		w.wantNot("release/1.4")
	})
	// They are to be had while the changes are still being read.
	in(t, 170, 40, nil, func(w *world) {
		w.send(tea.KeyPressMsg{Code: tea.KeyExtended, Text: "Bdev"})
		w.want("base branch (1/6)")
		w.keys("enter")
		w.inScope(changes.Branch{Base: "develop"})
	})
}

func TestNoBranches(t *testing.T) {
	t.Parallel()
	in(t, 124, 40, nil, func(w *world) {
		w.files(shop()...)
		w.refs.set(func() { w.refs.err = errors.New("git: no luck") })
		w.keys("B")
		w.want("could not list the branches: git: no luck")
		w.keys("esc", "G")
		w.want("could not list the commits: git: no luck")
		w.keys("enter", "v", "j", "esc")
		w.refs.set(func() { w.refs.err, w.refs.branches, w.refs.history = nil, nil, git.History{} })
		w.m.base = ""
		w.keys("B")
		w.want("no branches", "base branch (0)")
		w.keys("esc", "G")
		w.want("no commits yet", "esc close")
		w.wantNot("enter open")
		w.keys("enter", "v")
		w.want("no commits yet")
		w.keys("esc")

		w.refs.set(func() { w.refs.branches, w.refs.saveErr = newRefs().branches, errors.New("read only") })
		w.keys("B", "enter")
		w.want("could not keep the base for the next time: read only")
	})
}

// TestManyBranches scrolls the list with its cursor, and tells how many are
// below it.
func TestManyBranches(t *testing.T) {
	t.Parallel()
	in(t, 124, 20, nil, func(w *world) {
		w.refs.set(func() {
			for i := range 60 {
				w.refs.branches = append(w.refs.branches, git.Branch{Name: fmt.Sprintf("topic/%02d", i)})
			}
		})
		scoped(w)
		w.keys("B")
		w.want("base branch (66)", " more")
		for range 65 {
			w.keys("down")
		}
		w.want("topic/59")
		w.wantNot(" more")
		w.keys("pgup")
		if strings.Contains(w.cursorOf(), "topic/59") {
			t.Error("a page up did not move")
		}
		x, y := w.at("topic/5")
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp})
		w.want(" more")
		w.types("59")
		w.want("topic/59", "(1/66)")
	})
	// Rows that do not fit the screen at all are no reason to fail.
	for h := range 12 {
		in(t, 50, 1+h, nil, func(w *world) {
			scoped(w)
			w.keys("B", "down", "down")
			w.types("e")
			w.keys("esc", "esc", "G", "v", "j", "j")
		})
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	for ago, want := range map[time.Duration]string{
		-time.Hour: "now", 0: "now", 59 * time.Minute: "59m", 23 * time.Hour: "23h", 6 * day: "6d", 364 * day: "52w", 365 * day: "1y", 30 * 365 * day: "30y",
	} {
		if got := draw.Age(now.Add(-ago), now).String(); got != want {
			t.Errorf("%v ago is %q, want %q", ago, got, want)
		}
	}
}
