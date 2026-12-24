package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

func (w *world) press(x, y int) {
	w.t.Helper()
	w.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func (w *world) dragTo(x, y int) {
	w.t.Helper()
	w.send(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// scrollbar is a scrollbar of the screen, by its place, without its arrows.
type scrollbar struct{ x, top, rows int }

// scrollbars are those that can be pressed now. Nothing else is one cell wide
// and has several rows, but for the gap.
func (w *world) scrollbars() []scrollbar {
	var out []scrollbar
	for _, p := range w.m.screen().places {
		if _, gap := p.Target.(gapPlace); p.W == 1 && p.H >= 3 && !gap {
			out = append(out, scrollbar{p.X, p.Y + 1, p.H - 2})
		}
	}
	return out
}

// thumb is where the thumb of a scrollbar begins on the screen, and its rows.
func (w *world) thumb(b scrollbar) (y, rows int) {
	w.t.Helper()
	lines := strings.Split(w.text(), "\n")
	y = -1
	for i := b.top; i < b.top+b.rows; i++ {
		if ansi.Cut(lines[i], b.x, b.x+1) != "█" {
			continue
		}
		if y < 0 {
			y = i
		}
		rows++
	}
	if y < 0 {
		w.t.Fatalf("there is no thumb in column %d:\n%s", b.x, w.text())
	}
	return y, rows
}

func manyFiles(n int) []changes.File {
	var out []changes.File
	for i := range n {
		out = append(out, changed(fmt.Sprintf("f%03d.txt", i), "", numbered("new", 3)))
	}
	return out
}

// TestDragBars drags every scrollbar there is by its thumb.
func TestDragBars(t *testing.T) {
	t.Parallel()
	bottom := func(o *Options) { o.Settings.FileList.Position = config.PositionBottom }
	pull := func(w *world) {
		pr := shopPR()
		pr.Body = messageOf(strings.ReplaceAll(numbered("word", 200), "\n", "\n\n"))
		w.openPR(pr)
	}
	long := func(w *world) { w.files(changed("a.txt", "", numbered("new", 3_000))) }
	for _, tt := range []struct {
		name          string
		width, height int
		change        func(*Options)
		open          func(w *world)
		which         int
	}{
		{"the diff", 170, 20, nil, long, 0},
		{"the diff on a narrow screen", 50, 20, nil, long, 0},
		{"the diff beside a line to find", 170, 20, nil, func(w *world) { long(w); w.keys("ctrl+f") }, 0},
		{"the list", 170, 40, nil, func(w *world) { w.files(manyFiles(300)...) }, 0},
		{"the list below", 170, 30, bottom, func(w *world) { w.files(manyFiles(300)...) }, 0},
		{"the text of a pull request", 170, 20, nil, pull, 0},
		// Wide enough for the keys to take one row for every item.
		{"the text on a narrow screen", 50, 20, nil, pull, 0},
		{"the list of a pull request", 170, 14, nil, pull, 1},
		{"the keys", 170, 20, nil, func(w *world) { long(w); w.keys("?") }, 0},
		{"the keys on a narrow screen", 50, 14, nil, func(w *world) { long(w); w.keys("?") }, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in(t, tt.width, tt.height, tt.change, func(w *world) {
				tt.open(w)
				bars := w.scrollbars()
				if len(bars) <= tt.which {
					t.Fatalf("there are %d scrollbars:\n%s", len(bars), w.text())
				}
				b := bars[tt.which]
				cursor := w.m.diff.Place()
				for part := 0; ; part++ {
					before := w.text()
					y, rows := w.thumb(b)
					if part == rows {
						break
					}
					// Taken by any part of it, the thumb does not move.
					w.press(b.x, y+part)
					if now, _ := w.thumb(b); now != y {
						t.Fatalf("pressed on row %d of the thumb it went from %d to %d", part, y, now)
					}
					end := b.top + b.rows - rows
					// The mouse need not stay in the column.
					if end > y+1 {
						w.dragTo(b.x-7, y+part+1)
						if now, _ := w.thumb(b); now != y+1 {
							t.Fatalf("a row down the thumb went from %d to %d", y, now)
						}
					}
					w.dragTo(b.x, tt.height+50)
					if now, _ := w.thumb(b); now != end {
						t.Fatalf("at the end the thumb is at %d and not at %d:\n%s", now, end, w.text())
					}
					last := w.text()
					w.dragTo(b.x, 0)
					if now, _ := w.thumb(b); now != b.top {
						t.Fatalf("at the start the thumb is at %d and not at %d:\n%s", now, b.top, w.text())
					}
					w.dragTo(b.x, tt.height-1)
					if w.text() != last {
						t.Error("the end is not where it was")
					}
					w.dragTo(b.x, y+part)
					w.send(tea.MouseReleaseMsg{X: b.x, Y: y + part, Button: tea.MouseLeft})
					w.dragTo(b.x, 0)
					if part > 0 && w.text() != before { // the press can have moved the focus
						t.Errorf("back where it was pressed the screen is\n%sand was\n%s", w.text(), before)
					}
				}
				if now := w.m.diff.Place(); fmt.Sprint(now) != fmt.Sprint(cursor) && tt.which == 0 && !strings.HasPrefix(tt.name, "the diff") {
					t.Error("the diff moved too")
				}
				if tt.name == "the diff" && w.m.diffRow() != 0 {
					t.Errorf("the cursor went to row %d", w.m.diffRow())
				}
			})
		})
	}
}

// TestBarOverPopup has a popup close while its scrollbar is held.
func TestBarOverPopup(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("new", 300)))
		w.keys("?")
		b := w.scrollbars()[0]
		y, _ := w.thumb(b)
		w.press(b.x, y)
		w.m.closePopup()
		before := w.text()
		w.dragTo(b.x, 19)
		w.send(tea.MouseReleaseMsg{})
		if w.text() != before {
			t.Errorf("what was behind the popup moved:\n%s", w.text())
		}
	})
}

// TestBarWhileWriting scrolls, as the wheel does, and leaves what is written.
func TestBarWhileWriting(t *testing.T) {
	in(t, 170, 30, func(o *Options) { o.Settings.FileList.Position = config.PositionBottom }, func(w *world) {
		w.files(append(manyFiles(30), changed("z.txt", "", numbered("new", 300)))...)
		w.keys("F", "c")
		w.types("half a thought")
		bars := w.scrollbars()
		if len(bars) != 2 {
			t.Fatalf("there are %d scrollbars:\n%s", len(bars), w.text())
		}
		for _, b := range bars {
			w.press(b.x, b.top)
			w.dragTo(b.x, 29)
			w.dragTo(b.x, 0)
			w.send(tea.MouseReleaseMsg{})
			if !w.m.writing() || w.m.set.Len() != 0 {
				t.Fatalf("the scrollbar ended the comment:\n%s", w.text())
			}
		}
		w.want("f000.txt")
		w.types(" and the rest")
		w.want("half a thought and the rest")
	})
}

// facing tells whether the sides of the panes that face the gap, and the mark in it,
// are drawn in the color of the focus.
func (w *world) facing() (before, after, mark bool) {
	w.t.Helper()
	l, p := w.m.layout(), w.m.screen()
	at := func(x, y int) (string, bool) {
		for _, r := range p.lines[y].Runs() {
			if n := w.m.pen.Width(r.Text); x < n {
				return string([]rune(r.Text.String())[x]), r.Ink == w.m.theme.Plain.Frame
			} else {
				x -= n
			}
		}
		return "", false
	}
	x, y, dx, dy := l.gap.x, l.gap.y+l.gap.h/2, 1, 0
	sign := "⋮"
	if l.stacked {
		x, y, dx, dy = (l.gap.w-1)/2, l.gap.y, 0, 1
		sign = "⋯"
	}
	_, before = at(x-dx, y-dy)
	_, after = at(x+dx, y+dy)
	got, mark := at(x, y)
	if framed := w.m.framed(); framed != (got == sign) {
		w.t.Errorf("the gap has %q in the middle, and there are frames: %v", got, framed)
	}
	return before, after, mark
}

// TestDragGap drags the gap where the list can be, with every kind of frame.
func TestDragGap(t *testing.T) {
	t.Parallel()
	for _, position := range []string{config.PositionRight, config.PositionLeft, config.PositionTop, config.PositionBottom} {
		for _, frame := range []string{config.FrameRounded, config.FrameSquare, config.FrameNone} {
			t.Run(position+" "+frame, func(t *testing.T) {
				in(t, 170, 40, func(o *Options) {
					o.Settings.FileList.Position, o.Settings.Panes.Frame = position, frame
				}, func(w *world) {
					w.files(shop()...)
					stacked := position == config.PositionTop || position == config.PositionBottom
					gap := func() (x, y int) { g := w.m.layout().gap; return g.x, g.y }
					kept := func() (now, stored int) {
						if stacked {
							return w.m.layout().list.h, w.store.rows
						}
						return w.m.layout().list.w, w.store.columns
					}
					if before, after, mark := w.facing(); frame != config.FrameNone && (before && after || mark) {
						t.Error("the gap is lit while nobody holds it")
					}
					focus := w.m.listFocused()
					x, y := gap()
					w.press(x+3*dir(stacked), y+3*dir(!stacked))
					if before, after, mark := w.facing(); frame != config.FrameNone && (!before || !after || !mark) {
						t.Errorf("held, the gap is lit: %v, %v, its mark %v", before, after, mark)
					}
					// The gap goes where the mouse is, whichever way.
					for _, by := range []int{3, 5, -2, 1} {
						x, y = x+by*dir(!stacked), y+by*dir(stacked)
						w.dragTo(x, y)
						w.pass(gapPause)
						if gx, gy := gap(); !stacked && gx != x || stacked && gy != y {
							// Below and above there are few rows to give.
							if now, _ := kept(); !stacked || now != minListRows {
								t.Errorf("the mouse is at %d, %d and the gap at %d, %d", x, y, gx, gy)
							}
						}
					}
					if _, stored := kept(); stored != 0 {
						t.Errorf("%d is kept while it is dragged", stored)
					}
					// From one end of the screen to the other it stays within what the
					// panes need.
					least, most := 170*minPercent/100, 170*maxPercent/100
					if stacked {
						least, most = minListRows, 40-minDiffRows
					}
					seen := map[int]bool{}
					for _, to := range []int{0, 300, 0} {
						w.dragTo(to, to)
						w.pass(gapPause)
						now, _ := kept()
						seen[now] = true
					}
					if len(seen) != 2 || !seen[least] || !seen[most] {
						t.Errorf("at the ends of the screen the sizes are %v, not %d and %d", seen, least, most)
					}
					w.send(tea.MouseReleaseMsg{})
					if before, after, mark := w.facing(); frame != config.FrameNone && (before && after || mark) {
						t.Error("the gap is lit after the release")
					}
					now, stored := kept()
					if now != stored || now == 0 {
						t.Errorf("%d is kept, and it is %d", stored, now)
					}
					w.dragTo(50, 20)
					w.pass(time.Second)
					if after, _ := kept(); after != now {
						t.Error("it goes on after the release")
					}
					if w.m.listFocused() != focus {
						t.Error("the gap took the focus")
					}
				})
			})
		}
	}
}

func dir(is bool) int {
	if is {
		return 1
	}
	return 0
}

// TestGapPause has the panes take their new size once for many moves of the
// mouse, and have the last of them in the end.
func TestGapPause(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		width := func() int { return w.m.layout().list.w }
		at := func(x int) { w.dragTo(x, 9) }
		w.press(w.m.layout().gap.x, 20)
		at(120)
		if width() != 49 {
			t.Errorf("the first move makes the list %d wide", width())
		}
		for x := 119; x > 100; x-- {
			at(x)
		}
		if width() != 49 {
			t.Errorf("in the pause the list is %d wide", width())
		}
		w.pass(gapPause)
		if width() != 68 {
			t.Errorf("after the pause the list is %d wide", width())
		}
		// The release does not wait.
		at(90)
		w.send(tea.MouseReleaseMsg{X: 90, Y: 9})
		if width() != 79 || w.store.columns != 79 {
			t.Errorf("released it is %d wide and %d is kept", width(), w.store.columns)
		}
		// A press alone keeps nothing, nor does a mouse that goes along the gap.
		w.store.columns = 0
		w.press(w.m.layout().gap.x, 20)
		w.dragTo(w.m.layout().gap.x, 25)
		w.send(tea.MouseReleaseMsg{})
		if w.store.columns != 0 {
			t.Errorf("%d is kept of a drag that went nowhere", w.store.columns)
		}
	})
}

// TestLostRelease has whatever tells that the button is up end a drag.
func TestLostRelease(t *testing.T) {
	t.Parallel()
	for name, ends := range map[string]func(w *world){
		"the mouse moves without a button": func(w *world) { w.send(tea.MouseMotionMsg{X: 60, Y: 9}) },
		"a key":                            func(w *world) { w.keys("j") },
		"the wheel":                        func(w *world) { w.send(tea.MouseWheelMsg{X: 9, Y: 9, Button: tea.MouseWheelDown}) },
		"a press elsewhere":                func(w *world) { w.press(30, 9) },
		"another button":                   func(w *world) { w.send(tea.MouseClickMsg{X: 9, Y: 9, Button: tea.MouseRight}) },
		"another size":                     func(w *world) { w.send(tea.WindowSizeMsg{Width: 160, Height: 40}) },
		"a size without a list":            func(w *world) { w.send(tea.WindowSizeMsg{Width: 50, Height: 40}) },
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 170, 40, nil, func(w *world) {
				w.files(changed("a.txt", "", numbered("new", 300)))
				w.press(w.m.layout().gap.x, 20)
				w.dragTo(120, 9)
				w.dragTo(110, 9)
				ends(w)
				if w.m.holdsGap() {
					t.Error("the gap is still held")
				}
				if w.store.columns != 59 {
					t.Errorf("%d is kept, not the last size", w.store.columns)
				}
				w.dragTo(90, 9)
				w.pass(time.Second)
				w.send(tea.WindowSizeMsg{Width: 170, Height: 40})
				if n := w.m.layout().list.w; n != 59 {
					t.Errorf("the list still goes with the mouse, and is %d wide", n)
				}
			})
			if name == "the wheel" { // that leaves other drags be
				return
			}
			in(t, 170, 40, nil, func(w *world) {
				w.files(changed("a.txt", "", numbered("new", 300)))
				b := w.scrollbars()[0]
				w.press(b.x, b.top)
				ends(w)
				before := w.text()
				w.dragTo(b.x, 30)
				if w.text() != before {
					t.Error("the scrollbar still goes with the mouse")
				}
			})
		})
	}
}

// TestDragWhileWriting makes room for a comment while it is written.
func TestDragWhileWriting(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("c")
		w.types("half a thought")
		w.press(w.m.layout().gap.x, 20)
		for x := 130; x > 60; x -= 7 {
			w.dragTo(x, 20)
			w.pass(gapPause)
			w.want("half a thought")
		}
		w.send(tea.MouseReleaseMsg{})
		w.types(", and the rest")
		w.want("half a thought, and the rest")
		if w.m.set.Len() != 0 {
			t.Error("the drag saved the comment")
		}
		w.keys("enter")
		w.want("comment added")
	})
}

// owner is what a press at a cell is for.
func (w *world) owner(x, y int) any { return w.m.screen().places.At(x, y).Target }

// TestFinger presses the blanks beside what is small on a narrow screen.
func TestFinger(t *testing.T) {
	in(t, 50, 40, nil, func(w *world) {
		w.files(shop()...)
		// All from the name of the tab on goes to the next one.
		x, y := w.at("1 Changes ›")
		for i, want := range map[int]any{-4: nil, -3: keymap.TabAllFiles, 0: keymap.TabAllFiles, 9: keymap.TabAllFiles, 49 - x: keymap.TabAllFiles} {
			if got := w.owner(x+i, y); got != want {
				t.Errorf("cell %d of the tabs is for %v, not %v", i, got, want)
			}
		}
		for _, tap := range []struct{ on, to string }{{"1 Changes", "2 Files ›"}, {"2/3", "3 PR ›"}, {"›  ", "1 Changes ›"}} {
			w.clickOn(tap.on)
			w.want(tap.to)
		}
		// The ways to the other files stand off from the name.
		x, y = w.at("‹  cart/cart.go  ›")
		wide := len("‹  cart/cart.go  ›") - 4
		for i, want := range map[int]any{-1: keymap.PrevFile, 0: keymap.PrevFile, 1: keymap.PrevFile, 2: keymap.ListHide, 3: keymap.ListHide,
			wide - 3: keymap.ListHide, wide - 2: keymap.NextFile, wide - 1: keymap.NextFile, wide + 2: keymap.NextFile} {
			if got := w.owner(x+i, y); got != want {
				t.Errorf("cell %d of the file is for %v, not %v", i, got, want)
			}
		}
		// The dot between two hints is of the left one.
		x, y = w.at(" · ")
		for w.m.screen().places.At(x, y).Target == nil || y < 30 {
			lines := strings.Split(w.text(), "\n")
			y++
			if y >= len(lines) {
				t.Fatalf("there are no hints:\n%s", w.text())
			}
			if before, _, ok := strings.Cut(lines[y], " · "); ok {
				x = len([]rune(before))
			}
		}
		left, right := w.owner(x-1, y), w.owner(x+3, y)
		if left == nil || right == nil || left == right {
			t.Fatalf("the hints are %v and %v", left, right)
		}
		for i, want := range []any{left, left, right} {
			if got := w.owner(x+i, y); got != want {
				t.Errorf("cell %d between two hints is for %v, not %v", i, got, want)
			}
		}
		// A blank in a line of the diff is that of the line.
		x, y = w.at("Total adds")
		if _, ok := w.owner(x+5, y).(diffPlace); !ok {
			t.Errorf("a blank in a line is for %v", w.owner(x+5, y))
		}

		// The buttons below a line, and those of a comment.
		w.click(x, y)
		x, y = w.at("+ comment")
		button := w.owner(x, y)
		if w.owner(x-3, y) != button || w.owner(x-1, y) != button {
			t.Error("the blanks before a button are not of it")
		}
		w.click(x-3, y)
		if !w.m.writing() {
			t.Fatalf("a tap beside + comment does not begin one:\n%s", w.text())
		}
		w.types("one")
		w.keys("enter")
		x, y = w.at("edit · delete")
		edit, del := w.owner(x, y), w.owner(x+8, y)
		for i, want := range map[int]any{-1: edit, 4: edit, 5: edit, 6: del, 13: del} {
			if got := w.owner(x+i, y); got != want {
				t.Errorf("cell %d of the buttons of a comment is for %v, not %v", i, got, want)
			}
		}
		if got := w.owner(x-2, y); got == edit || got == nil {
			t.Errorf("the frame of a comment is for %v", got)
		}
		w.click(x-1, y)
		if !w.m.writing() {
			t.Error("a tap beside edit does not edit")
		}
		w.keys("esc")

		// Below a popup the hints reach as far, and the popup is not closed.
		w.keys("?")
		x, y = w.at("esc close")
		if got := w.owner(x+len("esc close")+2, y); got != keymap.Escape {
			t.Errorf("beside the key of a popup is %v", got)
		}
	})
	// A mouse needs no more than what is seen.
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		x, y := w.at("? all keys")
		if got := w.owner(x-1, y); got != nil {
			t.Errorf("the blank before a hint is for %v", got)
		}
	})
}
