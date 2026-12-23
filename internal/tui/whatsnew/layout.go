package whatsnew

import (
	"errors"
	"image/color"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/release"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/mdrow"
)

// line is a row of the pane, and where the link is in it, if it has one.
type line struct {
	draw.Line
	link draw.Place
}

// indent is how far what belongs to a heading stands to the right of it.
const indent = 2

func (p *Pane) run(t text.Line, ink color.Color) draw.Run {
	return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: p.theme.Plain.Ground}}
}

func (p *Pane) heading(t text.Line) draw.Run {
	r := p.run(t, p.theme.Plain.Heading)
	r.Bold = true
	return r
}

// layout are all lines, at most w cells wide.
func (p *Pane) layout(w int) []line {
	in := p.theme.Plain
	var out []line
	add := func(by int, rows ...draw.Line) {
		for _, r := range rows {
			out = append(out, line{Line: draw.Join(draw.Blank(by, in.Ground), r)})
		}
	}
	// say adds a sentence, in rows that are by to the right.
	say := func(by int, r draw.Run) { add(by, p.pen.Flow(w-by, draw.Piece{Run: r})...) }

	if names := p.news.Updated.Settings; len(names) > 0 {
		say(0, p.heading(text.Concat(text.Const("New settings in "), p.news.Updated.To.Line())))
		for _, n := range names {
			say(indent, p.run(text.Clean(n).Line(), in.Text))
		}
		how := text.Const("rexiew config reference tells what they do")
		if len(names) == 1 {
			how = text.Concat(text.Const("rexiew config reference "), text.Clean(names[0]).Line(), text.Const(" tells what it does"))
		}
		say(indent, p.run(how, in.Faint))
		out = append(out, line{})
	}

	why := text.Line{}
	switch n := p.news; {
	case errors.Is(n.Err, release.ErrNoRelease):
		why = text.Const("This rexiew was not built as a release, so it has no notes to show.")
	case n.Err != nil && n.Notes != nil:
		why = text.Const("The notes of the newest release could not be read.")
	case n.Err != nil:
		why = text.Const("The release notes could not be read.")
	case n.Notes == nil:
		say(0, p.run(text.Const("Reading the release notes…"), in.Faint))
	}
	if why != (text.Line{}) {
		say(0, p.run(why, in.Text))
		say(0, p.run(text.Const("The releases are at"), in.Faint))
		for _, t := range p.pen.WrapWords(text.Code(release.Page), w) {
			l := p.pen.Line(p.run(t, in.Heading))
			out = append(out, line{l, draw.Place{W: l.Width(), H: 1, Target: linkTarget{release.Page}}})
		}
	}
	if p.news.Notes == nil {
		return out
	}
	for i, r := range p.news.Notes.releases {
		if i > 0 || why != (text.Line{}) {
			out = append(out, line{})
		}
		version := []draw.Piece{{Run: p.heading(r.Version.Line())}, {Apart: p.run(text.Const("  "), nil), Run: p.run(r.Date, in.Faint)}}
		mark := p.mark(r.Version)
		if all := p.pen.Flow(w, append(slices.Clone(version), mark...)...); len(all) == 1 {
			add(0, all...)
		} else {
			add(0, p.pen.Flow(w, version...)...)
			add(indent, p.pen.Flow(w-indent, mark...)...)
		}
		out = append(out, p.changes(r, w)...)
	}
	return out
}

// mark tells whether a version is on this computer, and what to do when it is
// not the one that runs.
func (p *Pane) mark(v release.Version) []draw.Piece {
	in := p.theme.Plain
	is := func(t text.Line, ink color.Color) draw.Piece {
		return draw.Piece{Apart: p.run(text.Const("  "), nil), Run: p.run(t, ink)}
	}
	then := func(t text.Line) draw.Piece {
		return draw.Piece{Apart: p.run(text.Const(" · "), in.Faint), Run: p.run(t, in.Faint)}
	}
	switch p.news.Status.Mark(v) {
	case release.Current:
		return []draw.Piece{is(text.Const("installed"), in.Faint)}
	case release.Running:
		return []draw.Piece{is(text.Const("running"), in.Faint)}
	case release.Installed:
		return []draw.Piece{is(text.Const("installed"), in.Added), then(Restart())}
	case release.NotInstalled:
		return []draw.Piece{is(text.Const("not installed"), in.Added), then(p.news.How)}
	}
	return nil
}

// Restart is the way to a version that is installed already.
func Restart() text.Line { return text.Const("restart to use it") }

// changes are the rows of what changed in a release.
func (p *Pane) changes(r readyRelease, w int) []line {
	in := p.theme.Plain
	painter := mdrow.Painter{Pen: p.pen, Theme: p.theme}
	rows := mdrow.Layout(r.doc, max(w-indent, 1), true, p.pen)
	var out []line
	for i := range r.doc.Blocks {
		of := rows.Of(i)
		for n, row := range of {
			l := line{Line: painter.Row(&r.doc.Blocks[i], row, in)}
			if n == len(of)-1 && i < len(r.numbers) {
				l = p.numbered(l.Line, r.numbers[i])
			}
			l.Line = draw.Join(draw.Blank(indent, in.Ground), l.Line)
			l.link.X += indent
			out = append(out, l)
		}
	}
	if r.doc.Cut {
		out = append(out, line{Line: draw.Join(draw.Blank(indent, in.Ground), p.pen.Line(p.run(text.Const("…"), in.Faint)))})
	}
	return out
}

// numbered is the last row of a change with the number of its pull request
// faint, and a link. The address is made of the number that the notes were read
// with, and not of what stands in the row.
func (p *Pane) numbered(l draw.Line, c release.Change) line {
	url := c.URL()
	runs := slices.Clone(l.Runs())
	if url == "" || len(runs) == 0 {
		return line{Line: l}
	}
	last := runs[len(runs)-1]
	number := text.Concat(text.Const("(#"), text.Int(c.Number), text.Const(")"))
	s := last.Text.String()
	if !strings.HasSuffix(s, number.String()) { // too narrow for it to be in one row
		return line{Line: l}
	}
	at := len(s) - len(number.String())
	before := last
	before.Text = last.Text.Slice(0, at)
	runs = append(runs[:len(runs)-1], before, p.run(number, p.theme.Plain.Faint))
	width := p.pen.Width(number)
	return line{p.pen.Line(runs...), draw.Place{X: l.Width() - width, W: width, H: 1, Target: linkTarget{url}}}
}
