package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/listpane"
)

// tapTime is how long the list on a narrow screen waits for the second press
// that opens a file.
const tapTime = 2500 * time.Millisecond

// listed is a file for the list.
func listed(f changes.File) listpane.File {
	out := listpane.File{Path: f.Path, OldPath: f.OldPath, Added: f.Added, Deleted: f.Deleted}
	switch f.Status {
	case git.Added:
		out.Kind = listpane.Added
	case git.Deleted:
		out.Kind = listpane.Deleted
	case git.Renamed:
		out.Kind = listpane.Renamed
	}
	switch why(f) {
	case binary:
		out.Word = text.Const("binary")
	case large, noRoom:
		out.Word = text.Const("large")
	case moved:
		out.Word = text.Const("moved")
	case mode:
		out.Word = text.Const("mode")
	}
	return out
}

// afterList takes in what enter or a press did in the list: the file it shows
// is opened, and then the diff has the focus, or the popup is done.
func (m *model) afterList(did listpane.Did, entered bool) tea.Cmd {
	switch did {
	case listpane.Showed:
		if m.narrow() {
			m.closePopup()
		} else if entered {
			m.inList = false
		}
	case listpane.Waits:
		return m.waitPress()
	}
	return m.follow()
}

// filesList is the list of the files, for a narrow screen.
type filesList struct{ m *model }

func (m *model) filesPopup() listPopup { return listPopup{m, filesList{m}} }

func (m *model) openFiles() {
	m.openPopup(m.filesPopup())
	m.arrange()
	m.list.ToShown()
}

func (l filesList) move(a keymap.Action) { move(l.m.list, a) }

func (l filesList) enter() tea.Cmd { return l.m.afterList(l.m.list.Enter(), true) }

func (l filesList) press(h draw.Hit) (tea.Cmd, bool) {
	did := l.m.list.Press(h)
	return l.m.afterList(did, false), did == listpane.Scrolled
}

func (l filesList) wheel(any) wheeled { return l.m.wheelFiles() }

func (l filesList) rows() int { return l.m.list.Rows() }

func (l filesList) arrange(w, h int) { l.m.list.SetSize(w, h, true) }

func (l filesList) view() ([]draw.Run, []draw.Line, draw.Places) {
	v := l.m.list.View()
	return l.m.list.Title(), v.Lines, v.Places
}

// waitPress ends the time for the second press on a row.
func (m *model) waitPress() tea.Cmd {
	return m.tap.after(tapTime, func() tea.Cmd {
		m.list.StopWaiting()
		m.pr.pane.StopWaiting()
		return nil
	})
}
