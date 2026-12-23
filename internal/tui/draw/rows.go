package draw

import (
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// View is a pane as it is now: as many lines as it is high, each as wide as it
// is, and what can be pressed, both from its top left corner.
type View struct {
	Lines  []Line
	Places Places
}

// Rows draws the rows of a pane w cells wide that are in sight, with the bar at
// their right. onBar is the target of a press on the bar, or nil to have none
// drawn. row gives a row in the cells there are for it, and the target of a
// press on it, or nil when it has none.
func (p Pen) Rows(b Bar, w int, t *theme.Theme, onBar any, row func(n, w int) (Line, any)) View {
	v := View{Lines: make([]Line, b.Room)}
	if w == 0 || b.Room == 0 {
		return v
	}
	room, ground := w, t.Plain.Ground
	if onBar != nil {
		room--
	}
	for y := range b.Room {
		var l Line
		if n := b.Top + y; n < b.Total {
			var target any
			l, target = row(n, room)
			if target != nil && room > 0 {
				v.Places = append(v.Places, Place{Y: y, W: room, H: 1, Target: target})
			}
		}
		l = p.Fit(l, room, ground)
		if onBar != nil {
			l = Join(l, b.Cell(y, t))
		}
		v.Lines[y] = l
	}
	if onBar != nil && b.Shown() {
		v.Places = append(v.Places, Place{X: room, W: 1, H: b.Room, Target: onBar})
	}
	return v
}

// CutStart is l in at most w cells, without its start when it is longer: the
// end of a path tells the files of a folder apart, and the lines a comment is on
// stand there. In one cell it is nothing, as "…" alone tells nothing.
func (p Pen) CutStart(l text.Line, w int) text.Line {
	wide := p.Width(l)
	if wide <= w {
		return l
	}
	if w < 2 {
		return text.Line{}
	}
	part := p.Part(l, wide-w+1, wide)
	return text.Concat(text.Const("…"), l.Slice(part.Start, part.End))
}
