package tui

import (
	"image/color"
	"slices"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/theme"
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

// strip is what the rows above and below the panes are drawn on. On a narrow
// screen, where the panes have no frame, their ground sets them apart.
func (m *model) strip() theme.Surface {
	if m.narrow() {
		return m.theme.Bar
	}
	return m.theme.Plain
}

// stripLabel is label for those rows.
func (m *model) stripLabel(t text.Line, ink color.Color, bold bool, a keymap.Action) draw.Label {
	l := m.label(t, ink, bold, a)
	l.Ground = m.strip().Ground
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
	folded, brand := m.headerForm()
	full, _ := m.sendTarget(mostTarget, brand)
	names, more := []draw.Label(nil), 0 // the place in names of what is compared
	if !m.pr.open {
		names, more = m.scopes(folded)
	}
	left, _ := m.pen.Labels(append(slices.Clone(labels), names...)...)
	room := m.width - left.Width() - 1 - full.Width()
	if m.pr.open {
		names = m.pullLabels(room, true)
	} else {
		names = slices.Insert(names, more, m.compared(max(room, leastCompared))...)
	}
	left, places := m.pen.Labels(append(labels, names...)...)
	right, sends := m.sendTarget(m.width-left.Width()-1, brand)
	if left.Width()+right.Width() > m.width { // what is compared matters more
		return m.pen.Fit(left, m.width, ink.Ground), places
	}
	end := m.width - right.Width()
	return draw.Join(m.pen.Fit(left, end, ink.Ground), right), append(places, sends.Move(end, 0)...)
}

var scopeOrder = []comment.Scope{comment.Uncommitted, comment.Branch, comment.LastTurn, comment.Commits}

// scopes are the names of the scopes, or folded that of the one that is shown with
// the ways to the one before and the next, and where in them what is compared goes.
func (m *model) scopes(folded bool) (names []draw.Label, more int) {
	ink := m.theme.Plain
	blank := m.label(text.Const(" "), nil, false, "")
	if folded {
		at, n := slices.Index(scopeOrder, m.view.Scope), len(scopeOrder)
		way := func(t text.Line, by int) draw.Label {
			l := m.label(t, ink.Faint, false, "")
			l.Target = scopePlace{scopeOrder[(at+by+n)%n]}
			return l
		}
		return []draw.Label{blank, way(text.Const("‹"), -1), blank,
			m.label(scopeName(m.view.Scope), ink.Text, true, keymap.ScopeNext), blank, way(text.Const("›"), 1)}, 4
	}
	for i, s := range scopeOrder {
		if i > 0 {
			names = append(names, blank)
		}
		l := m.label(text.Concat(text.Const(" "), scopeName(s)), ink.Faint, false, "")
		l.Target = scopePlace{s}
		if s == m.view.Scope {
			l.Target, l.Ink, l.Bold = nil, ink.Text, true
			more = len(names) + 1
		}
		names = append(names, l)
	}
	return names, more
}

// headerForm is what the header gives up for who gets the comments to be seen: the
// name of the program first, and then the scopes that are not shown. It is told by
// the scope that takes the most room, so that going to another scope or tab does
// not change it.
func (m *model) headerForm() (folded, brand bool) {
	const tabs = " 1 Changes  2 Files  3 PR  │"
	branch, commits := comment.View{Scope: comment.Branch, Base: m.base}, m.picked
	switch m.view.Scope {
	case comment.Branch:
		branch = m.view
	case comment.Commits:
		commits = m.view
	}
	most := min(m.pen.Width(text.Name(branch.Base)), mostBase)
	if most > 0 {
		most += m.pen.Width(text.Const(versus))
	}
	some := len(" 8d0e4b7") // before some are chosen
	if commits.Scope == comment.Commits {
		some = m.pen.Width(m.whichCommits(commits))
	}
	names, _ := m.scopes(false)
	line, _ := m.pen.Labels(names...)
	need := m.pen.Width(text.Const(tabs)) + line.Width() + max(most, some) + 1
	for _, brand := range []bool{true, false} {
		if right, _ := m.sendTarget(mostTarget, brand); need+right.Width() <= m.width {
			return false, brand
		}
	}
	return true, false
}

// versus is what stands before the branch that is compared with.
const versus = " vs "

// whichCommits are the commits of a view, and how many when they are several.
func (m *model) whichCommits(v comment.View) text.Line {
	which := text.Concat(text.Const(" "), commitRange(v))
	if k := m.known[v]; k.n > 1 {
		which = text.Concat(which, text.Const(" ("), text.Int(k.n), text.Const(")"))
	}
	return which
}

// compared is what stands after the name of the scope, in at most room columns:
// what the branch is compared with, or which commits are shown. The subject of
// a commit is only there when there is room for a good part of it.
func (m *model) compared(room int) []draw.Label {
	ink := m.theme.Plain
	switch v := m.view; {
	case v.Scope == comment.Branch && v.Base != "":
		vs := text.Const(versus)
		return []draw.Label{m.label(vs, ink.Faint, false, keymap.BasePick),
			m.label(m.cut(text.Name(v.Base), room-m.pen.Width(vs)), ink.Heading, false, keymap.BasePick)}
	case v.Scope == comment.Commits:
		all := m.whichCommits(v)
		ids := len(" ") + len(commitRange(v).String())
		if m.pen.Width(all) > room {
			return []draw.Label{m.label(m.cut(all.Slice(0, ids), room), ink.Heading, false, keymap.CommitPick)}
		}
		out := []draw.Label{m.label(all.Slice(0, ids), ink.Heading, false, keymap.CommitPick)}
		room -= m.pen.Width(all)
		if n := all.Slice(ids, len(all.String())); n != (text.Line{}) {
			return append(out, m.label(n, ink.Faint, false, keymap.CommitPick))
		}
		if s := text.Clean(m.known[v].subject).Line(); s != (text.Line{}) && room >= leastSubject {
			out = append(out, m.label(m.cut(text.Concat(text.Const(" "), s), room), ink.Faint, false, keymap.CommitPick))
		}
		return out
	}
	return nil
}

// These are the most columns that the header makes room for by giving up others. A
// name that takes more has them only when they are free.
const (
	mostTarget = 60 // who gets the comments, with the words before
	mostBase   = 30
)

// leastCompared is the fewest columns for what is compared. It has them even when
// that takes from who gets the comments.
const leastCompared = 12

// leastSubject is the narrowest that the subject of a commit is worth showing.
const leastSubject = 10

// narrowHeader is where one is, and below it the file on the screen. The pull
// request is one text, which has no second row.
func (m *model) narrowHeader(p *picture) {
	ink := m.strip()
	word, at3, next := text.Const("1 Changes"), text.Const("1/3 "), keymap.TabAllFiles
	if m.tab == filesTab {
		word, at3, next = text.Const("2 Files"), text.Const("2/3 "), keymap.TabPR
	}
	if m.pr.open {
		word, at3, next = text.Const("3 PR"), text.Const("3/3 "), keymap.TabChanges
	}
	name := m.stripLabel(word, m.theme.Selected.Text, true, "")
	name.Ground = m.theme.Selected.Ground
	tab, _ := m.pen.Labels(name, m.stripLabel(text.Const(" ›"), ink.Faint, false, ""))
	at := max((m.width-tab.Width())/2, 0)
	word = text.Concat(text.Const(" "), scopeName(m.view.Scope))
	labels := []draw.Label{m.stripLabel(word, ink.Faint, false, keymap.ScopeNext)}
	if which, pick := m.comparedShort(); which != (text.Line{}) {
		dot := m.stripLabel(text.Const(" · "), ink.Heading, false, "")
		which = m.cut(which, at-1-m.pen.Width(word)-m.pen.Width(dot.Text))
		labels = append(labels, dot, m.stripLabel(which, ink.Heading, false, pick))
	}
	if m.pr.open {
		labels = m.pullLabels(at-1, false)
	}
	scope, scopes := m.pen.Labels(labels...)
	count, _ := m.pen.Labels(m.stripLabel(at3, ink.Faint, false, ""))
	left := draw.Join(m.pen.Fit(scope, at, ink.Ground), tab)
	// With three tabs one way round is enough, and leaves all of the row from the
	// name on to a finger.
	p.row(m.ends(left, count), append(scopes, draw.Place{X: at, W: m.width - at, H: 1, Target: next, Small: true}))
	if m.pr.open {
		return
	}

	if _, blank := m.note(); blank {
		title := slices.Clone(m.list.Title())
		for i := range title {
			title[i].Ground = ink.Ground
		}
		p.row(m.pen.Fit(draw.Join(draw.Blank(1, ink.Ground), m.pen.Line(title...)), m.width, ink.Ground), nil)
		return
	}
	f := m.chosen
	var noted text.Line
	if n := m.set.Count(m.seen())[f.Path]; n > 0 {
		noted = text.Concat(text.Const("●"), text.Int(n), text.Const(" "))
	}
	counts, _ := m.pen.Labels(m.stripLabel(noted, ink.Comment, true, ""))
	if m.tab == changesTab && why(f) == hasLines {
		changed, _ := m.pen.Labels(
			m.stripLabel(text.Concat(text.Const("+"), text.Int(f.Added)), ink.Added, false, ""),
			m.stripLabel(text.Concat(text.Const(" -"), text.Int(f.Deleted), text.Const(" ")), ink.Deleted, false, ""))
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
	ink := m.strip()
	apart := m.stripLabel(text.Const("  "), nil, false, "")
	back := m.stripLabel(text.Const("‹"), ink.Faint, false, keymap.PrevFile)
	on := m.stripLabel(text.Const("›"), ink.Faint, false, keymap.NextFile)
	const beside = 1 + 2*(1+2) // the blank before them all, and both ways
	return m.pen.Labels(m.stripLabel(text.Const(" "), nil, false, ""), back, apart,
		m.stripLabel(m.cut(name, room-beside), ink.Name, false, keymap.ListHide), apart, on)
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
	ground := m.strip().Ground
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
