package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
)

// drafts has what would be lost if the program was ended right now written to a
// file, where the system can do that with no word to it: the comment being
// written, and those whose save is not done.
type drafts struct {
	file Drafts // nil where the program is always told of its end
	n    int    // counts what the file was given
	at   unkept // what it was given last
	busy bool
	told bool // that it cannot be written
}

// unkept tells one state of what is not saved from another.
type unkept struct {
	changes, unsaved int
	writing          bool
	id, text         string
	code             *comment.Code // of a new one, which has no ID yet
}

type (
	keptDraftMsg  struct{ err error }
	retryDraftMsg struct{}
)

func (m *model) unkept() unkept {
	u := unkept{}
	u.changes, u.unsaved = m.set.Revision()
	// At the end it is among the comments already.
	if s := m.writer(); s != nil && !m.ended && s.diff.Changed() {
		c, _ := s.diff.Writing()
		u.writing, u.id, u.text, u.code = true, s.draft.ID, c.Text, s.draft.Code
	}
	return u
}

// keepDraft writes the file when something changed since. One write runs at a
// time, and the next has all that came meanwhile.
func (m *model) keepDraft() tea.Cmd {
	if m.drafts.file == nil || m.drafts.busy || m.unkept() == m.drafts.at {
		return nil
	}
	m.drafts.busy = true
	keep := m.draftKeeper()
	return m.call(func(context.Context) tea.Msg { return keptDraftMsg{keep()} })
}

// draftKeeper gives what writes the file as things are now. It does nothing when it
// is called after that of a later one.
func (m *model) draftKeeper() func() error {
	if m.drafts.file == nil {
		return func() error { return nil }
	}
	m.drafts.at = m.unkept()
	m.drafts.n++
	set, n, file := m.set, m.drafts.n, m.drafts.file
	if m.drafts.at.writing {
		set = m.set.Copy()
		m.saveWritten(set)
	}
	c, _ := set.Unsaved()
	return func() error { return file.Keep(n, c) }
}

// saveWritten puts what is being written in set.
func (m *model) saveWritten(set *comment.Set) {
	for _, s := range m.sheets() {
		if c, ok := s.diff.Writing(); ok && s.diff.Changed() {
			set.Save(s.draft, c.Text)
		}
	}
}

func (m *model) onKeptDraft(msg keptDraftMsg) tea.Cmd {
	m.drafts.busy = false
	if msg.err == nil {
		m.drafts.told = false
		return nil
	}
	m.log.Warn("cannot keep what is being written", logging.KeyError, msg.err)
	again := tea.Tick(saveRetry, func(time.Time) tea.Msg { return retryDraftMsg{} })
	if m.drafts.told {
		return again
	}
	m.drafts.told = true
	return tea.Batch(again, m.say(text.Concat(text.Const("save your comment before you close this pane, as it could not be kept: "), text.Clean(msg.err.Error()).Line())))
}

// keepLast is for the end: what could not be saved stays in the file.
func (m *model) keepLast() {
	if err := m.draftKeeper()(); err != nil {
		m.log.Warn("cannot keep what is not saved", logging.KeyError, err)
	}
}
