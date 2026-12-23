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

// question is what waits to be asked for a second time.
type question uint8

const (
	noQuestion question = iota
	askDelete           // the comment in the diff
	askListed           // the one in the list of comments
	askDrop             // what is written
	askQuit             // all comments, and quit
	askSend             // a press on what sends
)

// answeredBy reports whether a is what q waits for.
func (q question) answeredBy(a keymap.Action) bool {
	switch q {
	case askDelete, askListed:
		return a == keymap.Delete
	case askQuit:
		return a == keymap.QuitDiscard
	}
	return false
}

type askOverMsg struct{ n int }

// ask waits for the second time. The number tells the timer of this wait from
// those before.
func (m *model) ask(q question) tea.Cmd {
	m.asking, m.askedBy = q, m.pressNo
	m.asks++
	n := m.asks
	return tea.Tick(askTime, func(time.Time) tea.Msg { return askOverMsg{n} })
}

func (m *model) onAskOver(msg askOverMsg) {
	if msg.n == m.asks {
		m.asking = noQuestion
		m.diff.EndWait()
		if p, ok := m.over.(*commentsPopup); ok {
			p.asked = ""
		}
	}
}

// unask ends the wait, as every other key and press does.
func (m *model) unask() {
	m.asking = noQuestion
	m.diff.Dismiss()
}

func (m *model) writing() bool {
	_, ok := m.diff.Writing()
	return ok
}

// comment begins to write: on the lines chosen, on the line of the cursor, or
// in the comment that is there.
func (m *model) comment() tea.Cmd {
	if m.coming() {
		return m.refuse(text.Const("the file is still loading: press it again after that"))
	}
	c, ok := m.diff.Chosen()
	switch at, _ := m.diff.Cursor(); {
	case ok:
	case at.Comment != "":
		return m.rewrite(at.Comment)
	case at.Folded > 0:
		return m.refuse(text.Const("these lines are folded away: open them first"))
	}
	if !ok || !m.current() {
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
	if m.current() && !m.lost[id] {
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
		m.draft, m.all.sought = d, sought{}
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

// deleteHere deletes the comment of the cursor the second time.
func (m *model) deleteHere() tea.Cmd {
	k := m.settings.Keys.Hint(keymap.Delete, keymap.InDiff)
	id, sure := m.diff.AskDelete(text.Clean(k).Line())
	switch {
	case id == "":
		m.unask()
		return m.say(text.Const("no comment here"))
	case !sure:
		return m.ask(askDelete)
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
	c, ok := m.diff.Writing()
	if !ok {
		return nil
	}
	_, did := m.set.Save(m.draft, c.Text)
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
	m.draft = comment.Draft{}
	m.asking = noQuestion
	m.revision++
	m.strayed = true
	m.countComments()
	m.diff.Done(m.boxes())
}

// leaveDraft is for going elsewhere: nothing that was written is lost by that.
func (m *model) leaveDraft() tea.Cmd {
	if m.writing() && !m.diff.Changed() {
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
	m.asking = noQuestion
	m.diff.Key(name)
	return nil
}

func (m *model) insert(s string) tea.Cmd {
	m.asking = noQuestion
	if m.diff.Insert(s) {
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

// pressDiff is a press in the pane of the diff, in row y of the screen.
func (m *model) pressDiff(h draw.Hit, y int) tea.Cmd {
	if _, ok := h.Target.(barPlace); ok {
		m.bar.press(h.X - m.bar.at)
		return nil
	}
	now := time.Now()
	soon := now.Sub(m.pressed) < doublePress
	m.pressed = now
	m.asking = noQuestion
	switch m.diff.Press(h, soon) {
	case diffpane.OnBar:
		l := m.layout()
		m.hold(func(h draw.Hit) { m.diff.Press(h, false) }, h, y, m.diffRows(l).h)
	case diffpane.OnLine:
		m.drag.lines, m.drag.y = true, y
	case diffpane.Waits:
		if m.writing() {
			return m.ask(askDrop)
		}
		return m.ask(askDelete)
	case diffpane.Comments:
		return m.comment()
	case diffpane.Edits:
		return m.editHere()
	case diffpane.Deletes:
		if id, ok := m.diff.Here(); ok {
			return m.remove(id)
		}
	case diffpane.Saves:
		return m.saveDraft(added)
	case diffpane.Cancels:
		m.endDraft()
	case diffpane.Leaves:
		return tea.Batch(m.leaveDraft(), m.pressDiff(h, y))
	}
	return nil
}

// dragLines has the lines chosen follow the mouse. Past the edge of the pane
// they go on by themselves.
func (m *model) dragLines() tea.Cmd {
	if !m.drag.lines || m.over != nil {
		return nil
	}
	l := m.layout()
	if !m.diff.Drag(m.drag.y-m.inside(l.diff, l.narrow).y) || m.drag.ticking {
		return nil
	}
	m.drag.ticking = true
	n := m.drags
	return tea.Tick(dragGap, func(time.Time) tea.Msg { return dragMsg{n} })
}

func (m *model) onDragOn(msg dragMsg) tea.Cmd {
	if msg.n != m.drags || !m.drag.ticking {
		return nil
	}
	m.drag.ticking = false
	return m.dragLines()
}

// quitDropping deletes all comments and quits, when it is asked for twice.
func (m *model) quitDropping() tea.Cmd {
	if m.set.Len() > 0 && m.asking != askQuit {
		m.unask()
		m.asking, m.askedBy = askQuit, m.pressNo
		m.asks++ // no time ends this one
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
