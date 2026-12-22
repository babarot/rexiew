package keyhelp

import (
	"strings"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// The columns of a row: the mark of a changed key, the keys, and what they do.
const (
	markCells = 2
	keyCells  = 16
	// doesCells is what the last one has at least; in a popup too narrow for
	// that, the keys get less.
	doesCells = 10
)

// layout are all lines of the popup, at most w cells wide where that can be.
func (p *Popup) layout(w int) []line {
	in := p.theme.Plain
	run := func(t text.Line, s draw.Style) draw.Run {
		s.Ground = in.Ground
		return draw.Run{Text: t, Style: s}
	}
	faint := draw.Style{Ink: in.Faint}

	version := p.pen.Line(run(text.Code("rexiew "+p.keys.Version), faint))
	out := []line{{Line: draw.Join(draw.Blank(w-version.Width(), in.Ground), version)}, {}}

	keys := min(keyCells, max(w-markCells-doesCells, 1))
	does := max(w-markCells-keys, 1)
	for _, s := range p.keys.sections() {
		title, key := draw.Style{Ink: in.Heading, Bold: true}, draw.Style{Ink: in.Text, Bold: true}
		if s.why != "" {
			title.Ink, key = in.Faint, faint
		}
		mark := title
		mark.Bold = false
		runs := []draw.Run{run(text.Const("▾ "), mark), run(text.Code(s.title), title)}
		if !p.open[s.id] {
			runs[0].Text = text.Const("▸ ")
			runs = append(runs, run(text.Concat(text.Const(" ("), text.Int(len(s.rows)), text.Const(")")), faint))
		}
		if s.why != "" {
			runs = append(runs, run(text.Code(" · "+s.why), draw.Style{Ink: in.Faint, Italic: true}))
		}
		head := p.pen.Line(append(runs, run(text.Const(" "), faint))...)
		rule := p.pen.Line(run(text.Const("─").Repeat(w-head.Width()), draw.Style{Ink: p.theme.Border}))
		out = append(out, line{draw.Join(head, rule), s.id})
		if !p.open[s.id] {
			continue
		}
		for _, r := range s.rows {
			names := "—"
			if len(r.keys) > 0 {
				names = strings.Join(r.keys, " ")
			}
			left := p.pen.WrapWords(text.Code(names), max(keys-1, 1))
			right := p.pen.WrapWords(text.Code(r.does), does)
			for i := range max(len(left), len(right)) {
				l := draw.Blank(markCells, in.Ground)
				if i == 0 && r.changed {
					l = p.pen.Line(run(text.Const("● "), draw.Style{Ink: in.Modified}))
				}
				var name, what draw.Line
				if i < len(left) {
					name = p.pen.Line(run(left[i], key))
				}
				if i < len(right) {
					what = p.pen.Line(run(right[i], faint))
				}
				out = append(out, line{Line: draw.Join(l, p.pen.Fit(name, keys, in.Ground), what)})
			}
			for _, n := range r.notes {
				for _, t := range p.pen.WrapWords(text.Code(n), does) {
					out = append(out, line{Line: draw.Join(draw.Blank(markCells+keys, in.Ground),
						p.pen.Line(run(t, draw.Style{Ink: in.Faint, Italic: true})))})
				}
			}
		}
	}
	return out
}
