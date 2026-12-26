package tui

import (
	"cmp"
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// Editor opens files in the editor of the user.
type Editor interface {
	// Open opens a file of the working tree at path, which is relative to the
	// root, at a line from 1 on. It gives nil when that is done, and else what needs the
	// terminal of rexiew. The error wraps ErrFileGone when there is no such
	// file.
	Open(ctx context.Context, path string, line int) (Handover, error)
	// OpenConfig is Open for the config file, which it makes when there is none.
	// The error is a *config.Unwritable when it could not be saved.
	OpenConfig(ctx context.Context, line int) (Handover, error)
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
		inEditor
		run Handover
		err error
	}
	// editedMsg tells that the terminal is back.
	editedMsg struct {
		inEditor
		err error
	}
)

// inEditor is what was opened in the editor.
type inEditor struct {
	path string
	line int
	// from is the popup when it is the config file, and path is empty then.
	from *settingsPopup
}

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
		return editorMsg{inEditor{path: path, line: line}, run, err}
	})
}

// edit opens the config file, at its first mistake when it has any.
func (p *settingsPopup) edit() tea.Cmd {
	m := p.m
	if m.opening {
		return nil
	}
	m.opening = true
	line := 0
	for _, e := range m.settings.problems {
		if !e.Warning && e.Line > 0 && (line == 0 || e.Line < line) {
			line = e.Line
		}
	}
	line = cmp.Or(line, 1)
	return m.call(func(ctx context.Context) tea.Msg {
		run, err := m.editor.OpenConfig(ctx, line)
		return editorMsg{inEditor{line: line, from: p}, run, err}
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
	if u, ok := errors.AsType[*config.Unwritable](msg.err); ok && msg.from != nil && m.over == popup(msg.from) {
		m.opening = false
		msg.from.refuse(u, true)
		return nil
	}
	if msg.err != nil || msg.run == nil {
		return m.toldOpened(msg.inEditor, msg.err)
	}
	if m.writing() || m.typesInto() != nil { // the mouse began it meanwhile
		m.opening = false
		return m.say(text.Const("the editor is not opened: you write something here"))
	}
	// An editor is not to be told that the terminal became light or dark.
	return tea.Sequence(tea.Raw(stopListening), tea.Exec(msg.run, func(err error) tea.Msg {
		return editedMsg{msg.inEditor, err}
	}))
}

// onEdited takes the terminal back, whose colors can be others now.
func (m *model) onEdited(msg editedMsg) tea.Cmd {
	var read tea.Cmd
	if msg.from != nil { // for its mistakes to be there at once
		read = m.call(func(context.Context) tea.Msg { return readConfigMsg{m.config.Read()} })
	}
	return tea.Batch(m.askTerminal(), m.toldOpened(msg.inEditor, msg.err), read)
}

func (m *model) toldOpened(o inEditor, err error) tea.Cmd {
	m.opening = false
	name := text.Name(o.path)
	if o.from != nil {
		name = m.configPath
	}
	switch {
	case errors.Is(err, ErrFileGone):
		return m.say(text.Concat(name, text.Const(" is gone")))
	case err != nil:
		m.log.Warn("cannot open the editor", logging.KeyError, err)
		return m.say(text.Concat(text.Const("editor: "), text.Clean(err.Error()).Line()))
	}
	return m.say(text.Concat(text.Const("opened "), name, text.Const(":"), text.Int(o.line)))
}
