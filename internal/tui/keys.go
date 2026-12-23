package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/keyhelp"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// keyNames is a key press as the names in the key map. A terminal, or an input
// method, can send several characters as one press, and each is a key here.
func keyNames(k tea.Key) []string {
	if k.Text == "" && k.ShiftedCode != 0 && k.Mod&^(tea.ModShift|tea.ModCapsLock|tea.ModNumLock) == 0 {
		k.Text = string(k.ShiftedCode) // ? rather than shift+/
	}
	if k.Text == "" {
		return []string{k.Keystroke()}
	}
	var names []string
	for _, r := range k.Text {
		if r == ' ' {
			names = append(names, "space")
		} else {
			names = append(names, string(r))
		}
	}
	return names
}

func (m *model) onKey(k tea.Key) tea.Cmd {
	var cmds []tea.Cmd
	for _, name := range keyNames(k) {
		if len(m.held) > 0 || m.waiting() {
			if a, ok := m.lookup(name); !ok || !worksWhileWaiting(a) {
				m.held = append(m.held, name)
				continue
			}
		}
		cmds = append(cmds, m.press(name))
	}
	return tea.Batch(cmds...)
}

// worksWhileWaiting is for what gets one out of a wait.
func worksWhileWaiting(a keymap.Action) bool {
	switch a {
	case keymap.Quit, keymap.QuitDiscard, keymap.Interrupt,
		keymap.TabChanges, keymap.TabAllFiles, keymap.TabPR:
		return true
	}
	return false
}

// lookup is the action of a key where the keys go now: to the popup, else to
// the pane with the focus.
func (m *model) lookup(name string) (keymap.Action, bool) {
	in := keymap.InDiff
	switch {
	case m.over != nil:
		in = m.over.keys()
	case m.listFocused():
		in = keymap.InList
	}
	return m.settings.Keys.Lookup(name, in)
}

func (m *model) press(name string) tea.Cmd {
	m.hush()
	a, ok := m.lookup(name)
	if !ok {
		return nil
	}
	return m.do(a)
}

// do does an action, whether a key or a press on its hint asked for it.
func (m *model) do(a keymap.Action) tea.Cmd {
	m.log.Debug("action", "action", string(a))
	if a == keymap.Interrupt {
		return tea.Quit
	}
	if m.over != nil {
		return m.over.do(a)
	}
	if m.listFocused() {
		if cmd, ok := m.doInList(a); ok {
			return cmd
		}
	} else if cmd, ok := m.doInDiff(a); ok {
		return cmd
	}
	switch a {
	case keymap.Quit, keymap.QuitDiscard:
		return tea.Quit
	case keymap.Focus:
		m.inList = m.hasList() && !m.inList
	case keymap.KeyList:
		m.openKeys()
	case keymap.NextFile:
		m.list.NextFile()
		return m.follow()
	case keymap.PrevFile:
		m.list.PrevFile()
		return m.follow()
	case keymap.Refresh:
		m.reader.Refresh()
	case keymap.Wrap:
		m.settings.Diff.Wrap = !m.settings.Diff.Wrap
		m.diff.SetSettings(m.settings.Diff)
	case keymap.Split:
		return m.toggleSplit()
	case keymap.ListHide, keymap.ListPosition, keymap.ListGrow, keymap.ListShrink:
		return m.changeList(a)
	case keymap.TabChanges, keymap.Enter, keymap.Escape, keymap.NewLine:
		// Changes is the only tab, and there is nothing to leave.
	default:
		return m.notYet(a)
	}
	return nil
}

// doInDiff does what the pane of the diff has for a, and reports whether it
// has anything.
func (m *model) doInDiff(a keymap.Action) (tea.Cmd, bool) {
	if move(m.diff, a) {
		return nil, true
	}
	_, lines := m.diff.Cursor()
	switch a {
	case keymap.Enter:
		m.diff.OpenFold()
	case keymap.NextChange:
		if lines && !m.diff.NextChange() {
			return m.say(text.Const("no change below")), true
		}
	case keymap.PrevChange:
		if lines && !m.diff.PrevChange() {
			return m.say(text.Const("no change above")), true
		}
	case keymap.ScrollRight:
		if lines && m.diff.Right() == diffpane.Nothing {
			return m.say(text.Const("lines wrap: nothing to scroll")), true
		}
	case keymap.ScrollLeft:
		if lines && m.diff.Left() == diffpane.Nothing {
			return m.say(text.Const("lines wrap: nothing to scroll")), true
		}
	default:
		return nil, false
	}
	return nil, true
}

// doInList is doInDiff for the list. A file the cursor comes to is shown.
func (m *model) doInList(a keymap.Action) (tea.Cmd, bool) {
	switch {
	case move(m.list, a):
	case a == keymap.Fold:
		m.list.Fold()
	case a == keymap.Unfold:
		m.list.Unfold()
	case a == keymap.Enter:
		return m.afterList(m.list.Enter(), true), true
	default:
		return nil, false
	}
	return m.follow(), true
}

// mover is a pane with a cursor.
type mover interface {
	Down(n int)
	Page(n int)
	HalfPage(n int)
}

// move moves the cursor of a pane, and reports whether a is for that.
func move(p mover, a keymap.Action) bool {
	switch a {
	case keymap.Down:
		p.Down(1)
	case keymap.Up:
		p.Down(-1)
	case keymap.PageDown:
		p.Page(1)
	case keymap.PageUp:
		p.Page(-1)
	case keymap.HalfDown:
		p.HalfPage(1)
	case keymap.HalfUp:
		p.HalfPage(-1)
	default:
		return false
	}
	return true
}

func (m *model) toggleSplit() tea.Cmd {
	d := &m.settings.Diff
	if d.View == config.ViewSplit {
		d.View = config.ViewUnified
	} else {
		d.View = config.ViewSplit
	}
	m.diff.SetSettings(*d)
	if d.View == config.ViewSplit && !m.diff.Split() {
		return m.say(text.Concat(text.Const("split needs "), text.Int(diffpane.MinSplitWidth),
			text.Const(" columns: showing unified")))
	}
	return nil
}

// changeList moves, hides or resizes the pane of the list.
func (m *model) changeList(a keymap.Action) tea.Cmd {
	if m.narrow() {
		if a == keymap.ListHide {
			if len(m.byPath) > 0 {
				m.openFiles()
			}
			return nil
		}
		return m.say(text.Const("the list has no pane on a narrow screen"))
	}
	switch {
	case a == keymap.ListHide:
		m.hidden = !m.hidden
	case a == keymap.ListPosition:
		m.hidden = false
		next := map[string]string{
			config.PositionRight:  config.PositionBottom,
			config.PositionBottom: config.PositionLeft,
			config.PositionLeft:   config.PositionTop,
			config.PositionTop:    config.PositionRight,
		}
		m.position = next[m.position]
	case m.hidden: // a size is for a list one can see
		m.hidden = false
	case a == keymap.ListGrow:
		return m.grow(1)
	case a == keymap.ListShrink:
		return m.grow(-1)
	}
	if m.hidden {
		m.inList = false
	}
	return nil
}

// exists reports whether an action does something on this screen, for the list
// of keys.
func (m *model) exists(a keymap.Action) bool {
	switch a {
	case keymap.Down, keymap.Up, keymap.PageDown, keymap.PageUp, keymap.HalfDown, keymap.HalfUp,
		keymap.NextFile, keymap.PrevFile, keymap.Wrap, keymap.ListHide, keymap.Refresh,
		keymap.NextChange, keymap.PrevChange, keymap.ScrollLeft, keymap.ScrollRight,
		keymap.Enter, keymap.Escape, keymap.KeyList, keymap.Quit, keymap.Interrupt,
		keymap.FoldSection, keymap.ScrollPage:
		return true
	case keymap.Focus, keymap.Fold, keymap.Unfold, keymap.Split, keymap.ListPosition,
		keymap.ListGrow, keymap.ListShrink, keyhelp.DragBorder:
		return !m.narrow()
	}
	return false
}

// notYet tells that a key is known and does nothing in this version, so that
// one does not look for the mistake in the config file.
func (m *model) notYet(a keymap.Action) tea.Cmd {
	var does text.Line
	for _, d := range keymap.Defs() {
		if d.Action == a {
			does = text.Clean(d.Does).Line()
		}
	}
	return m.say(text.Concat(text.Const("not in this version yet: "), does))
}
