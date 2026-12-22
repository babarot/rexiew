package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/listpane"
)

// tapTime is how long the list on a narrow screen waits for the second press
// that opens a file.
const tapTime = 2500 * time.Millisecond

type tapOverMsg struct{ tap int }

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
			m.over = nil
		} else if entered {
			m.inList = false
		}
	case listpane.Waits:
		m.tap++
		n := m.tap
		return tea.Tick(tapTime, func(time.Time) tea.Msg { return tapOverMsg{n} })
	}
	return m.follow()
}
