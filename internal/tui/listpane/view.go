package listpane

import (
	"image/color"
	"strings"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// View draws the list. It changes nothing of what the list shows.
func (p *Pane) View() draw.View {
	if !p.flat {
		return p.pen.Rows(p.bar(), p.width, p.theme, barTarget{}, p.row)
	}
	return p.flatView()
}

// flatView draws the rows of the flat form, and how many are below them.
func (p *Pane) flatView() draw.View {
	ink := p.theme.Plain
	v := draw.View{Lines: make([]draw.Line, 0, p.height)}
	end := min(p.sight.Top+p.inSight(), len(p.rows))
	for n := p.sight.Top; n < end; n++ {
		name, target := p.row(n, p.width)
		y := len(v.Lines)
		v.Lines = append(v.Lines, name)
		if len(v.Lines) < p.height {
			v.Lines = append(v.Lines, p.below(n))
		}
		if p.width > 0 {
			v.Places = append(v.Places, draw.Place{Y: y, W: p.width, H: len(v.Lines) - y, Target: target})
		}
	}
	if p.hasMore() {
		more := text.Concat(text.Const("  … "), draw.Grouped(len(p.rows)-end), text.Const(" more"))
		v.Lines = append(v.Lines, p.pen.Line(draw.Run{Text: more, Style: draw.Style{Ink: ink.Faint, Ground: ink.Ground}}))
	}
	for len(v.Lines) < p.height {
		v.Lines = append(v.Lines, draw.Line{})
	}
	for i, l := range v.Lines {
		v.Lines[i] = p.pen.Fit(l, p.width, ink.Ground)
	}
	return v
}

// below is the second row of a row of the flat form: the folder of the file,
// from where its name begins.
func (p *Pane) below(row int) draw.Line {
	on, mark := p.theme.Plain, text.Const(" ")
	if row == p.marked() {
		on, mark = p.theme.Selected, text.Const("▎")
	}
	lead := text.Const("  ")
	if p.plain {
		lead = text.Const(" ")
	}
	var dir string
	if at := p.rows[row]; at >= 0 {
		dir, _ = parts(p.files[at].Path)
	}
	style := func(s draw.Style) draw.Style { s.Ground = on.Ground; return s }
	start := p.pen.Line(draw.Run{Text: mark, Style: style(draw.Style{Ink: on.Frame, Bold: true})}, draw.Run{Text: lead, Style: style(draw.Style{})})
	name := p.pen.CutStart(text.Name(dir), max(p.width-start.Width()-1, 0))
	return p.pen.Fit(draw.Join(start, p.pen.Line(draw.Run{Text: name, Style: style(draw.Style{Ink: on.Faint})})), p.width, on.Ground)
}

// row is a row of the list, w cells wide, and what a press on it is on.
func (p *Pane) row(row, w int) (draw.Line, any) {
	on := p.theme.Plain
	if row == p.marked() {
		on = p.theme.Selected
	}
	run := func(t text.Line, s draw.Style) draw.Run {
		s.Ground = on.Ground
		return draw.Run{Text: t, Style: s}
	}
	blank := text.Const(" ")

	if at := p.rows[row]; at < 0 {
		f := p.folders[-1-at]
		sign, n := text.Const("▾ "), 0
		if p.isFolded(f) {
			sign, n = text.Const("▸ "), p.commentsIn(f)
		}
		name := draw.Style{Ink: on.Text, Bold: true}
		if f.ignored {
			name = draw.Style{Ink: on.Faint}
		}
		c := cells{
			lead: p.pen.Line(run(text.Concat(blank, sign), draw.Style{Ink: on.Faint})),
			name: run(text.Name(f.path), name),
			tail: p.pen.Line(p.commentCount(n, on)...),
		}
		if p.flat {
			c.keepEnd = true
			if row == p.cursor {
				c.lead = p.pen.Line(run(text.Const("▎"), draw.Style{Ink: on.Frame, Bold: true}), run(sign, draw.Style{Ink: on.Faint}))
			}
		}
		return p.assemble(c, w, on), folderTarget{f.path}
	}

	f := p.files[p.rows[row]]
	letter, ink := letterOf(f.Kind, on)
	named := on.Text
	if f.Ignored {
		named = on.Faint
	}
	c := cells{tail: p.counts(f, on)}
	if p.plain {
		letter = text.Line{}
	}
	if p.flat {
		mark := run(blank, draw.Style{})
		if row == p.cursor {
			mark = run(text.Const("▎"), draw.Style{Ink: on.Frame, Bold: true})
		}
		c.lead = p.pen.Line(mark, run(letter, draw.Style{Ink: ink, Bold: true}), run(blank, draw.Style{}))
		_, base := parts(f.Path)
		c.name, c.keepEnd = run(text.Name(base), draw.Style{Ink: named, Bold: row == p.cursor}), true
		return draw.Join(p.assemble(c, w-1, on), draw.Blank(1, on.Ground)), fileTarget{f.Path}
	}
	dir, base := parts(f.Path)
	indent := blank
	if dir != "" {
		indent = text.Const("   ")
	}
	c.lead = p.pen.Line(run(indent, draw.Style{}), run(letter, draw.Style{Ink: ink, Bold: true}), run(blank, draw.Style{}))
	c.name = run(text.Name(base), draw.Style{Ink: named, Bold: p.rows[row] == p.shown})
	return p.assemble(c, w, on), fileTarget{f.Path}
}

func letterOf(k Kind, on theme.Surface) (text.Line, color.Color) {
	switch k {
	case Added:
		return text.Const("A"), on.Added
	case Deleted:
		return text.Const("D"), on.Deleted
	case Renamed:
		return text.Const("R"), on.Modified
	}
	return text.Const("M"), on.Modified
}

func (p *Pane) commentsIn(f folder) int {
	n := 0
	if f.ignored { // its files are not in the list
		for path, c := range p.comments {
			if strings.HasPrefix(path, f.path) {
				n += c
			}
		}
		return n
	}
	for path, c := range p.comments { // there are few, and a folder can have many files
		if dir, _ := parts(path); dir == f.path && p.Has(path) {
			n += c
		}
	}
	return n
}

func (p *Pane) commentCount(n int, on theme.Surface) []draw.Run {
	if n <= 0 {
		return nil
	}
	return []draw.Run{{Text: text.Concat(text.Const("●"), text.Int(n)), Style: draw.Style{Ink: on.Comment, Ground: on.Ground, Bold: true}}}
}

// counts are the comments of a file and its lines added and deleted.
func (p *Pane) counts(f File, on theme.Surface) draw.Line {
	runs := p.commentCount(p.comments[f.Path], on)
	if p.plain {
		return p.pen.Line(runs...)
	}
	add := func(t text.Line, s draw.Style) {
		s.Ground = on.Ground
		if len(runs) > 0 {
			t = text.Concat(text.Const(" "), t)
		}
		runs = append(runs, draw.Run{Text: t, Style: s})
	}
	if f.Word.String() != "" {
		add(f.Word, draw.Style{Ink: on.Faint})
		return p.pen.Line(runs...)
	}
	add(text.Concat(text.Const("+"), text.Int(f.Added)), draw.Style{Ink: on.Added})
	add(text.Concat(text.Const("-"), text.Int(f.Deleted)), draw.Style{Ink: on.Deleted})
	return p.pen.Line(runs...)
}

// cells are the parts of a row: what it starts with, the name, and what stands
// at the right.
type cells struct {
	lead draw.Line
	name draw.Run
	tail draw.Line
	// keepEnd has a name that is too long lose its start and not its end, which
	// tells the files of a folder apart, as with _test.go.
	keepEnd bool
}

// assemble puts the parts in a row of w cells. The name is cut before anything
// else is, down to two cells.
func (p *Pane) assemble(c cells, w int, on theme.Surface) draw.Line {
	room := w - c.lead.Width() - c.tail.Width()
	if c.tail.Width() > 0 {
		room--
	}
	room = max(room, min(p.pen.Width(c.name.Text), 2))
	if c.keepEnd {
		c.name.Text = p.pen.CutStart(c.name.Text, room)
	}
	name := p.pen.Line(c.name)
	if name.Width() > room {
		name = p.pen.Fit(name, room, on.Ground)
	}
	left := draw.Join(c.lead, name)
	gap := max(w-left.Width()-c.tail.Width(), 0)
	if c.tail.Width() > 0 {
		gap = max(gap, 1)
	}
	return p.pen.Fit(draw.Join(left, draw.Blank(gap, on.Ground), c.tail), w, on.Ground)
}
