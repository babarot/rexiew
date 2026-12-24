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
	return p.pen.Rows(p.bar(), p.width, p.theme, nil, func(n, w int) (draw.Line, any) {
		if n < p.sight.Top+p.inSight() {
			return p.row(n, w)
		}
		more := text.Concat(text.Const("  … "), draw.Grouped(len(p.rows)-n), text.Const(" more"))
		return p.pen.Line(draw.Run{Text: more, Style: draw.Style{Ink: p.theme.Plain.Faint, Ground: p.theme.Plain.Ground}}), nil
	})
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
			if f.path == p.waiting {
				c.note = p.tapAgain(on)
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
		c.name, c.keepEnd = run(text.Name(f.Path), draw.Style{Ink: named, Bold: row == p.cursor}), true
		if f.Path == p.waiting {
			c.note = p.tapAgain(on)
		}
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

func (p *Pane) tapAgain(on theme.Surface) draw.Line {
	return p.pen.Line(draw.Run{Text: text.Const(" tap again to open"), Style: draw.Style{Ink: on.Comment, Ground: on.Ground}})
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

// cells are the parts of a row: what it starts with, the name, a note right
// after it, and what stands at the right.
type cells struct {
	lead draw.Line
	name draw.Run
	note draw.Line
	tail draw.Line
	// keepEnd has a name that is too long lose its start and not its end. The
	// end of a path tells the files of a folder apart.
	keepEnd bool
}

// assemble puts the parts in a row of w cells. The name is cut before anything
// else is, down to two cells.
func (p *Pane) assemble(c cells, w int, on theme.Surface) draw.Line {
	room := w - c.lead.Width() - c.note.Width() - c.tail.Width()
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
	left := draw.Join(c.lead, name, c.note)
	gap := max(w-left.Width()-c.tail.Width(), 0)
	if c.tail.Width() > 0 {
		gap = max(gap, 1)
	}
	return p.pen.Fit(draw.Join(left, draw.Blank(gap, on.Ground), c.tail), w, on.Ground)
}
