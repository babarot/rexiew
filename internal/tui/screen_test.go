package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
)

// TestScreens compares whole screens with those in testdata.
func TestScreens(t *testing.T) {
	t.Parallel()
	cart := func(w *world) {
		w.files(shop()...)
		w.want("cart/cart.go")
	}
	whole := func(w *world) {
		w.files(market()...)
		w.keys("f")
		w.want("cart/cart.go")
	}
	answer := func(u changes.Update) func(*world) {
		return func(w *world) {
			w.read.answers <- u
			w.settle()
		}
	}
	for _, tt := range []struct {
		name   string
		w, h   int
		change func(*Options)
		do     func(*world)
	}{
		{"wide", 170, 40, nil, whole},
		{"middle", 124, 40, nil, whole},
		{"narrow", 50, 56, nil, whole},
		{"list-left-square", 100, 30, func(o *Options) {
			o.Settings.FileList.Position, o.Settings.Panes.Frame = config.PositionLeft, config.FrameSquare
		}, cart},
		{"list-bottom", 100, 30, func(o *Options) { o.Settings.FileList.Position = config.PositionBottom }, cart},
		{"list-top-no-frame", 100, 30, func(o *Options) {
			o.Settings.FileList.Position, o.Settings.Panes.Frame = config.PositionTop, config.FrameNone
		}, cart},
		{"no-frame", 100, 30, func(o *Options) { o.Settings.Panes.Frame = config.FrameNone }, cart},
		{"list-focused", 124, 30, nil, func(w *world) { cart(w); w.keys("tab", "k") }},
		{"keys", 124, 40, nil, func(w *world) { cart(w); w.keys("?") }},
		{"keys-narrow", 50, 40, nil, func(w *world) { cart(w); w.keys("?") }},
		{"keys-newer", 124, 40, nil, func(w *world) { w.newer("0.2.0"); cart(w); w.keys("?") }},
		{"keys-newer-narrow", 50, 40, nil, func(w *world) { w.newer("0.2.0"); cart(w); w.keys("?") }},
		{"news", 124, 30, nil, func(w *world) { w.newer("0.2.0"); cart(w); w.keys("?", "w") }},
		{"news-narrow", 50, 40, nil, func(w *world) { w.newer("0.2.0"); cart(w); w.keys("?", "w") }},
		{"newer", 170, 12, nil, func(w *world) { cart(w); w.newer("0.2.0"); w.pass(newsTime) }},
		{"files-narrow", 50, 40, nil, func(w *world) { cart(w); w.keys("z") }},
		{"loading", 100, 12, nil, func(w *world) { w.pass(time.Second) }},
		{"loading-narrow", 50, 12, nil, func(w *world) { w.pass(time.Second) }},
		{"empty", 100, 12, nil, answer(changes.Update{State: &changes.State{Head: git.Commit{ID: sha("8d0e4b7"), Short: "8d0e4b7", Subject: "cart: add Remove"}}, Changed: true})},
		{"failed", 100, 12, func(o *Options) { o.Problems = mistakes(1) }, answer(changes.Update{Err: errors.New("git diff: fatal: unable to read tree")})},
		{"failed-narrow", 50, 12, nil, answer(changes.Update{Err: errors.New("git diff: fatal: unable to read tree")})},
		{"many", 100, 12, nil, answer(changes.Update{State: &changes.State{TooMany: 20431}, Changed: true})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in(t, tt.w, tt.h, tt.change, func(w *world) {
				tt.do(w)
				golden(t, tt.name, w.text())
			})
		})
	}
}

// mistakes is a config file with n of them.
func mistakes(n int) config.Problems {
	return config.Parse([]byte("[diff]\n" + strings.Join([]string{"view = 1", "wrap = 1"}[:n], "\n"))).Problems
}

// TestLoading shows that a short wait is not told of.
func TestLoading(t *testing.T) {
	in(t, 100, 20, nil, func(w *world) {
		w.wantNot("Loading")
		w.pass(patience)
		w.want("⠋ Loading changes…")
		w.pass(spinnerGap)
		w.want("⠙ Loading changes…")
		w.wantNot("Changes (")
		w.files(shop()...)
		w.wantNot("Loading")
		w.want("cart/cart.go")
		w.pass(time.Second)
		w.want("cart/cart.go")
	})
}

// TestBehind keeps the last diff when a read fails, and says that it may be
// old until one does not.
func TestBehind(t *testing.T) {
	for _, width := range []int{170, 50} {
		in(t, width, 30, nil, func(w *world) {
			w.files(shop()...)
			state := w.m.state
			w.read.answers <- changes.Update{State: state, Err: errors.New("git diff: no luck")}
			w.settle()
			w.want("refresh failed", "Total adds up")
			w.pass(messageTime)
			w.wantNot("refresh failed", "↑↓ move")
			w.clickOn("not up to date")
			if w.read.asked != 1 {
				t.Errorf("a press on the mark asked %d times to read again", w.read.asked)
			}
			w.read.answers <- changes.Update{State: state, Asked: true}
			w.settle()
			w.wantNot("not up to date")
		})
	}
}

func TestMessage(t *testing.T) {
	in(t, 170, 30, nil, func(w *world) {
		w.files(shop()...)
		say := func() {
			t.Helper()
			w.keys("y")
			w.want("no comments yet")
			w.wantNot("q quit")
		}
		say()
		w.pass(messageTime - time.Millisecond)
		w.want("no comments yet")
		w.pass(time.Millisecond)
		w.want("q quit")

		// The time of one message does not end the next.
		say()
		w.pass(3 * time.Second)
		say()
		w.pass(3 * time.Second)
		w.want("no comments yet")
		w.keys("j")
		w.want("q quit")

		say()
		w.click(80, 29)
		w.want("q quit")
	})
	// On a narrow screen it takes the rows of the keys, however long it is.
	in(t, 50, 50, nil, func(w *world) {
		w.files(shop()...)
		_, before := w.at("return false")
		w.keys("|")
		if _, y := w.at("return false"); y != before {
			t.Errorf("the message moved the diff from row %d to %d", before, y)
		}
		w.want("…")
	})
}

// TestConfigMistakes tells of them for as long as they are there.
func TestConfigMistakes(t *testing.T) {
	for _, width := range []int{170, 50} {
		in(t, width, 30, func(o *Options) { o.Problems = mistakes(2) }, func(w *world) {
			w.files(shop()...)
			w.want("● config: 2 errors")
			w.clickOn("config: 2")
			w.want("config.toml has 2 errors; these are not used:", "• diff.view: ", "• diff.wrap: ", "theme.mode")
			w.keys("esc")
			w.want("● config: 2 errors")
		})
	}
}

func TestStatus(t *testing.T) {
	in(t, 100, 20, nil, func(w *world) {
		s := w.m.View().ProgramStatus
		if s == nil || s.App != "rexiew" || s.Message != "" {
			t.Errorf("before the changes are read the status is %+v", s)
		}
		w.files(shop()...)
		if s := w.m.View().ProgramStatus; s.Message != "reviewing 4 files" {
			t.Errorf("the status says %q", s.Message)
		}
		w.files(shop()[0])
		if s := w.m.View().ProgramStatus; s.Message != "reviewing 1 file" {
			t.Errorf("the status says %q", s.Message)
		}
	})
}

// TestSizes draws every kind of screen at every small size, and some large
// ones. The world checks each.
func TestSizes(t *testing.T) {
	for _, frame := range []string{config.FrameRounded, config.FrameSquare, config.FrameNone} {
		for _, position := range []string{config.PositionRight, config.PositionLeft, config.PositionTop, config.PositionBottom} {
			t.Run(frame+" "+position, func(t *testing.T) {
				t.Parallel()
				in(t, 1, 1, func(o *Options) {
					o.Settings.Panes.Frame, o.Settings.FileList.Position = frame, position
					o.Problems = mistakes(1)
				}, func(w *world) {
					w.files(shop()...)
					for _, width := range []int{1, 2, 4, 20, 50, 71, 72, 80, 170} {
						for _, height := range []int{0, 1, 2, 3, 4, 6, 9, 24} {
							w.send(tea.WindowSizeMsg{Width: width, Height: height})
							w.keys("|", "tab", "j", "?")
							w.keys("j", "esc", "z", "j")
							w.keys("esc", "z")
							w.keys(",", "j", "l", "pgdown", "l", "s", "h", "esc")
						}
					}
				})
			})
		}
	}
}
