package keyhelp

import (
	"image/color"
	"strings"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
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

	out := append(p.about(w), line{})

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
		out = append(out, line{Line: draw.Join(head, rule), heading: s.id})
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

// about are the lines at the top: the version, a newer one, and the key to the
// release notes at the right. What does not fit there goes on lines of its own,
// as on a narrow screen a press there is the way to the notes.
func (p *Popup) about(w int) []line {
	in := p.theme.Plain
	run := func(t text.Line, ink color.Color) draw.Run {
		return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: in.Ground}}
	}
	version := draw.Piece{Run: run(text.Code("rexiew "+p.keys.Version), in.Faint)}
	news := draw.Piece{Apart: run(text.Const("  "), nil), Run: run(p.keys.News, in.Added)}
	how := draw.Piece{Apart: run(text.Const(" · "), in.Faint), Run: run(p.keys.How, in.Faint)}
	rows := p.pen.Flow(w, version, news, how)
	if len(rows) > 1 {
		rows = append(p.pen.Flow(w, version), p.pen.Flow(w, news, how)...)
	}
	out := make([]line, len(rows))
	for i, r := range rows {
		out[i].Line = r
	}
	keys := p.keys.first(keymap.InKeyList, keymap.WhatsNew)
	if len(keys) == 0 || !p.keys.Exists(keymap.WhatsNew) {
		return out
	}
	key := run(text.Code(keys[0]), in.Text)
	key.Bold = true
	notes := p.pen.Line(key, run(text.Const(" what's new"), in.Faint))
	at := w - notes.Width()
	if len(out) > 1 || out[0].Width()+2 > at {
		out, at = append(out, line{}), 0
	}
	l := &out[len(out)-1]
	l.Line = draw.Join(l.Line, draw.Blank(at-l.Width(), in.Ground), notes)
	l.notes = draw.Place{X: at, W: min(notes.Width(), max(w-at, 0)), H: 1, Target: notesTarget{}, Small: true}
	return out
}
