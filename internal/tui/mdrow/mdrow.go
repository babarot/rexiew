// Package mdrow draws the rows of rendered Markdown in the colors of the
// theme. It knows nothing of what is around them: whoever shows a text, as a
// file or as a message, puts its own marks before the rows and its own ground
// behind them.
package mdrow

import (
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// Painter draws the rows of the blocks of a text.
type Painter struct {
	Pen   draw.Pen
	Theme *theme.Theme
	// Code are the parts of piece n of the code in the block being drawn, as in
	// Block.Code. It can be nil, and give nil for what is not known.
	Code func(n int) highlight.Lines
}

// Row draws a row of b on a surface, as wide as the row is.
func (p Painter) Row(b *markdown.Block, r markdown.Row, on theme.Surface) draw.Line {
	runs := make([]draw.Run, 0, len(r.Runs))
	for i, run := range r.Runs {
		if r.Code != nil && i == r.Lead && p.Code != nil {
			if spans := p.Code(r.Code.Index).At(r.Code.Line); len(spans) > 0 {
				runs = append(runs, p.code(b, r.Code, run, spans, on)...)
				continue
			}
		}
		runs = append(runs, draw.Run{Text: run.Text, Style: p.style(run.Style, on)})
	}
	return p.Pen.Line(runs...)
}

// style is how a run looks.
func (p Painter) style(s markdown.Style, on theme.Surface) draw.Style {
	out := draw.Style{Ink: on.Text, Ground: on.Ground, Bold: s.Bold, Italic: s.Italic}
	fill := func(f theme.Fill) { out.Ink, out.Ground = f.Text, f.Ground }
	switch s.Kind {
	case markdown.Title:
		fill(p.Theme.Title)
	case markdown.CodeSpan:
		fill(p.Theme.CodeSpan)
	case markdown.Heading:
		out.Ink = on.Name
	case markdown.Link, markdown.Summary:
		out.Ink = on.Heading
	case markdown.Quote, markdown.URL, markdown.Mark, markdown.Faint:
		out.Ink = on.Faint
	}
	return out
}

// Links are the places of the links in a row, from its first cell, each with
// where it goes, as a string, for a target.
func Links(pen draw.Pen, r markdown.Row) draw.Places {
	var out draw.Places
	x := 0
	for _, run := range r.Runs {
		w := pen.Width(run.Text)
		if run.Dest != "" {
			if n := len(out) - 1; n >= 0 && out[n].Target == run.Dest && out[n].X+out[n].W == x {
				out[n].W += w
			} else {
				out = append(out, draw.Place{X: x, W: w, H: 1, Target: run.Dest})
			}
		}
		x += w
	}
	return out
}

// code is a row of code in the colors of its language. The spans are places in
// the source of the line, and the row starts at a place in what is drawn of it.
func (p Painter) code(b *markdown.Block, at *markdown.CodeRow, run markdown.Run, spans []highlight.Span, on theme.Surface) []draw.Run {
	src := b.Code[at.Index].Line(at.Line)
	drawn := highlight.Offsets(src, func(part string) int { return len(text.Code(part).String()) })
	var out []draw.Run
	from, end := 0, len(run.Text.String()) // in the row
	add := func(to int, k highlight.Kind) {
		if to = p.Pen.Boundary(run.Text, from, min(to, end)); to > from {
			s := CodeStyle(on.Inks, k)
			s.Ground = on.Ground
			out = append(out, draw.Run{Text: run.Text.Slice(from, to), Style: s})
			from = to
		}
	}
	for _, s := range spans {
		start := drawn(s.Start) - at.From
		stop := drawn(s.End) - at.From
		if stop <= 0 {
			continue
		}
		if start >= end {
			break
		}
		add(max(start, 0), 0)
		add(stop, s.Kind)
	}
	add(end, 0)
	return out
}

// CodeStyle is how a part of the code looks, without a ground.
func CodeStyle(in theme.Inks, k highlight.Kind) draw.Style {
	switch k {
	case highlight.Keyword:
		return draw.Style{Ink: in.Code.Keyword}
	case highlight.Type:
		return draw.Style{Ink: in.Code.Type}
	case highlight.Constant:
		return draw.Style{Ink: in.Code.Constant}
	case highlight.Function:
		return draw.Style{Ink: in.Code.Function}
	case highlight.Comment:
		return draw.Style{Ink: in.Code.Comment, Italic: true}
	}
	return draw.Style{Ink: in.Text}
}

// Rows are blocks laid out at one width. A block is laid out when it is drawn
// or measured, which takes in line with its size, and the last large ones are
// kept.
type Rows struct {
	doc   *markdown.Doc
	width int
	open  bool
	pen   draw.Pen
	large map[int][]markdown.Row
}

// largeRows is the number of rows from which those of a block are kept.
const largeRows = 100

// Layout lays the blocks of d out in rows of at most width cells. open is as
// for Block.Rows.
func Layout(d *markdown.Doc, width int, open bool, pen draw.Pen) *Rows {
	return &Rows{doc: d, width: max(width, 1), open: open, pen: pen, large: map[int][]markdown.Row{}}
}

// Of are the rows of block n.
func (r *Rows) Of(n int) []markdown.Row {
	if rows, ok := r.large[n]; ok {
		return rows
	}
	rows := r.doc.Blocks[n].Rows(r.width, r.open, r.pen)
	if len(rows) >= largeRows {
		r.large[n] = rows
	}
	return rows
}

// RowAt is the row, from 0, that a line of the source is nearest to in a block
// of so many rows. The rows of a paragraph are not those of its source, so it
// is a guess: that far down in the one, as far down in the other.
func RowAt(b *markdown.Block, line, rows int) int {
	return scale(line-b.First, b.Last-b.First, rows-1)
}

// LineAt is the way back: the line of the source that a row is nearest to.
func LineAt(b *markdown.Block, row, rows int) int {
	return b.First + scale(row, rows-1, b.Last-b.First)
}

// scale takes a place from 0 to from to the one as far on from 0 to to.
func scale(at, from, to int) int {
	if from <= 0 || to <= 0 {
		return 0
	}
	return (min(max(at, 0), from)*to + from/2) / from
}
