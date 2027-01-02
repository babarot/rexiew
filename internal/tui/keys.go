package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/keyhelp"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// keyNames is a key press as the names in the key map. A terminal, or an input
// method, can send several characters as one press, and each is a key here.
func keyNames(k tea.Key) []string {
	k = shifted(k)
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

// shifted is k with the text it writes: ? rather than shift+/.
func shifted(k tea.Key) tea.Key {
	if k.Text == "" && k.ShiftedCode != 0 && k.Mod&^(tea.ModShift|tea.ModCapsLock|tea.ModNumLock) == 0 {
		k.Text = string(k.ShiftedCode)
	}
	return k
}

// isModifierAlone tells whether k is shift, ctrl or alt, pressed for the key that
// comes next. The console of Windows gives a zero for one of these, which is also
// what ctrl+space writes, so there is no ctrl+space there. Taken for a key, the
// shift of a second Q would take back the first.
func isModifierAlone(k tea.Key, goos string) bool {
	return goos == "windows" && k.Code == tea.KeySpace && k.Mod == tea.ModCtrl && k.Text == ""
}

// heldKey is a key by its name, and the number of the press it came with.
type heldKey struct {
	name  string
	press int
}

func (m *model) onKey(k tea.Key) tea.Cmd {
	if m.writing() {
		return m.onTyped(k)
	}
	if w := m.typesInto(); w != nil && len(m.held) == 0 && !m.trip.typed {
		return m.typeInto(w, k)
	}
	if m.opening {
		return m.typedForEditor(k)
	}
	m.presses++
	var cmds []tea.Cmd
	for _, name := range keyNames(k) {
		if m.trip.typed && name != "ctrl+c" {
			m.held = append(m.held, heldKey{name, m.presses})
			continue
		}
		if cmd, ok := m.dropped(name); ok {
			cmds = append(cmds, cmd)
			continue
		}
		if len(m.held) > 0 || m.waiting() || m.needsLines(name) {
			if a, ok := m.lookup(name); (!ok || !m.getsOut(a)) && !m.goesOut(a) && !m.goesOn(a) && !m.jumpsAhead(a) {
				m.held = append(m.held, heldKey{name, m.presses})
				continue
			}
		}
		cmds = append(cmds, m.pressKey(heldKey{name, m.presses}))
		// The first of several can have opened a box to write in, which the
		// rest is for.
	}
	return tea.Batch(cmds...)
}

// getsOut is for what gets one out of a wait. A letter does not when it can be
// one of a text.
func (m *model) getsOut(a keymap.Action) bool {
	switch a {
	case keymap.Interrupt:
		return true
	case keymap.Quit, keymap.QuitDiscard:
		return !m.heldOpener()
	}
	return false
}

// goesOut reports whether a key is about sending, so that it is done at once or
// not at all: the comments and the agents it is about are those on the screen
// at that moment. A key that comes after held ones waits with them, as it can
// be a part of a text.
func (m *model) goesOut(a keymap.Action) bool {
	_, picking := m.over.(*agentsPopup)
	return len(m.held) == 0 && (picking || sends(a))
}

// goesOn reports whether a key is to look at something else, which is no reason
// to wait for what is being read. As those that send it waits with the keys
// that are held.
func (m *model) goesOn(a keymap.Action) bool {
	switch m.over.(type) {
	case *commitsPopup, *basesPopup, *settingsPopup:
		return len(m.held) == 0
	case nil:
		if m.pr.open || m.trip.visit != nil {
			return false
		}
		return len(m.held) == 0 && m.loading() && (a == keymap.ScopeNext || a == keymap.BasePick || a == keymap.CommitPick || a == keymap.Settings)
	}
	return false
}

// jumpsAhead reports whether a key goes to another tab or asks for one more read,
// neither of which waits for the read it may be a way out of. That one goes on,
// and the other comes after it, so a slow read is not begun over and over. Only
// behind a key that can open something to write in it waits, since it can be a
// letter of what is typed.
func (m *model) jumpsAhead(a keymap.Action) bool {
	switch a {
	case keymap.Refresh, keymap.TabChanges, keymap.TabAllFiles, keymap.TabPR:
	default:
		return false
	}
	return !m.heldOpener()
}

// heldOpener reports whether a key is held that can open something to write in,
// or the settings, where the keys after it do other things.
func (m *model) heldOpener() bool {
	return slices.ContainsFunc(m.held, func(k heldKey) bool {
		opens, _ := m.lookup(k.name)
		switch opens {
		case keymap.Comment, keymap.Edit, keymap.Enter, keymap.BasePick, keymap.Comments,
			keymap.Search, keymap.Find, keymap.GotoLine, keymap.Settings:
			return true
		}
		return false
	})
}

// needsLines reports whether a key is for lines that are not there yet. It
// waits for them though others go on to the next file: what is typed after it
// is a comment, or meant for the editor.
func (m *model) needsLines(name string) bool {
	if m.over != nil || m.bar != nil || m.writing() || !m.coming() {
		return false
	}
	a, _ := m.lookup(name)
	return a == keymap.Comment || !m.listFocused() && (a == keymap.Edit || a == keymap.Enter)
}

func sends(a keymap.Action) bool {
	return a == keymap.Send || a == keymap.SendTo || a == keymap.Copy
}

// coming reports that the lines of the file are not on the screen yet. A key
// for a comment does nothing then, and what is typed after it is meant for that
// comment: it must not send the others.
func (m *model) coming() bool {
	if m.pr.open || m.trip.visit != nil {
		return m.trip.visit != nil
	}
	return !m.loading() && (m.waiting() || m.shown.Path != "" && m.lines == nil)
}

// pressHeld is pressKey for a key that was held. One that sends does not: it
// was pressed before what it would send was on the screen.
func (m *model) pressHeld(k heldKey) tea.Cmd {
	if cmd, ok := m.dropped(k.name); ok {
		return cmd
	}
	if a, ok := m.lookup(k.name); ok && sends(a) && !m.writing() {
		return m.say(text.Concat(text.Clean(k.name).Line(), text.Const(" came too early: press it again")))
	}
	return m.pressKey(k)
}

// lookup is the action of a key where the keys go now: to the popup, else to
// the pane with the focus.
func (m *model) lookup(name string) (keymap.Action, bool) {
	in := keymap.InDiff
	switch {
	case m.over != nil:
		in = m.over.keys()
	case m.bar != nil:
		in = keymap.InFilter
	case m.listFocused():
		in = keymap.InList
	}
	a, ok := m.settings.Keys.Lookup(name, in)
	if !ok && in == keymap.InList {
		// They are about the file, which is beside the list, and without them what
		// is typed next would be keys.
		if a, ok = m.settings.Keys.Lookup(name, keymap.InDiff); a != keymap.Find && a != keymap.GotoLine && a != keymap.Comment {
			return "", false
		}
	}
	return a, ok
}

func (m *model) pressKey(k heldKey) tea.Cmd {
	m.pressNo = k.press
	if m.writing() {
		m.hush()
		return m.typeName(k.name)
	}
	if w := m.typesInto(); w != nil {
		m.hush()
		if s, ok := typed(k.name); ok {
			return w.insert(s)
		}
		return m.controlOf(w, k.name)
	}
	if m.asking.what == askSend { // that is for the mouse
		m.asking = question{}
	}
	if p, ok := m.over.(*agentsPopup); ok {
		if n, ok := number(k.name); ok {
			m.hush()
			p.clicks.stop()
			return p.pick(n - 1)
		}
	}
	a, ok := m.lookup(k.name)
	if ok && m.askedBy == k.press && m.answers(a) {
		return nil // one press does not ask and answer
	}
	m.hush()
	if ok && sends(a) && m.over == nil && m.coming() {
		return m.say(text.Const("the file is still loading: press it again after that"))
	}
	if !ok {
		if p, picking := m.over.(*agentsPopup); picking {
			p.typing = true
		}
		m.unask()
		return nil
	}
	return m.do(a)
}

// do does an action, whether a key or a press on its hint asked for it.
func (m *model) do(a keymap.Action) tea.Cmd {
	m.log.Debug("action", logging.KeyAction, string(a))
	if a == keymap.Interrupt {
		return tea.Quit
	}
	switch {
	case m.writing():
		return m.doWriting(a)
	case m.over != nil:
		return m.over.do(a)
	case m.bar != nil && a != keymap.TabChanges && a != keymap.TabAllFiles && a != keymap.TabPR: // those are pressed in the header
		return m.bar.do(a)
	case a == keymap.QuitDiscard:
		return m.quitDropping()
	case m.asking.what == askQuit && a == keymap.Escape:
		m.unask()
		return nil
	case a != keymap.Delete:
		m.unask()
	}
	if m.pr.open {
		if cmd, ok := m.doInPull(a); ok {
			return cmd
		}
	} else if m.listFocused() {
		if cmd, ok := m.doInList(a); ok {
			return cmd
		}
	} else if cmd, ok := m.doInDiff(a); ok {
		return cmd
	}
	switch a {
	case keymap.Quit:
		return m.quit()
	case keymap.Send, keymap.SendTo:
		return m.startSend(a == keymap.SendTo)
	case keymap.Copy:
		return m.copyComments()
	case keymap.Comments:
		return m.openComments()
	case keymap.Focus:
		m.inList = m.hasList() && !m.inList
	case keymap.KeyList:
		return m.openKeys()
	case keymap.Settings:
		m.openSettings()
	case keymap.NextFile:
		m.list.NextFile()
		return m.follow()
	case keymap.PrevFile:
		m.list.PrevFile()
		return m.follow()
	case keymap.Refresh:
		return m.refresh()
	case keymap.ScopeNext:
		return m.nextScope()
	case keymap.BasePick:
		return m.openBases()
	case keymap.CommitPick:
		return m.openCommits()
	case keymap.Search:
		return m.openSearch()
	case keymap.Find, keymap.GotoLine:
		return m.openBar(a == keymap.GotoLine)
	case keymap.Comment: // from the list
		m.inList = false
		return m.comment()
	case keymap.Wrap:
		s := m.diff.Settings()
		s.Wrap = !s.Wrap
		m.setDiff(s)
		return m.inSource()
	case keymap.Rendered:
		return m.toggleRendered()
	case keymap.Split:
		return m.toggleSplit()
	case keymap.ListHide, keymap.ListPosition, keymap.ListGrow, keymap.ListShrink:
		return m.changeList(a)
	case keymap.TabChanges:
		return m.toTab(changesTab)
	case keymap.TabAllFiles:
		return m.toTab(filesTab)
	case keymap.TabPR:
		return m.openPull()
	case keymap.OpenPR:
		return m.browsePull()
	}
	return nil
}

// refresh reads what is on the screen once more, or goes on to the last turn
// when there is a newer one.
func (m *model) refresh() tea.Cmd {
	switch {
	case m.tab == filesTab:
		m.all.asked = true
		m.all.from.Refresh()
	case m.newTurn():
		return m.look(m.lastTurn())
	default:
		m.reader.Refresh()
	}
	return nil
}

// doInDiff does what the pane of the diff has for a, and reports whether it
// has anything.
func (m *model) doInDiff(a keymap.Action) (tea.Cmd, bool) {
	if m.inStack() {
		if cmd, ok := m.doInStack(a); ok {
			return cmd, true
		}
	} else if move(m.diff, a) {
		return nil, true
	}
	_, lines := m.diff.Cursor()
	if !lines && m.current(m.sheet) {
		switch a {
		case keymap.Select, keymap.SelectDown, keymap.Delete, keymap.NextChange, keymap.PrevChange:
			return m.say(text.Const("no lines to comment on here")), true
		}
	}
	switch a {
	case keymap.Enter:
		if _, ok := m.diff.OnSent(); ok {
			m.diff.Toggle()
		} else if !m.diff.OpenFold() {
			return m.comment(), true
		}
	case keymap.Comment:
		return m.comment(), true
	case keymap.Edit:
		if _, ok := m.diff.Here(); ok {
			return m.editHere(), true
		}
		return m.openEditor(), true
	case keymap.Delete:
		if lines {
			return m.deleteHere(), true
		}
	case keymap.NextComment:
		if lines && !m.diff.NextComment() {
			return m.say(text.Const("no comment below")), true
		}
	case keymap.PrevComment:
		if lines && !m.diff.PrevComment() {
			return m.say(text.Const("no comment above")), true
		}
	case keymap.Select:
		m.diff.Stretch()
	case keymap.SelectDown:
		m.diff.Add()
	case keymap.Escape:
		m.diff.ClearChoice()
	case keymap.NextChange:
		if lines && !m.diff.NextChange() {
			return m.say(text.Const("no change below")), true
		}
	case keymap.PrevChange:
		if lines && !m.diff.PrevChange() {
			return m.say(text.Const("no change above")), true
		}
	case keymap.ScrollRight:
		if lines {
			return m.stepped(m.diff.Right()), true
		}
	case keymap.ScrollLeft:
		if lines {
			return m.stepped(m.diff.Left()), true
		}
	case keymap.FoldFile, keymap.FoldFiles:
		switch {
		case m.settings.Diff.Files != config.FilesAll:
			return m.say(text.Const("only with diff.files = all is there a file to fold")), true
		case m.tab == filesTab:
			return m.say(text.Const("files are folded only in Changes")), true
		}
	default:
		return nil, false
	}
	return nil, true
}

// stepped tells why a step to the side did nothing.
func (m *model) stepped(did diffpane.Step) tea.Cmd {
	switch did {
	case diffpane.Nothing:
		return m.say(text.Const("lines wrap: nothing to scroll"))
	case diffpane.Held:
		return m.say(text.Const("a comment is in these lines: they stay open"))
	}
	return nil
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
	d := m.diff.Settings()
	if d.View == config.ViewSplit {
		d.View = config.ViewUnified
	} else {
		d.View = config.ViewSplit
	}
	m.setDiff(d)
	switch {
	case m.tab == filesTab: // its source is in one column too
		return m.say(text.Const("side by side is for Changes: Files has one version"))
	case m.diff.Rendered():
		return m.inSource()
	}
	if d.View == config.ViewSplit && !m.diff.Split() {
		return m.say(text.Concat(text.Const("split needs "), text.Int(diffpane.MinSplitWidth),
			text.Const(" columns: showing unified")))
	}
	return nil
}

// changeList moves, hides or resizes the pane of the list, or the info pane when
// the PR tab is open.
func (m *model) changeList(a keymap.Action) tea.Cmd {
	if m.narrow() {
		if a == keymap.ListHide {
			if _, blank := m.note(); !blank {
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
		side := m.side()
		*side = next[*side]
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
		keymap.NextFile, keymap.PrevFile, keymap.Wrap, keymap.Rendered, keymap.ListHide, keymap.Refresh,
		keymap.NextChange, keymap.PrevChange, keymap.ScrollLeft, keymap.ScrollRight,
		keymap.Enter, keymap.Escape, keymap.KeyList, keymap.Quit, keymap.Interrupt,
		keymap.FoldSection, keymap.ScrollPage, keymap.WhatsNew,
		keymap.Comment, keymap.Edit, keymap.Delete, keymap.NextComment, keymap.PrevComment,
		keymap.Select, keymap.SelectDown, keymap.Comments, keymap.QuitDiscard, keymap.NewLine,
		keymap.Send, keymap.SendTo, keymap.Copy, keymap.Settings,
		keymap.ScopeNext, keymap.BasePick, keymap.CommitPick,
		keymap.TabChanges, keymap.TabAllFiles, keymap.TabPR, keymap.OpenPR, keymap.Search, keymap.Find, keymap.GotoLine:
		return true
	case keymap.FoldFile, keymap.FoldFiles:
		return m.settings.Diff.Files == config.FilesAll
	case keymap.Focus, keymap.Fold, keymap.Unfold, keymap.Split, keymap.ListPosition,
		keymap.ListGrow, keymap.ListShrink, keyhelp.DragCopy, keyhelp.DragBorder:
		return !m.narrow()
	}
	return false
}
