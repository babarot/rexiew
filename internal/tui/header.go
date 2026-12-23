package tui

import (
	"image/color"
	"slices"

	"github.com/babarot/rexiew/internal/comment"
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
	labels := []draw.Label{m.label(text.Const(" "), nil, false, "")}
	name := func(n, words text.Line, on bool, a keymap.Action) {
		in := ink.Faint
		if on {
			in = ink.Text
		}
		labels = append(labels, m.label(n, ink.Text, true, a), m.label(words, in, on, a))
	}
	name(text.Const("1"), text.Const(" Changes  "), !m.pr.open && m.tab == changesTab, keymap.TabChanges)
	name(text.Const("2"), text.Const(" Files  "), !m.pr.open && m.tab == filesTab, keymap.TabAllFiles)
	name(text.Const("3"), text.Const(" PR  "), m.pr.open, keymap.TabPR)
	labels = append(labels, m.label(text.Const("│"), ink.Faint, false, ""))
	if m.pr.open {
		return m.headerWith(labels, len(labels), func(room int) []draw.Label { return m.pullLabels(room, true) })
	}
	at := 0
	for i, s := range []comment.Scope{comment.Uncommitted, comment.Branch, comment.LastTurn, comment.Commits} {
		if i > 0 {
			labels = append(labels, m.label(text.Const(" "), nil, false, ""))
		}
		l := m.label(text.Concat(text.Const(" "), scopeName(s)), ink.Faint, false, "")
		l.Target = scopePlace{s}
		if s == m.view.Scope {
			l.Target, l.Ink, l.Bold = nil, ink.Text, true
			at = len(labels) + 1
		}
		labels = append(labels, l)
	}
	return m.headerWith(labels, at, m.compared)
}

// headerWith is the header with labels at its left, what more has at one of them
// in the room there is, and who the comments go to at its right.
func (m *model) headerWith(labels []draw.Label, at int, more func(room int) []draw.Label) (draw.Line, draw.Places) {
	ink := m.theme.Plain
	names, _ := m.pen.Labels(labels...)
	labels = slices.Insert(labels, at, more(m.width-names.Width()-1)...)
	left, places := m.pen.Labels(labels...)
	right, sends := m.sendTarget(m.width - left.Width() - 1)
	if left.Width()+right.Width() > m.width { // what is compared matters more
		return m.pen.Fit(left, m.width, ink.Ground), places
	}
	end := m.width - right.Width()
	return draw.Join(m.pen.Fit(left, end, ink.Ground), right), append(places, sends.Move(end, 0)...)
}

// compared is what stands after the name of the scope, in at most room columns:
// what the branch is compared with, or which commits are shown. The subject of
// a commit takes nothing from who the comments go to.
func (m *model) compared(room int) []draw.Label {
	ink := m.theme.Plain
	switch v := m.view; {
	case v.Scope == comment.Branch && v.Base != "":
		vs := text.Const(" vs ")
		return []draw.Label{m.label(vs, ink.Faint, false, keymap.BasePick),
			m.label(m.cut(text.Name(v.Base), room-m.pen.Width(vs)), ink.Heading, false, keymap.BasePick)}
	case v.Scope == comment.Commits:
		which := m.cut(text.Concat(text.Const(" "), commitRange(v)), room)
		out := []draw.Label{m.label(which, ink.Heading, false, keymap.CommitPick)}
		room -= m.pen.Width(which)
		var more text.Line
		if k := m.known[v]; k.n > 1 {
			more = text.Concat(text.Const(" ("), text.Int(k.n), text.Const(")"))
		} else if s := text.Clean(k.subject).Line(); s != (text.Line{}) {
			target, _ := m.sendTarget(m.width)
			more = text.Concat(text.Const(" "), s)
			if room -= target.Width(); room < leastSubject {
				return out
			}
			more = m.cut(more, room)
		}
		if m.pen.Width(more) > room {
			return out
		}
		return append(out, m.label(more, ink.Faint, false, keymap.CommitPick))
	}
	return nil
}

// leastSubject is the narrowest that the subject of a commit is worth showing.
const leastSubject = 10

// narrowHeader is two rows: where one is, and the file on the screen.
func (m *model) narrowHeader(p *picture) {
	ink := m.theme.Plain
	word, at3 := text.Const("1 Changes"), text.Const("1/3 ")
	back, here, on := keymap.TabPR, keymap.TabChanges, keymap.TabAllFiles
	if m.tab == filesTab {
		word, at3 = text.Const("2 Files"), text.Const("2/3 ")
		back, here, on = keymap.TabChanges, keymap.TabAllFiles, keymap.TabPR
	}
	if m.pr.open {
		word, at3 = text.Const("3 PR"), text.Const("3/3 ")
		back, here, on = keymap.TabAllFiles, keymap.TabPR, keymap.TabChanges
	}
	name := m.label(word, m.theme.Selected.Text, true, here)
	name.Ground = m.theme.Selected.Ground
	// Blanks are no part of what they stand beside, so that a finger on one is
	// for the nearer of the two. See draw.Pen.Reach.
	apart := m.label(text.Const(" "), nil, false, "")
	tab, tabs := m.pen.Labels(m.label(text.Const("‹"), ink.Faint, false, back), apart, name,
		apart, m.label(text.Const("›"), ink.Faint, false, on))
	at := max((m.width-tab.Width())/2, 0)
	word = text.Concat(text.Const(" "), scopeName(m.view.Scope))
	labels := []draw.Label{m.label(word, ink.Faint, false, keymap.ScopeNext)}
	if which, pick := m.comparedShort(); which != (text.Line{}) {
		dot := m.label(text.Const(" · "), ink.Heading, false, "")
		which = m.cut(which, at-1-m.pen.Width(word)-m.pen.Width(dot.Text))
		labels = append(labels, dot, m.label(which, ink.Heading, false, pick))
	}
	if m.pr.open {
		labels = m.pullLabels(at-1, false)
	}
	scope, scopes := m.pen.Labels(labels...)
	count, _ := m.pen.Labels(m.label(at3, ink.Faint, false, ""))
	left := draw.Join(m.pen.Fit(scope, at, ink.Ground), tab)
	p.row(m.ends(left, count), append(scopes, tabs.Move(at, 0)...))
	if m.pr.open {
		m.pullRow(p)
		return
	}

	if _, blank := m.note(); blank {
		p.row(m.pen.Fit(draw.Join(draw.Blank(1, ink.Ground), m.pen.Line(m.list.Title()...)), m.width, ink.Ground), nil)
		return
	}
	f := m.chosen
	var noted text.Line
	if n := m.set.Count(m.seen())[f.Path]; n > 0 {
		noted = text.Concat(text.Const("●"), text.Int(n), text.Const(" "))
	}
	counts, _ := m.pen.Labels(m.label(noted, ink.Comment, true, ""))
	if m.tab == changesTab && why(f) == hasLines {
		changed, _ := m.pen.Labels(
			m.label(text.Concat(text.Const("+"), text.Int(f.Added)), ink.Added, false, ""),
			m.label(text.Concat(text.Const(" -"), text.Int(f.Deleted), text.Const(" ")), ink.Deleted, false, ""))
		counts = draw.Join(counts, changed)
	}
	line, places := m.between(text.Name(f.Path), m.width-1-counts.Width())
	p.row(m.ends(line, counts), places)
}

// between is a name with the ways to the one before and the next beside it, in at
// most room columns. They stand off from it, so that a finger on the name, which
// opens the list, is not on one of them. The name gives way when there is no room
// for all.
func (m *model) between(name text.Line, room int) (draw.Line, draw.Places) {
	ink := m.theme.Plain
	apart := m.label(text.Const("  "), nil, false, "")
	back := m.label(text.Const("‹"), ink.Faint, false, keymap.PrevFile)
	on := m.label(text.Const("›"), ink.Faint, false, keymap.NextFile)
	const beside = 1 + 2*(1+2) // the blank before them all, and both ways
	return m.pen.Labels(m.label(text.Const(" "), nil, false, ""), back, apart,
		m.label(m.cut(name, room-beside), ink.Name, false, keymap.ListHide), apart, on)
}

// comparedShort is compared for a narrow screen, and what a tap on it does.
func (m *model) comparedShort() (text.Line, keymap.Action) {
	switch v := m.view; v.Scope {
	case comment.Branch:
		return text.Name(v.Base), keymap.BasePick
	case comment.Commits:
		if k := m.known[v]; k.n > 0 {
			return text.Int(k.n), keymap.CommitPick
		}
		return commitRange(v), keymap.CommitPick
	}
	return text.Line{}, ""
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
