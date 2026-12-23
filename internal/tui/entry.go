package tui

import (
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/field"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// entry is a line to write in that begins with what was written the last time.
// That is selected: what is typed takes its place, and to go on with it takes
// no key.
type entry struct {
	field    *field.Field
	selected bool
}

func newEntry(limit int, before string, pen draw.Pen) entry {
	e := entry{field: field.NewLine(limit)}
	e.field.SetPen(pen)
	if before != "" {
		e.field.SetText(before)
		e.selected = e.text() != ""
	}
	return e
}

func (e *entry) text() string { return e.field.Text() }

// insert writes s, and reports whether the text is another one now.
func (e *entry) insert(s string) bool {
	was := e.text()
	if e.selected {
		e.field.SetText("")
		e.selected = false
	}
	e.field.Insert(s)
	return e.text() != was
}

// key is insert for a key that writes nothing. One that deletes takes all that
// is selected.
func (e *entry) key(name string) bool {
	was := e.text()
	known := e.field.Key(name)
	switch {
	case e.selected && e.text() != was:
		e.field.SetText("")
		e.selected = false
	case known:
		e.selected = false
	}
	return e.text() != was
}

// press puts the cursor at cell x.
func (e *entry) press(x int) {
	e.selected = false
	e.field.Press(x, 0)
}

// cursor is the cell of the terminal's cursor.
func (e *entry) cursor() int {
	x, _ := e.field.Cursor()
	return x
}

// view draws it w cells wide, or help while nothing is written.
func (e *entry) view(pen draw.Pen, on theme.Surface, chosen theme.Fill, w int, help text.Line) draw.Line {
	if e.text() == "" {
		return pen.Fit(pen.Line(draw.Run{Text: help, Style: draw.Style{Ink: on.Faint, Ground: on.Ground}}), w, on.Ground)
	}
	style := draw.Style{Ink: on.Text, Ground: on.Ground}
	if !e.selected {
		return pen.Fit(e.field.View(style)[0], w, on.Ground)
	}
	// Drawn in the cells the text takes only, not in all there are.
	l := e.field.Rows()[0].Text
	used := pen.Width(l)
	p := pen.Part(l, max(used-max(w-1, 0), 0), used)
	return pen.Fit(draw.Join(draw.Blank(p.Lead, on.Ground), pen.Line(draw.Run{Text: l.Slice(p.Start, p.End), Style: draw.Style{Ink: chosen.Text, Ground: chosen.Ground}})), w, on.Ground)
}
