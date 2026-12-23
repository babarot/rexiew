package tui

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// Editor opens a file of the working tree in the editor of the user.
type Editor interface {
	// Open opens the file at path, which is relative to the root, at a line
	// from 1 on. It gives nil when that is done, and else what needs the
	// terminal of rexiew. The error wraps ErrFileGone when there is no such
	// file.
	Open(ctx context.Context, path string, line int) (Handover, error)
}

// Handover is a program that has the terminal while it runs.
type Handover = tea.ExecCommand

// ErrFileGone is the error of an Editor for a file that is not there any more.
var ErrFileGone = errors.New("the file is gone")

// editing is what opens files, and whether it is just doing so.
type editing struct {
	editor  Editor
	opening bool
}

type (
	editorMsg struct {
		path string
		line int
		run  Handover
		err  error
	}
	// editedMsg tells that the terminal is back.
	editedMsg struct {
		path string
		line int
		err  error
	}
)

// openEditor opens the file on the screen at the line of the cursor, as it is
// now: for a deleted line that is what comes after it.
func (m *model) openEditor() tea.Cmd {
	if m.shown.Path == "" || m.opening {
		return nil
	}
	if m.coming() {
		return m.say(text.Const("the file is still loading: press it again after that"))
	}
	m.opening = true
	path, line := m.shown.Path, max(m.here().line, 1)
	return m.call(func(ctx context.Context) tea.Msg {
		run, err := m.editor.Open(ctx, path, line)
		return editorMsg{path, line, run, err}
	})
}

// typedForEditor drops a key: it was pressed for the editor, which is not there
// yet, and could do anything here.
func (m *model) typedForEditor(k tea.Key) tea.Cmd {
	for _, name := range keyNames(k) {
		if a, _ := m.lookup(name); a == keymap.Interrupt {
			return m.do(a)
		}
	}
	return m.say(text.Const("the editor is still opening: no key works until then"))
}

func (m *model) onEditor(msg editorMsg) tea.Cmd {
	if msg.err != nil || msg.run == nil {
		return m.toldOpened(msg.path, msg.line, msg.err)
	}
	if m.writing() || m.typesInto() != nil { // the mouse began it meanwhile
		m.opening = false
		return m.say(text.Const("the editor is not opened: you write something here"))
	}
	// An editor is not to be told that the terminal became light or dark.
	return tea.Sequence(tea.Raw(stopListening), tea.Exec(msg.run, func(err error) tea.Msg {
		return editedMsg{msg.path, msg.line, err}
	}))
}

// onEdited takes the terminal back, whose colors can be others now.
func (m *model) onEdited(msg editedMsg) tea.Cmd {
	return tea.Batch(m.askTerminal(), m.toldOpened(msg.path, msg.line, msg.err))
}

func (m *model) toldOpened(path string, line int, err error) tea.Cmd {
	m.opening = false
	switch {
	case errors.Is(err, ErrFileGone):
		return m.say(text.Concat(text.Name(path), text.Const(" is gone")))
	case err != nil:
		m.log.Warn("cannot open the editor", logging.KeyError, err)
		return m.say(text.Concat(text.Const("editor: "), text.Clean(err.Error()).Line()))
	}
	return m.say(text.Concat(text.Const("opened "), text.Name(path), text.Const(":"), text.Int(line)))
}
