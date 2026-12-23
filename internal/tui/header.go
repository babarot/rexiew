package tui

import (
	"image/color"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// label is text in one color that does a when it is pressed, or nothing when a
// is empty.
func (m *model) label(t text.Line, ink color.Color, bold bool, a keymap.Action) draw.Label {
	l := draw.Label{Run: draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: m.theme.Plain.Ground, Bold: bold}}}
	if a != "" {
		l.Target = a
	}
	return l
}

// header is the first row: the tabs, and what of the work is looked at.
func (m *model) header() (draw.Line, draw.Places) {
	ink := m.theme.Plain
	labels := []draw.Label{
		m.label(text.Const(" "), nil, false, ""),
		m.label(text.Const("1"), ink.Text, true, keymap.TabChanges),
		m.label(text.Const(" Changes  "), ink.Text, true, keymap.TabChanges),
		m.label(text.Const("2"), ink.Text, true, keymap.TabAllFiles),
		m.label(text.Const(" Files  "), ink.Faint, false, keymap.TabAllFiles),
		m.label(text.Const("3"), ink.Text, true, keymap.TabPR),
		m.label(text.Const(" PR  "), ink.Faint, false, keymap.TabPR),
		m.label(text.Const("│"), ink.Faint, false, ""),
		m.label(text.Const(" uncommitted"), ink.Text, true, ""),
		m.label(text.Const(" "), nil, false, ""),
		m.label(text.Const(" branch"), ink.Faint, false, keymap.ScopeNext),
		m.label(text.Const(" "), nil, false, ""),
		m.label(text.Const(" last turn"), ink.Faint, false, keymap.ScopeNext),
		m.label(text.Const(" "), nil, false, ""),
		m.label(text.Const(" commits"), ink.Faint, false, keymap.CommitPick),
	}
	left, places := m.pen.Labels(labels...)
	right, more := m.sendTarget(m.width - left.Width() - 1)
	at := m.width - right.Width()
	return draw.Join(m.pen.Fit(left, at, ink.Ground), right), append(places, more.Move(at, 0)...)
}

// narrowHeader is two rows: where one is, and the file on the screen.
func (m *model) narrowHeader(p *picture) {
	ink := m.theme.Plain
	name := m.label(text.Const("1 Changes"), m.theme.Selected.Text, true, keymap.TabChanges)
	name.Ground = m.theme.Selected.Ground
	tab, tabs := m.pen.Labels(m.label(text.Const("‹ "), ink.Faint, false, keymap.TabPR), name,
		m.label(text.Const(" ›"), ink.Faint, false, keymap.TabAllFiles))
	at := max((m.width-tab.Width())/2, 0)
	scope, scopes := m.pen.Labels(m.label(text.Const(" uncommitted"), ink.Faint, false, keymap.ScopeNext))
	count, _ := m.pen.Labels(m.label(text.Const("1/3 "), ink.Faint, false, ""))
	left := draw.Join(m.pen.Fit(scope, at, ink.Ground), tab)
	p.row(m.ends(left, count), append(scopes, tabs.Move(at, 0)...))

	if _, blank := m.note(); blank {
		p.row(m.pen.Fit(draw.Join(draw.Blank(1, ink.Ground), m.pen.Line(m.list.Title()...)), m.width, ink.Ground), nil)
		return
	}
	f := m.chosen
	var noted text.Line
	if n := m.set.Count(view)[f.Path]; n > 0 {
		noted = text.Concat(text.Const("●"), text.Int(n), text.Const(" "))
	}
	counts, _ := m.pen.Labels(m.label(noted, ink.Comment, true, ""))
	if why(f) == hasLines {
		changed, _ := m.pen.Labels(
			m.label(text.Concat(text.Const("+"), text.Int(f.Added)), ink.Added, false, ""),
			m.label(text.Concat(text.Const(" -"), text.Int(f.Deleted), text.Const(" ")), ink.Deleted, false, ""))
		counts = draw.Join(counts, changed)
	}
	prev := m.label(text.Const("‹  "), ink.Faint, false, keymap.PrevFile)
	next := m.label(text.Const("  ›"), ink.Faint, false, keymap.NextFile)
	// The name is what gives way when there is no room for all.
	room := m.width - 1 - m.pen.Width(prev.Text) - m.pen.Width(next.Text) - 1 - counts.Width()
	file := m.label(m.cut(text.Name(f.Path), room), ink.Name, false, keymap.ListHide)
	line, places := m.pen.Labels(m.label(text.Const(" "), nil, false, ""), prev, file, next)
	p.row(m.ends(line, counts), places)
}

// ends is a row with one part at its left end and one at its right. The left
// one is cut when they do not both fit, and the right one left out when it
// takes all there is.
func (m *model) ends(left, right draw.Line) draw.Line {
	ground := m.theme.Plain.Ground
	if right.Width() >= m.width {
		return m.pen.Fit(left, m.width, ground)
	}
	return draw.Join(m.pen.Fit(left, m.width-right.Width(), ground), right)
}

// cut is t in at most w cells, with "…" where it was cut.
func (m *model) cut(t text.Line, w int) text.Line {
	if m.pen.Width(t) <= w {
		return t
	}
	p := m.pen.Part(t, 0, max(w, 1)-1)
	return text.Concat(t.Slice(p.Start, p.End), text.Const("…"))
}
