package tui

import (
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/prpane"
)

// What can be pressed in the PR tab.
type (
	pullTextPlace struct{ target any }
	pullInfoPlace struct{ target any }
	pullPlace     struct{} // the pull request in the header
)

// doInPull does what the PR tab has for a, and reports whether it has anything.
func (m *model) doInPull(a keymap.Action) (tea.Cmd, bool) {
	p := m.pr.pane
	switch a {
	case keymap.TabPR, keymap.Escape, keymap.NewLine, keymap.Focus: // only one pane takes keys
	case keymap.TabChanges:
		return m.fromPull(changesTab), true
	case keymap.TabAllFiles:
		return m.fromPull(filesTab), true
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
		keymap.Split, keymap.Wrap, keymap.Rendered, keymap.FoldFile, keymap.FoldFiles:
		return m.say(text.Const("that key is for the lines in Changes and Files")), true
	case keymap.OpenPR:
		return m.browseChosen(), true
	case keymap.Comment:
		return m.visitThread(true), true
	case keymap.Enter:
		return m.enterPull(), true
	case keymap.NextFile, keymap.PrevFile, keymap.NextComment, keymap.PrevComment:
		return m.stepPull(a), true
	case keymap.ScrollRight:
		if !p.Open(true) && p.OpenFolds(true) {
			return m.say(text.Const("all folds are open")), true
		}
	case keymap.ScrollLeft:
		if !p.Open(false) && p.OpenFolds(false) {
			return m.say(text.Const("folded again")), true
		}
	default:
		return nil, move(p.Body(), a)
	}
	return nil, true
}

// fromPull goes from the PR tab to another. The tab below it tells the line to go
// to in the other one.
func (m *model) fromPull(t tab) tea.Cmd {
	m.leaveThread()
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

// enterPull goes to the line of a thread.
func (m *model) enterPull() tea.Cmd {
	if i, ok := m.pr.pane.Chosen(); ok && i.Kind == prpane.Thread {
		return m.visitThread(false)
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

// pressPull is a press in the PR tab.
func (m *model) pressPull(h draw.Hit, e tea.Mouse) tea.Cmd {
	asked := m.asking
	m.unask()
	p := m.pr.pane
	switch t := h.Target.(type) {
	case pullPlace:
		return m.browsePull()
	case pullTextPlace:
		h.Target = t.target
		if _, ok := h.Target.(diffpane.NoteButton); ok {
			cmd, _ := m.doInPull(keymap.Refresh)
			return cmd
		}
		now := time.Now()
		soon := now.Sub(m.pr.pressed) < doublePress
		m.pr.pressed = now
		did := p.PressBody(h)
		if i, _ := p.Chosen(); did == prpane.Again && soon && i.Kind == prpane.Thread {
			return m.visitThread(false)
		}
		switch did {
		case prpane.Scrolled:
			m.hold(func(h draw.Hit) { p.PressBody(h) }, h, e.Y)
		case prpane.Jumps:
			return m.visitThread(false)
		case prpane.Quotes:
			return m.visitThread(true)
		case prpane.Browses:
			return m.browseChosen()
		case prpane.Leads:
			return m.browse(prpane.Leading(h))
		case prpane.Compares:
			return m.compareBranch()
		case prpane.Nothing, prpane.Again:
			m.drag = &chooseDrag{at: e, choose: p.Drag}
			return m.pressLink(prpane.Linked(h), asked)
		}
	case pullInfoPlace:
		h.Target = t.target
		switch p.PressInfo(h) {
		case prpane.Scrolled:
			m.hold(func(h draw.Hit) { p.PressInfo(h) }, h, e.Y)
		case prpane.Leads:
			return m.browse(prpane.Leading(h))
		case prpane.Compares:
			return m.compareBranch()
		}
	}
	return nil
}

// compareBranch goes to all that the branch changes.
func (m *model) compareBranch() tea.Cmd {
	return tea.Batch(m.fromPull(changesTab), m.toScope(comment.Branch))
}

// pullHints are hints for the PR tab.
func (m *model) pullHints() []hint {
	const in = keymap.InDiff
	p := m.pr.pane
	var out []hint
	add := func(a keymap.Action, what text.Line) { out = append(out, m.hint(a, in, what)) }
	moves := func(back, on keymap.Action, what text.Line) {
		if k := m.moveKeys(back, on, in); k != "" {
			out = append(out, hint{key: text.Clean(k).Line(), what: what})
		}
	}
	last := func() []hint {
		out = append(out, m.sendHint(in))
		add(keymap.Settings, text.Const("settings"))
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
		switch st := m.pr.next.Status(); {
		case st.Loading:
		case errors.Is(st.Err, forge.ErrNoPR): // nothing failed
			add(keymap.Refresh, text.Const("refresh"))
		default:
			add(keymap.Refresh, text.Const("try again"))
		}
		add(keymap.TabChanges, text.Const("changes"))
		return last()
	}
	thread := i.Kind == prpane.Thread
	switch {
	case thread && i.Thread.OnLine():
		add(keymap.Enter, text.Const("jump"))
		if _, quoted := m.set.Quoting(i.ID); quoted {
			add(keymap.Comment, text.Const("edit quote"))
		} else {
			add(keymap.Comment, text.Const("quote"))
		}
	case thread:
		add(keymap.Enter, text.Const("open file"))
	}
	if !m.narrow() {
		moves(keymap.PrevComment, keymap.NextComment, text.Const("comments"))
	}
	if has, open := p.Folds(); has {
		if open {
			add(keymap.ScrollLeft, text.Const("fold"))
		} else {
			add(keymap.ScrollRight, text.Const("unfold"))
		}
	}
	add(keymap.OpenPR, text.Const("browser"))
	if m.narrow() {
		add(keymap.ListHide, text.Const("list"))
		return last()
	}
	add(keymap.ListHide, text.Const("info pane"))
	if !thread { // which has more to tell of, and no room for this
		moves(keymap.Up, keymap.Down, text.Const("scroll"))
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

// pullParts are the panes of the PR tab.
func (m *model) pullParts() (body, info part) {
	p := m.pr.pane
	body.of = func(t any) panePlace { return pullTextPlace{t} }
	info.of = func(t any) panePlace { return pullInfoPlace{t} }
	if m.pr.ready == nil {
		v := m.pr.blank.View()
		body.lines, body.places, body.title = v.Lines, v.Places, m.pr.blank.Title()
	} else {
		v := p.BodyView()
		body.lines, body.places, body.title = v.Lines, v.Places, p.Title()
	}
	v := p.InfoView()
	info.lines, info.places, info.title = v.Lines, v.Places, p.InfoTitle()
	return body, info
}

// arrangePull gives the panes of the PR tab their sizes.
func (m *model) arrangePull(l layout) {
	p := m.pr.pane
	p.SetNow(time.Now())
	in := m.inside(l.diff, l.narrow)
	p.SetBodySize(in.w, in.h, l.narrow)
	m.pr.blank.SetSize(in.w, in.h, l.narrow)
	list := m.pullPopup()
	if l.narrow {
		m.arrangeList(list)
	} else {
		in = m.inside(l.list, false)
		p.SetInfoSize(in.w, in.h)
	}
	if m.over == popup(list) && (!l.narrow || m.pr.ready == nil) {
		m.closePopup()
	}
}

// pullList is the list of what is in the PR tab, for a narrow screen.
type pullList struct{ m *model }

func (m *model) pullPopup() listPopup { return listPopup{m, pullList{m}} }

func (m *model) openPullList() {
	m.openPopup(m.pullPopup())
	m.arrange()
	m.pr.pane.ToChosen()
}

func (l pullList) move(a keymap.Action) {
	switch pane := l.m.pr.pane; a {
	case keymap.Fold:
		pane.Fold()
	case keymap.Unfold:
		pane.Unfold()
	default:
		move(pane.List(), a)
	}
}

func (l pullList) enter() tea.Cmd { return l.after(l.m.pr.pane.Enter()) }

func (l pullList) after(did prpane.Did) tea.Cmd {
	switch did {
	case prpane.Showed:
		l.m.closePopup()
	case prpane.Waits:
		return l.m.waitPress()
	}
	return nil
}

func (l pullList) press(h draw.Hit) (tea.Cmd, bool) {
	did := l.m.pr.pane.PressList(h)
	return l.after(did), did == prpane.Scrolled
}

func (l pullList) wheel(any) wheeled {
	p := l.m.pr.pane
	if l.m.staysPut() {
		return scrolling(p.ScrollList)
	}
	return listWheel(func(by int) tea.Cmd {
		p.List().Down(by)
		return nil
	})
}

func (l pullList) rows() int { return l.m.pr.pane.Rows() }

func (l pullList) arrange(w, h int) { l.m.pr.pane.SetListSize(w, h) }

func (l pullList) view() ([]draw.Run, []draw.Line, draw.Places) {
	v := l.m.pr.pane.ListView()
	return l.m.pr.pane.ListTitle(), v.Lines, v.Places
}
