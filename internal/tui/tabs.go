package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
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
// the places in the others.
type desk struct {
	list *listpane.Pane

	// chosen is the file to show, and shown the one the pane has. They differ
	// while the lines of the chosen one are being prepared: until then the
	// pane keeps what it has, so that nothing flickers.
	chosen, shown changes.File
	// lines is what the pane has of the file shown, or nil.
	lines *changes.Text
	// places are where one was in each file.
	places map[string]diffpane.Place
}

// tabs are the tab on the screen and the other one.
type tabs struct {
	tab tab
	desk
	// away is the desk of the other tab.
	away desk
	// landing is the line to go to in the file that is about to be shown, which
	// is the one the cursor was on in the other tab.
	landing spot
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
	at := spot{path: m.shown.Path}
	c, ok := m.diff.Cursor()
	if !ok {
		return at
	}
	return spot{at.path, lineNow(m.lines.Rows, c.Row)}
}

func lineNow(rows []diff.Row, at int) int {
	for _, r := range rows[at:] {
		if r.New != 0 {
			return r.New
		}
	}
	for at--; at >= 0; at-- {
		if n := rows[at].New; n != 0 {
			return n
		}
	}
	return 0
}

// toTab goes to a tab, to the same line of the same file when the tab has it.
// Else that tab is as it was left.
func (m *model) toTab(t tab) tea.Cmd {
	if t == m.tab {
		return nil
	}
	return m.switchTab(t, m.here())
}

func (m *model) switchTab(t tab, at spot) tea.Cmd {
	if m.lines != nil && m.has(m.shown.Path) { // it can be gone, with the next one on its way
		m.places[m.shown.Path] = m.diff.Place()
	}
	m.unask()
	m.diff.ClearChoice()
	m.forget()
	m.unrender()
	m.target, m.heading = target{}, false
	m.held = nil
	m.tab = t
	m.desk, m.away = m.away, m.desk
	m.landing = at
	m.spin = 0
	var cmd tea.Cmd
	if t == filesTab {
		// Those not followed yet since one came from there stay astray.
		m.strayed = m.strayed && m.unplaced
		cmd = m.openAll()
	} else {
		cmd = m.backToChanges()
	}
	m.countComments()
	return tea.Batch(cmd, m.waitForSpinner())
}

// backToChanges shows the changes as they were left. What was read since then
// is brought in right after it.
func (m *model) backToChanges() tea.Cmd {
	m.leaveAll()
	m.unplaced = m.unplaced || m.set.Len() > 0
	if m.strayed {
		// They are shown again once they are followed to these lines.
		for _, i := range m.set.List(nil) {
			if i.Code.Now() {
				m.lost[i.ID] = true
			}
		}
	}
	if _, blank := m.note(); blank {
		if !m.loading() {
			m.landing = spot{}
		}
		m.showNote()
		return nil
	}
	said := m.land()
	f, _ := m.list.Shown()
	file := m.byPath[f.Path]
	if file == m.shown && m.lines != nil {
		p, colors := m.readyOf(file)
		p.text = m.lines
		if m.enough(file, p) {
			m.forget()
			m.chosen = file // another one can have been on its way when the tab was left
			return tea.Batch(said, m.put(file, p, colors, m.places[file.Path]))
		}
	}
	// The pane has a file of the other tab.
	m.shown, m.lines = changes.File{}, nil
	return tea.Batch(said, m.open(file))
}

// land has the list show the file that was on the screen in the other tab, when
// it is here too, and tells when it is not.
func (m *model) land() tea.Cmd {
	at := m.landing
	if at.path == "" {
		return nil
	}
	if m.list.ShowFile(at.path) {
		return nil
	}
	m.landing = spot{}
	if m.tab == filesTab {
		return m.say(text.Concat(text.Name(at.path), text.Const(" is not there any more: Files stays where it was")))
	}
	return m.say(text.Concat(text.Name(at.path), text.Const(" has no changes: Changes stays where it was")))
}

// goLand puts the cursor on the line of the landing, now that a file is shown.
func (m *model) goLand() {
	at := m.landing
	m.landing = spot{}
	if at.path == m.shown.Path && at.line > 0 {
		m.diff.ToLine(at.line)
	}
}

// follow opens the file the list shows, when it is not the one on the screen
// or is not what it was.
func (m *model) follow() tea.Cmd {
	l, ok := m.list.Shown()
	switch {
	case !ok:
		m.forget()
		m.unrender()
		m.chosen, m.shown, m.lines = changes.File{}, changes.File{}, nil
	case m.tab == filesTab && l.Path != m.chosen.Path:
		if m.all.due || m.all.reading == m.asked { // the comments on the file one leaves counted on that
			m.looking.due = true
		}
		m.chosen = changes.File{File: git.File{Path: l.Path}}
		return tea.Batch(m.readWhole(), m.slowly())
	case m.tab == changesTab && m.byPath[l.Path] != m.chosen:
		return m.open(m.byPath[l.Path])
	}
	return nil
}

// lists are those of both tabs.
func (m *model) lists() []*listpane.Pane { return []*listpane.Pane{m.list, m.away.list} }
