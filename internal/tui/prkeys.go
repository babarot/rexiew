package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/prpane"
)

// What can be pressed in the PR tab.
type (
	pullTextPlace struct{ target any }
	pullListPlace struct{ target any }
	pullPlace     struct{} // the pull request in the header
)

// doInPull does what the PR tab has for a, and reports whether it has anything.
func (m *model) doInPull(a keymap.Action) (tea.Cmd, bool) {
	p, inList := m.pr.pane, m.listFocused()
	switch a {
	case keymap.TabPR, keymap.Escape, keymap.NewLine:
	case keymap.TabChanges:
		return m.fromPull(changesTab), true
	case keymap.TabAllFiles:
		return m.fromPull(filesTab), true
	case keymap.Focus:
		m.pr.inList = m.hasList() && !m.pr.inList
	case keymap.Refresh:
		m.pr.asked = true
		return m.follows(m.pr.next.Refresh()), true
	case keymap.ListHide:
		if !m.narrow() {
			return nil, false
		}
		if m.pr.ready != nil {
			m.openPullList()
		}
	case keymap.ScopeNext:
		return m.say(text.Const("the PR sets what it compares with")), true
	case keymap.BasePick:
		return m.refuse(text.Const("the PR sets what it compares with")), true
	case keymap.CommitPick:
		return m.say(text.Const("the PR sets its commits")), true
	case keymap.Find:
		return m.refuse(text.Const("nothing to find here")), true
	case keymap.GotoLine:
		return m.refuse(text.Const("no lines here")), true
	case keymap.Edit, keymap.Delete, keymap.NextChange, keymap.PrevChange, keymap.Select, keymap.SelectDown,
		keymap.Split, keymap.Wrap, keymap.Rendered:
		return m.say(text.Const("that key is for the lines in Changes and Files")), true
	case keymap.OpenPR:
		return m.browseChosen(), true
	case keymap.Comment:
		return m.visitThread(true), true
	case keymap.Enter:
		return m.enterPull(inList), true
	case keymap.NextFile, keymap.PrevFile, keymap.NextComment, keymap.PrevComment:
		return m.stepPull(a), true
	case keymap.Fold:
		p.Fold()
	case keymap.Unfold:
		p.Unfold()
	case keymap.ScrollRight:
		p.Open(true)
	case keymap.ScrollLeft:
		p.Open(false)
	default:
		if inList {
			return nil, move(p.List(), a)
		}
		return nil, move(p.Body(), a)
	}
	return nil, true
}

// fromPull goes from the PR tab to another. The tab below it tells the line to go
// to in the other one.
func (m *model) fromPull(t tab) tea.Cmd {
	m.leavePull()
	return m.toTab(t)
}

func (m *model) stepPull(a keymap.Action) tea.Cmd {
	said := a == keymap.NextComment || a == keymap.PrevComment
	d := 1
	if a == keymap.PrevFile || a == keymap.PrevComment {
		d = -1
	}
	if m.pr.ready == nil || m.pr.pane.Step(d, said) {
		return nil
	}
	switch {
	case said && d > 0:
		return m.say(text.Const("no comment below"))
	case said:
		return m.say(text.Const("no comment above"))
	case d > 0:
		return m.say(text.Const("the last one"))
	}
	return m.say(text.Const("the first one"))
}

// enterPull goes to the line of a thread, or from the list to the text.
func (m *model) enterPull(inList bool) tea.Cmd {
	p := m.pr.pane
	if inList && p.OnFold() {
		p.Enter()
		return nil
	}
	if i, ok := p.Chosen(); ok && i.Kind == prpane.Thread {
		return m.visitThread(false)
	}
	if m.pr.ready != nil {
		m.pr.inList = false
	}
	return nil
}

func (m *model) browseChosen() tea.Cmd {
	i, ok := m.pr.pane.Chosen()
	switch {
	case !ok || i.Kind == prpane.Description:
		return m.browsePull()
	case i.Kind == prpane.Check:
		return m.browse(i.URL(), text.Const("the check"))
	}
	return m.browse(i.URL(), text.Const("the comment"))
}

// pressPull is a press in the PR tab, in row y of the screen.
func (m *model) pressPull(h draw.Hit, y int, l layout) tea.Cmd {
	m.unask()
	p := m.pr.pane
	switch t := h.Target.(type) {
	case pullPlace:
		return m.browsePull()
	case pullTextPlace:
		m.pr.inList = false
		h.Target = t.target
		if p.PressBody(h) == prpane.Scrolled {
			m.hold(func(h draw.Hit) { p.PressBody(h) }, h, y, m.inside(l.diff, l.narrow).h)
		}
	case pullListPlace:
		// As in the list of files, the pane learns of the focus after this.
		m.pr.inList = true
		h.Target = t.target
		now := time.Now()
		soon := now.Sub(m.pressed) < doublePress
		m.pressed = now
		switch p.PressList(h) {
		case prpane.Scrolled:
			m.hold(func(h draw.Hit) { p.PressList(h) }, h, y, m.inside(l.list, false).h)
		case prpane.Again:
			if i, _ := p.Chosen(); soon && i.Kind == prpane.Thread {
				return m.visitThread(false)
			}
		}
	}
	return nil
}

// pullHint is the hint of an action that works in both panes, whichever table its
// key is in.
func (m *model) pullHint(a keymap.Action, what text.Line) hint {
	if m.listFocused() {
		if h := m.hint(a, keymap.InList, what); h.key != (text.Line{}) {
			return h
		}
	}
	return m.hint(a, keymap.InDiff, what)
}

// pullHints are hints for the PR tab.
func (m *model) pullHints() []hint {
	in, p := keymap.InDiff, m.pr.pane
	inList := m.listFocused()
	if inList {
		in = keymap.InList
	}
	var out []hint
	add := func(a keymap.Action, what text.Line) { out = append(out, m.pullHint(a, what)) }
	last := func() []hint {
		out = append(out, m.sendHint(in))
		if m.narrow() {
			add(keymap.KeyList, text.Const("keys"))
		} else {
			add(keymap.KeyList, text.Const("all keys"))
		}
		add(keymap.Quit, text.Const("quit"))
		return out
	}
	i, ok := p.Chosen()
	if !ok {
		if !m.pr.next.Status().Loading {
			add(keymap.Refresh, text.Const("try again"))
		}
		add(keymap.TabChanges, text.Const("changes"))
		return last()
	}
	switch {
	case inList:
		add(keymap.Focus, text.Const("text pane"))
	case m.hasList():
		add(keymap.Focus, text.Const("list pane"))
	}
	switch thread := i.Kind == prpane.Thread; {
	case inList && p.OnFold():
		add(keymap.Enter, text.Const("fold"))
	case thread && i.Thread.OnLine():
		add(keymap.Enter, text.Const("jump"))
		if _, quoted := m.set.Quoting(i.ID); quoted {
			add(keymap.Comment, text.Const("edit quote"))
		} else {
			add(keymap.Comment, text.Const("quote"))
		}
	case thread:
		add(keymap.Enter, text.Const("open file"))
	case inList:
		add(keymap.Enter, text.Const("read"))
	}
	if has, open := p.Folds(); has && !inList {
		if open {
			add(keymap.ScrollLeft, text.Const("fold"))
		} else {
			add(keymap.ScrollRight, text.Const("unfold"))
		}
	}
	add(keymap.OpenPR, text.Const("browser"))
	if m.narrow() {
		add(keymap.ListHide, text.Const("list"))
	} else if k := m.moveKeys(keymap.Up, keymap.Down, in); k != "" {
		what := text.Const("scroll")
		if inList {
			what = text.Const("move")
		}
		out = append(out, hint{key: text.Clean(k).Line(), what: what})
	}
	return last()
}

// pullLabels are the state, the number and, with long, the title of the pull
// request, for the header. A press on them opens it in the browser.
func (m *model) pullLabels(room int, long bool) []draw.Label {
	st := m.pr.next.Status()
	if st.PR == nil {
		return nil
	}
	word, ink := prpane.StateWord(st.PR.State, m.theme.Plain)
	parts := []draw.Label{
		m.label(text.Concat(text.Const(" ● "), word), ink, true, ""),
		m.label(text.Concat(text.Const(" #"), text.Int(st.PR.Number)), m.theme.Plain.Heading, false, ""),
	}
	for _, p := range parts {
		room -= m.pen.Width(p.Text)
	}
	if long && room >= leastSubject {
		parts = append(parts, m.label(m.cut(text.Concat(text.Const(" "), st.PR.Title), room), m.theme.Plain.Text, false, ""))
	}
	if st.PR.URL != (forge.Link{}) {
		for i := range parts {
			parts[i].Target = pullPlace{}
		}
	}
	return parts
}

// pullRow is the second row of the header of a narrow screen: what is chosen in
// the PR tab, with the ways to the next one and to the list.
func (m *model) pullRow(p *picture) {
	ink := m.theme.Plain
	if m.pr.ready == nil {
		p.row(m.pen.Fit(draw.Join(draw.Blank(1, ink.Ground), m.pen.Line(m.pr.pane.ListTitle()...)), m.width, ink.Ground), nil)
		return
	}
	prev := m.label(text.Const("‹  "), ink.Faint, false, keymap.PrevFile)
	next := m.label(text.Const("  ›"), ink.Faint, false, keymap.NextFile)
	room := m.width - 1 - m.pen.Width(prev.Text) - m.pen.Width(next.Text)
	name := m.label(m.cut(m.pr.pane.Name(), room), ink.Name, false, keymap.ListHide)
	line, places := m.pen.Labels(m.label(text.Const(" "), nil, false, ""), prev, name, next)
	p.row(m.pen.Fit(line, m.width, ink.Ground), places)
}

// pullParts are the panes of the PR tab.
func (m *model) pullParts() (body, list part) {
	p := m.pr.pane
	body.of = func(t any) any { return pullTextPlace{t} }
	list.of = func(t any) any { return pullListPlace{t} }
	if m.pr.ready == nil {
		v := m.pr.blank.View()
		body.lines, body.title = v.Lines, m.pr.blank.Title()
	} else {
		v := p.BodyView()
		body.lines, body.places, body.title = v.Lines, v.Places, p.Title()
	}
	v := p.ListView()
	list.lines, list.places, list.title = v.Lines, v.Places, p.ListTitle()
	return body, list
}

// arrangePull gives the panes of the PR tab their sizes.
func (m *model) arrangePull(l layout) {
	p := m.pr.pane
	p.SetNow(time.Now())
	in := m.inside(l.diff, l.narrow)
	p.SetBodySize(in.w, in.h, l.narrow)
	m.pr.blank.SetSize(in.w, in.h, l.narrow)
	list := pullPopup{m}
	if l.narrow {
		at := list.place(m.popupRows())
		list.arrange(at.w-2, at.h-2)
	} else {
		in = m.inside(l.list, false)
		p.SetListSize(in.w, in.h, false)
	}
	if m.over == popup(list) && (!l.narrow || m.pr.ready == nil) {
		m.over = nil
	}
	p.SetListFocused(m.pr.open && m.listFocused() || m.over == popup(list))
}

// pullPopup is the list of the PR tab on a narrow screen.
type pullPopup struct{ m *model }

func (m *model) openPullList() {
	m.over = pullPopup{m}
	m.arrange()
	m.pr.pane.ToChosen()
}

func (p pullPopup) keys() keymap.Place { return keymap.InList }

func (p pullPopup) hints() []hint {
	return []hint{p.m.hint(keymap.Escape, p.keys(), text.Const("close"))}
}

func (p pullPopup) do(a keymap.Action) tea.Cmd {
	pane := p.m.pr.pane
	switch a {
	case keymap.Escape, keymap.Quit, keymap.ListHide:
		p.m.over = nil
	case keymap.Enter:
		return p.after(pane.Enter())
	case keymap.Search, keymap.Find, keymap.GotoLine, keymap.BasePick, keymap.Comment: // what is typed next is for those
		p.m.over = nil
		return p.m.do(a)
	case keymap.Fold:
		pane.Fold()
	case keymap.Unfold:
		pane.Unfold()
	default:
		move(pane.List(), a)
	}
	return nil
}

func (p pullPopup) after(did prpane.Did) tea.Cmd {
	switch did {
	case prpane.Showed, prpane.Again:
		p.m.over = nil
	case prpane.Waits:
		p.m.tap++
		n := p.m.tap
		return tea.Tick(tapTime, func(time.Time) tea.Msg { return tapOverMsg{n} })
	}
	return nil
}

func (p pullPopup) press(h draw.Hit) (tea.Cmd, bool) {
	did := p.m.pr.pane.PressList(h)
	return p.after(did), did == prpane.Scrolled
}

func (p pullPopup) scroll(n int) { p.m.pr.pane.ScrollList(n) }

// place is where the list of the files is.
func (p pullPopup) place(rows int) area {
	const header = 2
	room := max(rows-header, 0)
	y := room / 4
	return area{0, header + y, p.m.width, min(p.m.pr.pane.Rows()+2, room-y)}
}

func (p pullPopup) arrange(w, h int) { p.m.pr.pane.SetListSize(w, h, true) }

func (p pullPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	v := p.m.pr.pane.ListView()
	return p.m.pr.pane.ListTitle(), v.Lines, v.Places
}
