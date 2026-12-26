package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// askTime is how long something waits to be asked for a second time.
const askTime = 2500 * time.Millisecond

// question is what waits to be asked for a second time. The pane of the diff
// knows by itself what a button or a key of it waits for.
type question struct {
	what asked
	id   string    // of the comment, for askListed, and the address, for askOpen
	at   time.Time // of the last press, for askOpen
}

type asked uint8

const (
	askNothing asked = iota
	askListed        // to delete a comment in the list of comments
	askAll           // to dismiss all comments that were sent, in that list
	askQuit          // to drop all comments, and quit
	askSend          // to send, by a press
	askOpen          // to open a link, by a press
)

// answers reports whether a is what is waited for.
func (m *model) answers(a keymap.Action) bool {
	switch a {
	case keymap.Delete:
		return m.asking.what == askListed || m.diff.AsksDelete()
	case keymap.DismissAll:
		return m.asking.what == askAll
	case keymap.QuitDiscard:
		return m.asking.what == askQuit
	}
	return false
}

// ask waits for the second time. For what the pane of the diff asks q is empty.
func (m *model) ask(q question) tea.Cmd {
	m.asking, m.askedBy = q, m.pressNo
	s := m.sheet
	return m.askOver.after(askTime, func() tea.Cmd {
		m.asking = question{}
		s.diff.EndWait()
		return nil
	})
}

// unask ends the wait, as every other key and press does.
func (m *model) unask() {
	m.asking = question{}
	m.diff.Dismiss()
}

// comment begins to write: on the lines chosen, on the line of the cursor, or
// in the comment that is there.
func (m *model) comment() tea.Cmd {
	if m.coming() {
		return m.refuse(text.Const("the file is still loading: press it again after that"))
	}
	if m.onHeading() {
		return m.refuse(text.Const("no lines to comment on here"))
	}
	c, ok := m.diff.Chosen()
	switch at, _ := m.diff.Cursor(); {
	case ok:
	case at.Comment != "":
		if b, sent := m.sentBox(at.Comment); sent { // what is left to say of its lines
			c.From, c.To, ok = b.From, b.To, true
			break
		}
		return m.rewrite(at.Comment)
	case at.Folded > 0:
		return m.refuse(text.Const("these lines are folded away: open them first"))
	}
	if !ok || !m.current(m.sheet) {
		return m.refuse(text.Const("no lines to comment on here"))
	}
	if b, there := m.page.At(c.From, c.To); there && m.lost[b.ID] {
		return m.placing()
	}
	m.write(m.page.Start(c.From, c.To, m.diff.Folded), c.From, c.To)
	return nil
}

// rewrite opens a comment that is on the screen to be changed.
func (m *model) rewrite(id string) tea.Cmd {
	if m.current(m.sheet) && !m.lost[id] {
		for _, b := range m.page.Boxes {
			if d, ok := m.page.Edit(id, m.diff.Folded); ok && b.ID == id {
				m.write(d, b.From, b.To)
				return nil
			}
		}
	}
	return m.placing()
}

func (m *model) write(d comment.Draft, from, to int) {
	c := diffpane.Comment{ID: d.ID, From: from, To: to, Text: d.Text}
	if i, ok := m.set.Get(d.ID); ok {
		c.Where, c.Stale = where(m.shown.Path, i.Place.Range), i.Place.Stale
	} else {
		c.Where = where(m.shown.Path, d.Code.Range())
	}
	if m.diff.Write(c) {
		m.draft = d
		m.end()
		m.inList = false
	}
}

// editHere is rewrite for the comment of the cursor.
func (m *model) editHere() tea.Cmd {
	id, ok := m.diff.Here()
	if !ok {
		return m.say(text.Const("no comment here"))
	}
	return m.rewrite(id)
}

// deleteHere deletes the comment of the cursor the second time. One that was sent
// goes at once, as the agent has it.
func (m *model) deleteHere() tea.Cmd {
	if id, ok := m.diff.OnSent(); ok {
		return m.dismiss(id)
	}
	k := m.settings.Keys.Hint(keymap.Delete, keymap.InDiff)
	id, sure := m.diff.AskDelete(text.Clean(k).Line())
	switch {
	case id == "":
		m.unask()
		return m.say(text.Const("no comment here"))
	case !sure:
		return m.ask(question{})
	}
	return m.remove(id)
}

func (m *model) remove(id string) tea.Cmd {
	m.unask()
	if !m.set.Delete(id) {
		return nil
	}
	m.showComments()
	return tea.Batch(m.say(text.Const("comment deleted")), m.saveComments())
}

var (
	added = text.Const("comment added")
	// left is for a comment that was saved by going elsewhere, which one may
	// not have meant.
	left = text.Const("comment saved")
)

// saveDraft saves what is written, and says how when it is a new comment.
func (m *model) saveDraft(how text.Line) tea.Cmd {
	s := m.writer()
	if s == nil {
		return nil
	}
	c, _ := s.diff.Writing()
	_, did := m.set.Save(s.draft, c.Text)
	m.endDraft()
	switch did {
	case comment.Nothing:
		return nil
	case comment.Updated:
		how = text.Const("comment updated")
	case comment.Kept:
		how = text.Const("empty: the comment is kept")
		if k := m.settings.Keys.Hint(keymap.Delete, keymap.InDiff); k != "" {
			how = text.Concat(how, text.Const(" ("), text.Clean(k).Line(), text.Const(" deletes it)"))
		}
	}
	return tea.Batch(m.say(how), m.saveComments())
}

// endDraft closes the box, with the comments as they are now.
func (m *model) endDraft() {
	s := m.writer()
	if s == nil {
		return
	}
	s.draft = comment.Draft{}
	m.asking = question{}
	m.revision++
	m.strayed = true
	m.countComments()
	s.diff.Done(m.boxes(s))
}

// leaveDraft is for going elsewhere: nothing that was written is lost by that.
func (m *model) leaveDraft() tea.Cmd {
	if s := m.writer(); s != nil && !s.diff.Changed() {
		m.endDraft()
		return nil
	}
	return m.saveDraft(left)
}

// onTyped is a key press while a comment is written. Text goes in as it is,
// whatever key it could be the name of: an input method sends whole words.
func (m *model) onTyped(k tea.Key) tea.Cmd {
	m.hush()
	if k = shifted(k); k.Text != "" {
		return m.insert(k.Text)
	}
	return m.control(k.Keystroke())
}

// typeName is onTyped for a key that was held back, by its name.
func (m *model) typeName(name string) tea.Cmd {
	if s, ok := typed(name); ok {
		return m.insert(s)
	}
	return m.control(name)
}

// typed is what a key writes, by its name.
func typed(name string) (string, bool) {
	if name == "space" {
		return " ", true
	}
	return name, len([]rune(name)) == 1
}

func (m *model) control(name string) tea.Cmd {
	a, _ := m.settings.Keys.Lookup(name, keymap.InText)
	switch a {
	case keymap.Interrupt, keymap.Enter, keymap.Escape:
		return m.do(a)
	}
	m.asking = question{}
	if s := m.writer(); s != nil {
		s.diff.Key(name)
	}
	return nil
}

func (m *model) insert(s string) tea.Cmd {
	m.asking = question{}
	if w := m.writer(); w == nil || w.diff.Insert(s) {
		return nil
	}
	return m.say(text.Concat(text.Const("not all of it fits: a comment holds "), text.Int(diffpane.MaxComment>>10), text.Const(" KB")))
}

func (m *model) onPaste(s string) tea.Cmd {
	if w := m.typesInto(); w != nil && !m.writing() {
		m.hush()
		return w.insert(s)
	}
	if !m.writing() {
		m.unask()
		if p, ok := m.over.(*agentsPopup); ok {
			p.typing = true
		}
		return nil
	}
	if s == "" {
		return nil
	}
	m.hush()
	return m.insert(s)
}

// doWriting does what the keys and the buttons do while a comment is written.
func (m *model) doWriting(a keymap.Action) tea.Cmd {
	switch a {
	case keymap.Enter:
		return m.saveDraft(added)
	case keymap.Escape:
		m.endDraft()
	case keymap.NewLine:
		return m.insert("\n")
	}
	return nil
}

// pressDiff is a press in the pane of the diff.
func (m *model) pressDiff(h draw.Hit, e tea.Mouse) tea.Cmd {
	if _, ok := h.Target.(barPlace); ok {
		m.bar.press(h.X - m.bar.at)
		return nil
	}
	now := time.Now()
	// The second press on a link opens it, however soon it comes.
	link := diffpane.Linked(h)
	soon := now.Sub(m.pressed) < doublePress && link == ""
	m.pressed = now
	asked := m.asking
	m.asking = question{}
	pane := m.diff
	switch pane.Press(h, soon) {
	case diffpane.OnBar:
		m.hold(func(h draw.Hit) { pane.Press(h, false) }, h, e.Y)
	case diffpane.OnLine:
		m.drag = &chooseDrag{at: e, choose: pane.Drag}
		if c, ok := m.diff.Chosen(); ok && c.How == diffpane.ByMouse { // lines, by one press each
			link = ""
		}
		return m.pressLink(link, asked)
	case diffpane.Waits:
		return m.ask(question{})
	case diffpane.Comments:
		return m.comment()
	case diffpane.Edits:
		return m.editHere()
	case diffpane.Deletes:
		if id, ok := m.diff.Here(); ok {
			return m.remove(id)
		}
	case diffpane.Dismisses:
		if id, ok := m.diff.OnSent(); ok {
			return m.dismiss(id)
		}
	case diffpane.Saves:
		return m.saveDraft(added)
	case diffpane.Cancels:
		m.endDraft()
	case diffpane.Leaves:
		return tea.Batch(m.leaveDraft(), m.pressDiff(h, e))
	}
	return nil
}

// quitDropping deletes all comments and quits, when it is asked for twice.
func (m *model) quitDropping() tea.Cmd {
	if m.set.Len() > 0 && m.asking.what != askQuit {
		m.unask()
		m.asking, m.askedBy = question{what: askQuit}, m.pressNo
		m.askOver.stop() // no time ends this one
		return nil
	}
	m.set.Clear()
	return tea.Quit
}

// firstLine is the first line of s with something in it.
func firstLine(s string) text.Line {
	for l := range strings.Lines(s) {
		if strings.TrimSpace(l) != "" {
			return text.Clean(strings.TrimRight(l, "\r\n")).Line()
		}
	}
	return text.Line{}
}
