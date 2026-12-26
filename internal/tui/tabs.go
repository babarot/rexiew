package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/listpane"
)

// tab is what the screen shows: the files that changed, or all of them.
type tab uint8

const (
	changesTab tab = iota
	filesTab
)

// desk is where one is in a tab: its list, the file of it on the screen, and
// the places in the others. The sheet is never nil.
type desk struct {
	list *listpane.Pane
	*sheet
	// stack is the files one below another, and nil where one is shown at a time.
	stack *stack
	// places are where one was in each file.
	places map[string]diffpane.Place
}

// tabs are the tab on the screen and the other one.
type tabs struct {
	tab tab
	desk
	// folded are the changed files that were folded, by path. They stay so for as long
	// as the program runs, in every scope.
	folded map[string]bool
	// away is the desk of the other tab.
	away desk
	// strayed tells that comments may not be on the lines of the changes as they
	// were last shown, as they went on in the other tab.
	strayed bool
}

// spot is a line of a file as it is now. Line is 0 for the file alone.
type spot struct {
	path string
	line int
}

// seen is the view the comments on the screen go by.
func (m *model) seen() comment.View {
	if m.tab == filesTab {
		return comment.View{Scope: comment.Files}
	}
	return m.view
}

// onChanges runs f with the desk of the changes at hand, whichever tab is on the
// screen.
func (m *model) onChanges(f func()) {
	if m.tab == changesTab {
		f()
		return
	}
	m.desk, m.away = m.away, m.desk
	defer func() { m.desk, m.away = m.away, m.desk }()
	f()
}

// has reports whether the tab on the screen has a file.
func (m *model) has(path string) bool {
	if m.tab == filesTab {
		return m.list.Has(path)
	}
	_, ok := m.byPath[path]
	return ok
}

// here is the line the cursor is on, by its number in the file as it is now: of
// a deleted line it is the one after it, and of a fold the first in it.
func (m *model) here() spot {
	if m.lines == nil || m.shown.Path == "" {
		return spot{path: m.chosen.Path}
	}
	return spot{m.shown.Path, m.diff.LineNow()}
}

// toTab goes to a tab, to the same line of the same file when the tab has it.
// Else that tab is as it was left.
func (m *model) toTab(t tab) tea.Cmd {
	if t == m.tab {
		return nil
	}
	return m.switchTab(t, trip{stage: landing, spot: m.here()})
}

// switchTab shows the other tab, on the way to a place there.
func (m *model) switchTab(t tab, to trip) tea.Cmd {
	if m.lines != nil && m.has(m.shown.Path) { // it can be gone, with the next one on its way
		m.places[m.shown.Path] = m.diff.Place()
	}
	m.closeBar()
	// The sheet stays behind, and nobody could go on writing on it, or see what is
	// chosen there.
	left := tea.Batch(m.leaveDraft(), m.lostRelease())
	for _, s := range m.desk.sheets() {
		s.endAsked()
		s.unrender()
	}
	m.unask()
	m.diff.ClearChoice()
	m.forget()
	m.unrender()
	m.begin(to)
	if to.visit == nil && !to.typed { // else they are for the place one goes to
		m.held = nil
	}
	m.tab = t
	m.desk, m.away = m.away, m.desk
	m.spin.step = 0
	var cmd tea.Cmd
	if t == filesTab {
		// Those not followed yet since one came from there stay astray.
		m.strayed = m.strayed && m.unplaced
		cmd = m.openAll()
	} else {
		cmd = m.backToChanges()
	}
	m.countComments()
	return tea.Batch(left, cmd, m.waitForSpinner())
}

// backToChanges shows the changes as they were left. What was read since then
// is brought in right after it.
func (m *model) backToChanges() tea.Cmd {
	m.leaveAll()
	m.unplaced = m.unplaced || !m.none()
	if m.strayed {
		// They are shown again once they are followed to these lines.
		for _, i := range m.everyItem() {
			if i.Code.Now() {
				m.lost[i.ID] = true
			}
		}
	}
	if _, blank := m.note(); blank {
		if !m.loading() && m.trip.stage == landing {
			m.cancel()
		}
		m.showNote()
		return nil
	}
	said := m.land()
	if m.inStack() {
		m.showComments()
		return tea.Batch(said, m.followAnyway())
	}
	f, _ := m.list.Shown()
	file := m.byPath[f.Path]
	if file == m.shown && m.lines != nil {
		p, colors := m.readyOf(file)
		p.text = m.lines
		if m.enough(file, p) {
			m.forget()
			m.chosen = file // another one can have been on its way when the tab was left
			return tea.Batch(said, m.put(m.sheet, file, p, colors, m.places[file.Path]))
		}
	}
	// The pane has the file as it was, or another one.
	m.shown, m.lines = changes.File{}, nil
	return tea.Batch(said, m.open(m.sheet, file))
}

// follow opens the file the list shows, when it is not the one on the screen
// or is not what it was.
func (m *model) follow() tea.Cmd {
	l, ok := m.list.Shown()
	switch {
	case !ok:
		var said tea.Cmd
		if m.trip.stage == arriving { // its file is gone
			said = m.goneBefore()
		}
		m.forget()
		m.unrender()
		m.chosen, m.shown, m.lines = changes.File{}, changes.File{}, nil
		return said
	case m.tab == filesTab && l.Path != m.chosen.Path:
		if m.all.due || m.all.reading { // the comments on the file one leaves counted on that
			m.looking.due = true
		}
		m.chosen = changes.File{File: git.File{Path: l.Path}}
		return tea.Batch(m.readWhole(), m.slowly(m.sheet))
	case m.inStack() && (l.Path != m.chosen.Path || m.stack.onHead && m.trip.stage == landing && m.trip.path == l.Path):
		return m.toFile(l.Path)
	case m.tab == changesTab && m.byPath[l.Path] != m.chosen:
		return m.open(m.sheet, m.byPath[l.Path])
	}
	return nil
}

// followAnyway is follow for a trip, which goes on in the file that is there too. In
// the stack readStack has it do so.
func (m *model) followAnyway() tea.Cmd {
	next := m.follow()
	if next == nil && m.current(m.sheet) && !m.inStack() { // or the next read would still look for it
		next = m.arrive()
	}
	return next
}

// lists are those of both tabs.
func (m *model) lists() []*listpane.Pane { return []*listpane.Pane{m.list, m.away.list} }
