// Package field is a place to write text in: a comment of several lines, or
// one line to search with.
//
// It draws no cursor of its own. An input method shows what is being composed
// where the terminal's cursor is, so whoever shows a field puts that cursor
// where Cursor tells.
//
// The cursor goes by characters as the reader sees them: an emoji made of
// several, or a letter with its accents, is one. What one cannot see is drawn
// as its number, so that a text pasted from elsewhere hides nothing.
package field

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/tui/draw"
)

// Field is a text that is being written. Make one with New or NewLine. It is
// not for several goroutines at once.
type Field struct {
	pen    draw.Pen
	line   bool // only one line, which scrolls sideways
	limit  int  // of the text, in bytes
	width  int
	height int // 0 for as many rows as there are

	text string // clean
	layout
	cursor int // the stop it is at
	goal   int // the column it keeps to when it goes up and down, or -1
	top    int // the first row in sight
	left   int // the cells scrolled past at the left, in one line

	// taken is what the keys that cut took out last. Several of them in a
	// row take one text.
	taken   string
	cutting bool
}

// New makes a field for several lines, of up to limit bytes.
func New(limit int) *Field { return newField(limit, false) }

// NewLine makes a field for one line, of up to limit bytes. Lines pasted into
// it are joined with spaces.
func NewLine(limit int) *Field { return newField(limit, true) }

func newField(limit int, line bool) *Field {
	f := &Field{limit: limit, line: line, goal: -1}
	f.lay()
	return f
}

// SetPen changes how text is measured.
func (f *Field) SetPen(pen draw.Pen) {
	if pen != f.pen {
		f.relay(func() { f.pen = pen })
	}
}

// SetSize gives the field its width, and the most rows it may have in sight:
// 0 for as many as there are. The last cell of the width is left to the
// cursor, which can stand after the text.
func (f *Field) SetSize(width, rows int) {
	width, rows = max(width, 0), max(rows, 0)
	if width != f.width {
		f.relay(func() { f.width = width })
	}
	f.height = rows
	f.follow()
}

// relay makes a change after which the text is broken anew, with the cursor at
// the same character.
func (f *Field) relay(change func()) {
	at := f.stops[f.cursor].at
	change()
	f.lay()
	f.cursor, f.goal = f.stopAt(at), -1
	f.follow()
}

func (f *Field) lay() {
	cells := max(f.width-1, 1)
	if f.line {
		cells = 0
	}
	f.layout = lay(f.pen, f.text, cells)
}

// follow scrolls just enough to have the cursor in sight.
func (f *Field) follow() {
	if f.line {
		x := f.stops[f.cursor].cell
		// A text that got shorter is not left scrolled past its end.
		f.left = min(f.left, max(f.stops[len(f.stops)-1].cell-f.width+1, 0))
		f.left = max(min(f.left, x), x-max(f.width-1, 0))
		return
	}
	y, n := f.rowAt(f.cursor), f.Height()
	f.top = min(f.top, len(f.rows)-n)
	f.top = max(min(f.top, y), y-n+1)
}

// Text is what was written.
func (f *Field) Text() string { return f.text }

// SetText puts a text into the field in place of what is there, with the
// cursor at its end. It is taken whole, also when it is over the limit.
func (f *Field) SetText(s string) {
	f.text = f.clean(s)
	f.lay()
	f.taken, f.cutting = "", false
	f.goTo(len(f.stops) - 1)
}

func (f *Field) clean(s string) string {
	s = clean(s)
	if f.line {
		return strings.NewReplacer("\n", " ", "\t", " ").Replace(s)
	}
	return s
}

// Insert puts a text in at the cursor: what was typed or pasted, whatever is
// in it. It reports false when it was more than there is room for, and only
// its start went in.
func (f *Field) Insert(s string) bool {
	s = f.clean(s)
	room := max(f.limit-len(f.text), 0)
	whole := len(s) <= room
	if !whole {
		l := lay(f.pen, s, 0)
		s = s[:l.stops[l.stopAt(room)].at]
	}
	f.cutting = false
	at := f.stops[f.cursor].at
	f.replace(at, at, s)
	return whole
}

// replace puts s in place of the bytes from from up to to, with the cursor
// after it.
func (f *Field) replace(from, to int, s string) {
	f.text = f.text[:from] + s + f.text[to:]
	f.lay()
	// An accent can have joined the letter before it, or what was apart can
	// be one character now. The cursor is after that.
	at := from + len(s)
	n := f.stopAt(at)
	if f.stops[n].at < at && n < len(f.stops)-1 {
		n++
	}
	f.goTo(n)
}

func (f *Field) goTo(stop int) {
	f.cursor, f.goal = stop, -1
	f.follow()
}

// Height is how many rows are in sight.
func (f *Field) Height() int {
	n := len(f.rows)
	if f.height > 0 {
		n = min(n, f.height)
	}
	return n
}

// Rows are the rows in sight of a field of several lines.
func (f *Field) Rows() []Row {
	out := make([]Row, f.Height())
	for i := range out {
		out[i] = f.rows[f.top+i].Row
	}
	return out
}

// More is how many rows are above and below those in sight.
func (f *Field) More() (above, below int) {
	return f.top, len(f.rows) - f.top - f.Height()
}

// View draws the rows in sight in one style, each as wide as the field.
func (f *Field) View(s draw.Style) []draw.Line {
	if f.line {
		l := f.rows[0].Text
		p := f.pen.Part(l, f.left, f.left+f.width)
		row := draw.Join(draw.Blank(p.Lead, s.Ground), f.pen.Line(draw.Run{Text: l.Slice(p.Start, p.End), Style: s}))
		return []draw.Line{f.pen.Fit(row, f.width, s.Ground)}
	}
	out := make([]draw.Line, 0, f.Height())
	for _, r := range f.Rows() {
		out = append(out, f.pen.Fit(f.pen.Line(draw.Run{Text: r.Text, Style: s}), f.width, s.Ground))
	}
	return out
}

// Cursor is the cell and the row the terminal's cursor is to be at, from the
// top left corner of what is in sight. It is always in the field.
func (f *Field) Cursor() (x, y int) {
	if f.line {
		return f.stops[f.cursor].cell - f.left, 0
	}
	// The spaces at the end of a full row have no room.
	return min(f.column(f.cursor), max(f.width-1, 0)), f.rowAt(f.cursor) - f.top
}

// Press puts the cursor on the character at cell x of row y, or at the end of
// the row when it is after that.
func (f *Field) Press(x, y int) {
	f.cutting = false
	if f.line {
		f.goTo(f.near(0, f.left+max(x, 0)))
		return
	}
	if x >= f.width-1 { // the cell that only the cursor is in
		x = math.MaxInt
	}
	y = min(max(y, 0), f.Height()-1)
	f.goTo(f.near(f.top+y, max(x, 0)))
}

// first is the first rune of the character after a stop, or of the newline.
func (f *Field) first(stop int) rune {
	r, _ := utf8.DecodeRuneInString(f.text[f.stops[stop].at:])
	return r
}

// wordLeft is the start of the word before the cursor, and wordRight the end
// of the one after it.
func (f *Field) wordLeft() int {
	i := f.cursor
	for i > 0 && kindOf(f.first(i-1)) == apart {
		i--
	}
	if i > 0 {
		for k := kindOf(f.first(i - 1)); i > 0 && kindOf(f.first(i-1)) == k; {
			i--
		}
	}
	return i
}

func (f *Field) wordRight() int {
	i, end := f.cursor, len(f.stops)-1
	for i < end && kindOf(f.first(i)) == apart {
		i++
	}
	if i < end {
		for k := kindOf(f.first(i)); i < end && kindOf(f.first(i)) == k; {
			i++
		}
	}
	return i
}

// lineStart and lineEnd are the ends of the cursor's line, over all of its
// rows.
func (f *Field) lineStart() int {
	i := f.cursor
	for i > 0 && f.first(i-1) != '\n' {
		i--
	}
	return i
}

func (f *Field) lineEnd() int {
	i := f.cursor
	for i < len(f.stops)-1 && f.first(i) != '\n' {
		i++
	}
	return i
}

// vertical moves the cursor by rows. Past the first and the last row it goes
// to the start and the end of the text.
func (f *Field) vertical(rows int) {
	goal := f.goal
	if goal < 0 {
		goal = f.column(f.cursor)
	}
	to := f.rowAt(f.cursor) + rows
	switch {
	case to < 0 && rows == -1:
		f.goTo(0)
	case to >= len(f.rows) && rows == 1:
		f.goTo(len(f.stops) - 1)
	default:
		f.goTo(f.near(min(max(to, 0), len(f.rows)-1), goal))
	}
	f.goal = goal
}

// remove deletes what is between the cursor and another stop. What is cut can
// be put back.
func (f *Field) remove(to int, cut bool) {
	from, to := f.stops[min(f.cursor, to)].at, f.stops[max(f.cursor, to)].at
	if from == to {
		return
	}
	if cut {
		s := f.text[from:to]
		switch {
		case !f.cutting:
			f.taken = s
		case from == f.stops[f.cursor].at:
			f.taken += s
		default:
			f.taken = s + f.taken
		}
	}
	f.cutting = cut
	f.replace(from, to, "")
}
