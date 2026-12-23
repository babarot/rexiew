package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// pickList is the rows of a popup to pick one from: which one is chosen, and
// which are in sight. When not all are, the last row tells how many more there
// are.
type pickList struct {
	n    int // how many there are
	at   int
	top  int
	room int  // the rows of the screen
	free bool // the wheel moved them
	// tapped is the row that was clicked, which the next click uses, or -1.
	tapped int
	taps   int // the number of the last first click
}

// pickTarget is a row of such a list, and pickMsg the end of the time for the
// second click on one.
type (
	pickTarget     struct{ n int }
	pickTapOverMsg struct{ taps int }
)

func (l *pickList) Down(n int) { l.goTo(l.at + n) }

func (l *pickList) Page(n int) { l.Down(n * max(l.rows()-1, 1)) }

func (l *pickList) HalfPage(n int) { l.Down(n * max(l.rows()/2, 1)) }

func (l *pickList) goTo(at int) {
	l.at, l.free = max(min(at, l.n-1), 0), false
	l.fit()
}

// set gives the list another number of rows.
func (l *pickList) set(n, at int) {
	l.n, l.tapped = n, -1
	l.goTo(at)
}

// rows is how many rows there are for what can be picked.
func (l *pickList) rows() int {
	if l.n > l.room && l.room > 1 {
		return l.room - 1
	}
	return max(l.room, 0)
}

func (l *pickList) fit() {
	if !l.free {
		l.top = max(min(l.top, l.at), l.at-l.rows()+1)
	}
	l.top = max(min(l.top, l.n-l.rows()), 0)
}

func (l *pickList) scroll(n int) {
	l.free = true
	l.top += n
	l.fit()
}

func (l *pickList) size(rows int) {
	l.room = max(rows, 0)
	l.fit()
}

// tap is a click on row n, and reports whether it is the second one there.
func (l *pickList) tap(n int) (again bool) {
	if l.tapped == n {
		l.tapped = -1
		return true
	}
	l.goTo(n)
	l.tapped = n
	l.taps++
	return false
}

// waitTap ends the time for the second click.
func (m *model) waitTap(taps int) tea.Cmd {
	return tea.Tick(askTime, func(time.Time) tea.Msg { return pickTapOverMsg{taps} })
}

// picker is a popup with such a list.
type picker interface{ picks() *pickList }

func (m *model) onPickTapOver(msg pickTapOverMsg) {
	if p, ok := m.over.(picker); ok && p.picks().taps == msg.taps {
		p.picks().tapped = -1
	}
}

// viewPicks draws the rows in sight, the first of them at row y of the popup.
func (m *model) viewPicks(l *pickList, w, y int, row func(n int) draw.Line) (lines []draw.Line, places draw.Places) {
	end := min(l.top+l.rows(), l.n)
	for n := l.top; n < end; n++ {
		places = append(places, draw.Place{Y: y + len(lines), W: w, H: 1, Target: pickTarget{n}})
		lines = append(lines, row(n))
	}
	if more := l.n - end; more > 0 && len(lines) < l.room {
		lines = append(lines, m.faintRow(text.Concat(text.Const("… "), text.Int(more), text.Const(" more"))))
	}
	return lines, places
}

// faintRow is a row of a popup that cannot be chosen.
func (m *model) faintRow(t text.Line) draw.Line {
	in := m.theme.Plain
	return draw.Join(draw.Blank(1, in.Ground), m.pen.Line(draw.Run{Text: text.Concat(text.Const("  "), t), Style: draw.Style{Ink: in.Faint, Ground: in.Ground}}))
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

// age is how long ago something was, in as few characters as can be.
func age(t, now time.Time) text.Line {
	d := now.Sub(t)
	const day = 24 * time.Hour
	switch {
	case d < time.Minute:
		return text.Const("now")
	case d < time.Hour:
		return text.Concat(text.Int(int(d/time.Minute)), text.Const("m"))
	case d < day:
		return text.Concat(text.Int(int(d/time.Hour)), text.Const("h"))
	case d < 7*day:
		return text.Concat(text.Int(int(d/day)), text.Const("d"))
	case d < 365*day:
		return text.Concat(text.Int(int(d/(7*day))), text.Const("w"))
	}
	return text.Concat(text.Int(int(d/(365*day))), text.Const("y"))
}
