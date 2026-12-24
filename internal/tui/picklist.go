package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// pickList is the rows of a popup to pick one from: which one is chosen, and
// which are in sight. When not all are, the last row tells how many more there
// are.
type pickList struct {
	window
	n    int // how many there are
	at   int
	room int // the rows of the screen
	// clicks are those on a row. The second one uses it.
	clicks twice[int]
}

// window is which rows of a list are in sight.
type window struct{ top int }

// fit keeps the window within n rows, of which it has room for some, and row at,
// that is chosen, in sight. With head the row above that is its heading, which
// comes with it from the top.
func (w *window) fit(n, room, at int, head bool) {
	if head && at-1 < w.top {
		w.top = at - 1
	}
	w.top = max(min(w.top, at), at-room+1)
	w.top = max(min(w.top, n-room), 0)
}

// twice tells the second click on a row from the first.
type twice[T comparable] struct {
	row T
	timer
}

// waits reports whether the next click on row is the second one.
func (t *twice[T]) waits(row T) bool { return t.runs && t.row == row }

// click reports whether this is the second click on row. After the first one,
// the command ends the time there is for that.
func (t *twice[T]) click(row T) (cmd tea.Cmd, second bool) {
	if t.waits(row) {
		t.stop()
		return nil, true
	}
	t.row = row
	return t.after(askTime, func() tea.Cmd { return nil }), false
}

// pickTarget is a row of such a list.
type pickTarget struct{ n int }

func (l *pickList) Down(n int) { l.goTo(l.at + n) }

func (l *pickList) Page(n int) { l.Down(n * max(l.rows()-1, 1)) }

func (l *pickList) HalfPage(n int) { l.Down(n * max(l.rows()/2, 1)) }

func (l *pickList) goTo(at int) {
	l.at = max(min(at, l.n-1), 0)
	l.fit()
}

// set gives the list another number of rows.
func (l *pickList) set(n, at int) {
	l.n = n
	l.clicks.stop()
	l.goTo(at)
}

// rows is how many rows there are for what can be picked.
func (l *pickList) rows() int {
	if l.n > l.room && l.room > 1 {
		return l.room - 1
	}
	return max(l.room, 0)
}

func (l *pickList) fit() { l.window.fit(l.n, l.rows(), l.at, false) }

// scroll is the wheel, which goes through the rows one by one. So it does the
// same in a list that is all in sight.
func (l *pickList) scroll(n int) {
	l.clicks.stop()
	l.Down(n / wheelRows)
}

func (l *pickList) size(rows int) {
	l.room = max(rows, 0)
	l.fit()
}

// tap is a click on row n, which chooses it. It reports what twice.click does.
func (l *pickList) tap(n int) (cmd tea.Cmd, second bool) {
	if cmd, second = l.clicks.click(n); !second {
		l.goTo(n)
	}
	return cmd, second
}

// viewPicks draws the rows in sight, the first of them at row y of the popup, and
// with note how many more there are.
func (m *model) viewPicks(l *pickList, w, y int, row func(n int) draw.Line, note func(t text.Line) draw.Line) (lines []draw.Line, places draw.Places) {
	end := min(l.top+l.rows(), l.n)
	for n := l.top; n < end; n++ {
		places = append(places, draw.Place{Y: y + len(lines), W: w, H: 1, Target: pickTarget{n}})
		lines = append(lines, row(n))
	}
	if more := l.n - end; more > 0 && len(lines) < l.room {
		lines = append(lines, note(text.Concat(text.Const("… "), text.Int(more), text.Const(" more"))))
	}
	return lines, places
}

// noteRow is a row of a popup that cannot be chosen, and faintRow one that begins
// where the text of those that can be does.
func (m *model) noteRow(t text.Line) draw.Line {
	in := m.theme.Plain
	return draw.Join(draw.Blank(1, in.Ground), m.pen.Line(draw.Run{Text: t, Style: draw.Style{Ink: in.Faint, Ground: in.Ground}}))
}

func (m *model) faintRow(t text.Line) draw.Line { return m.noteRow(text.Concat(text.Const("  "), t)) }

// rowOn is what a row that can be chosen is drawn on, and the mark it begins with.
func (m *model) rowOn(chosen bool) (on theme.Surface, mark text.Line) {
	if chosen {
		return m.theme.Selected, text.Const("▎")
	}
	return m.theme.Plain, text.Const(" ")
}

// fullRow is a row with runs on the ground of on, w columns wide.
func (m *model) fullRow(on theme.Surface, w int, runs ...draw.Run) draw.Line {
	return m.padded(m.pen.Fit(m.pen.Line(runs...), max(w-2, 0), on.Ground), w)
}

// padded is a row of a popup, w columns wide, with a blank at both ends.
func (m *model) padded(l draw.Line, w int) draw.Line {
	ground := m.theme.Plain.Ground
	return draw.Join(draw.Blank(min(1, w), ground), l, draw.Blank(max(min(1, w-1), 0), ground))
}

// popupTitle is the title of a popup.
func (m *model) popupTitle(t text.Line) []draw.Run {
	in := m.theme.Plain
	return []draw.Run{{Text: t, Style: draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true}}}
}

// quarter is the place of a popup with need rows inside, which is w wide: a
// quarter down the screen, or on a narrow one across it, below the header.
func (m *model) quarter(rows, w, need int) area {
	need += 2
	if m.narrow() {
		return area{0, min(2, rows), m.width, max(min(need, rows-2), 0)}
	}
	w = min(w, m.width-8)
	y := max(min(rows/4, rows-need), min(1, rows))
	return area{(m.width - w) / 2, y, w, min(need, rows-y)}
}
