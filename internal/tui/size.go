package tui

import (
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/logging"
)

// listSize is how large the user made the list, and what of that is kept for
// the next time. It is kept as it was asked for: a narrower screen shows less
// of it, and a wide one all again.
type listSize struct {
	store         Store
	columns, rows int // 0 when it was not changed

	// newColumns and newRows tell what is not written yet, and writing that
	// a write is going on. Two at a time could end in the wrong order.
	newColumns, newRows, writing bool
}

// savedMsg tells that a write is over.
type savedMsg struct{ err error }

// width is the columns of the list on a screen of w. set is the width in the
// settings, or 0.
func (s *listSize) width(w, set int) int {
	n := s.columns
	if n == 0 {
		n = set
	}
	if n == 0 {
		n = min(max(w*autoPercent/100, autoLeast), autoMost)
	}
	return min(max(n, w*minPercent/100), w*maxPercent/100)
}

// height is the rows of the list on a screen of h.
func (s *listSize) height(h int) int {
	n := s.rows
	if n == 0 {
		n = listRows
	}
	return max(min(n, h-minDiffRows), minListRows)
}

// unsaved takes what is to be written.
func (s *listSize) unsaved() func() error {
	store, columns, rows := s.store, s.columns, s.rows
	if !s.newColumns {
		columns = 0
	}
	if !s.newRows {
		rows = 0
	}
	s.newColumns, s.newRows = false, false
	return func() error {
		var werr, herr error
		if columns > 0 {
			werr = store.SaveListWidth(columns)
		}
		if rows > 0 {
			herr = store.SaveListHeight(rows)
		}
		return errors.Join(werr, herr)
	}
}

// flush writes what is left when the program ends. Nothing else writes by
// then.
func (s *listSize) flush() error { return s.unsaved()() }

// save writes the size, after the write that is going on.
func (m *model) save() tea.Cmd {
	if m.size.writing || !m.size.newColumns && !m.size.newRows {
		return nil
	}
	m.size.writing = true
	write := m.size.unsaved()
	return m.jobs.run(func() tea.Msg { return savedMsg{write()} })
}

func (m *model) onSaved(msg savedMsg) tea.Cmd {
	m.size.writing = false
	if msg.err != nil {
		m.log.Warn("cannot keep the size of the list", logging.KeyError, msg.err)
	}
	return m.save()
}

// resize makes the list n columns wide, or n rows high where it is above or
// below the diff.
func (m *model) resize(n int) {
	n = max(n, 1)
	if m.layout().stacked {
		m.size.rows = n
		m.size.rows, m.size.newRows = m.size.height(m.height), true
		return
	}
	m.size.columns = n
	m.size.columns, m.size.newColumns = m.size.width(m.width, m.settings.FileList.Width), true
}

// grow makes the list larger by a step, or smaller when by is -1.
func (m *model) grow(by int) tea.Cmd {
	if l := m.layout(); l.stacked {
		m.resize(m.size.height(m.height) + 2*by)
	} else {
		m.resize(l.list.w + 4*by)
	}
	return m.save()
}
