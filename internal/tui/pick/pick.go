// Package pick is the text of a pane that a drag of the mouse chooses: from
// which character to which, how that looks, and what of it goes into a copy.
//
// A pane tells what stands in a row of it, as Row, and where the mouse is, as a
// Point made from one. The rest is the same for lines of code, for rendered
// Markdown and for messages.
package pick

import (
	"math"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// Row is a row of the screen with text that can be chosen.
type Row struct {
	Text text.Line
	// From and To are the bytes of Text that the row shows, from cell X on.
	// What it shows of them can begin further to the right, at Left, when it is
	// scrolled sideways.
	From, To int
	X, Left  int
	// Glue is how it goes on from the row before it.
	Glue markdown.Glue
	// drawn are the bytes that are drawn and are no text, in order.
	drawn []span
}

type span struct{ from, to int }

// Whole is a row that shows all of t from cell x on.
func Whole(t text.Line, x int) Row { return Row{Text: t, To: len(t.String()), X: x, Left: x} }

// Markdown is a row of rendered Markdown that is drawn from cell x on. The marks
// of a list are text to whoever reads them. The bars of a quote are not, nor is
// what stands before code or before a row that only goes on.
func Markdown(r markdown.Row, x int) Row {
	parts := make([]text.Line, len(r.Runs))
	var drawn []span
	at := 0
	for i, run := range r.Runs {
		parts[i] = run.Text
		end := at + len(run.Text.String())
		side := run.Kind == markdown.Title && run.Text.String() == " " && (i == 0 || i == len(r.Runs)-1)
		if side || i < r.Lead && (r.Glue != markdown.NewLine || r.Code != nil || run.Text.String() == "│ ") {
			drawn = append(drawn, span{at, end})
		}
		at = end
	}
	row := Whole(text.Concat(parts...), x)
	row.Glue, row.drawn = r.Glue, drawn
	return row
}

// Broken are the rows that all was broken into between its words, each drawn
// from cell x on.
func Broken(all text.Line, rows []text.Line, x int) []Row {
	out := make([]Row, len(rows))
	rest := all.String()
	for i, r := range rows {
		out[i] = Whole(r, x)
		if i > 0 {
			out[i].Glue = markdown.Joined
			if cut := strings.TrimLeft(rest, " "); cut != rest {
				out[i].Glue, rest = markdown.Space, cut
			}
		}
		rest = strings.TrimPrefix(rest, r.String())
	}
	return out
}

// Take is what a copy has of the bytes of r from one up to another.
func (r Row) Take(from, to int) string {
	var b strings.Builder
	for _, s := range r.parts(from, to) {
		b.WriteString(r.Text.Slice(s.from, s.to).String())
	}
	return b.String()
}

// Invert is l with the bytes of r from one up to another as they look when they
// are chosen. l has the text of r from its byte at on.
func (r Row) Invert(pen draw.Pen, l draw.Line, at, from, to int) draw.Line {
	for _, s := range r.parts(from, to) {
		l = Invert(pen, l, s.from+at, s.to+at)
	}
	return l
}

// parts are the bytes from one up to another without those that are no text.
func (r Row) parts(from, to int) []span {
	from, to = max(from, 0), min(to, len(r.Text.String()))
	var out []span
	for _, d := range r.drawn {
		if d.from > from && from < to {
			out = append(out, span{from, min(d.from, to)})
		}
		from = max(from, d.to)
	}
	if from < to {
		out = append(out, span{from, to})
	}
	return out
}

// Invert is l with its bytes from one up to another in the color of the ground,
// on the color of the text.
func Invert(pen draw.Pen, l draw.Line, from, to int) draw.Line {
	if from >= to {
		return l
	}
	var out []draw.Run
	at := 0 // of the run in the line
	for _, r := range l.Runs() {
		size := len(r.Text.String())
		a := pen.Boundary(r.Text, 0, min(max(from-at, 0), size))
		b := pen.Boundary(r.Text, a, min(max(to-at, a), size))
		in := r.Style
		in.Inverted = true
		out = append(out, draw.Run{Text: r.Text.Slice(0, a), Style: r.Style},
			draw.Run{Text: r.Text.Slice(a, b), Style: in}, draw.Run{Text: r.Text.Slice(b, size), Style: r.Style})
		at += size
	}
	return pen.Line(out...)
}

// Point is a character of a text, or the place before or after all of a row.
type Point struct {
	// Line and Row say which row it is in, as the pane counts them: the rows of
	// a later line come after those of one before it.
	Line, Row int
	// From and To are its bytes in the text of the row, and the same where there
	// is no character.
	From, To int
	// text is what the row has, to know it again.
	text string
}

// At is the character at a cell of row n of a line.
func (r Row) At(pen draw.Pen, line, n, cell int) Point {
	p := Point{Line: line, Row: n, text: r.Text.String()}
	at, x := r.From, r.X
	for at < r.To {
		size, cells := pen.Next(r.Text, at)
		if x+cells > max(cell, r.Left) {
			p.From, p.To = at, at+size
			if cell < r.Left {
				p.To = p.From
			}
			return p
		}
		at, x = at+size, x+cells
	}
	p.From, p.To = r.To, r.To
	return p
}

func (p Point) before(q Point) bool {
	switch {
	case p.Line != q.Line:
		return p.Line < q.Line
	case p.Row != q.Row:
		return p.Row < q.Row
	}
	return p.From < q.From
}

func (p Point) sameRow(q Point) bool { return p.Line == q.Line && p.Row == q.Row }

// Choice is the text from the character the mouse went down on to the one it is
// on now, both of them included. The zero value is none.
type Choice struct {
	held     bool
	from, to Point
	lost     bool
}

// Start is for the mouse that goes down.
func (c *Choice) Start(p Point) { *c = Choice{held: true, from: p, to: p} }

// Held reports whether the mouse went down on text.
func (c *Choice) Held() bool { return c.held }

// Move is for the mouse that moves.
func (c *Choice) Move(p Point) { c.to = p }

// Drop ends it.
func (c *Choice) Drop() { *c = Choice{} }

// Any reports whether anything is chosen. A mouse that is where it went down
// has only clicked.
func (c *Choice) Any() bool { return c.held && !c.lost && c.from != c.to }

// Lost reports whether something was chosen that is not there any more.
func (c *Choice) Lost() bool { return c.lost && c.from != c.to }

// Lines are the lines of its two ends, for a pane that counts them anew.
func (c *Choice) Lines() []*int { return []*int{&c.from.Line, &c.to.Line} }

// Check has it lost when a row of its ends has another text now. row gives the
// text of a row, and false when it is gone.
func (c *Choice) Check(row func(line, n int) (string, bool)) {
	for _, p := range []Point{c.from, c.to} {
		if !c.held || c.lost {
			return
		}
		s, ok := row(p.Line, p.Row)
		c.lost = !ok || s != p.text
	}
}

func (c *Choice) ends() (first, last Point) {
	if c.to.before(c.from) {
		return c.to, c.from
	}
	return c.from, c.to
}

// In are the bytes chosen of row n of a line. They can reach past its end.
func (c *Choice) In(line, n int) (from, to int, ok bool) {
	if !c.Any() {
		return 0, 0, false
	}
	first, last := c.ends()
	at := Point{Line: line, Row: n}
	switch {
	case at.sameRow(first) && at.sameRow(last):
		return first.From, max(first.To, last.To), true
	case at.sameRow(first):
		return first.From, math.MaxInt, true
	case at.sameRow(last):
		return 0, last.To, true
	}
	at.From = first.From
	return 0, math.MaxInt, first.before(at) && at.before(last)
}

// Span is the first and the last line with something chosen.
func (c *Choice) Span() (first, last int) {
	a, b := c.ends()
	return a.Line, b.Line
}

// Text puts together what was chosen in each row, one after another.
type Text struct{ parts []part }

type part struct {
	text string
	glue markdown.Glue
}

// Add adds what was chosen in the next row, without what cannot be seen in it.
func (t *Text) Add(s string, glue markdown.Glue) {
	t.parts = append(t.parts, part{text.CleanAll(s).String(), glue})
}

// String is all of it. No line has blanks at its end: they cannot be seen. Nor
// is there an empty line where the mouse was past the end of the first row, or
// before the last.
func (t *Text) String() string {
	parts := t.parts
	if len(parts) > 1 && parts[0].text == "" {
		parts = parts[1:]
	}
	if n := len(parts); n > 1 && parts[n-1].text == "" {
		parts = parts[:n-1]
	}
	var lines []string
	for i, p := range parts {
		switch n := len(lines) - 1; {
		case i == 0 || p.glue == markdown.NewLine:
			lines = append(lines, p.text)
		case p.glue == markdown.Space:
			lines[n] += " " + p.text
		default:
			lines[n] += p.text
		}
	}
	for i, l := range slices.Clone(lines) {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.Join(lines, "\n")
}
