package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/listpane"
)

// What can be pressed on the screen, besides a keymap.Action, which is done as
// if its key was pressed. A pane's own places come within its type; the target
// in it is nil on the frame and wherever the pane has nothing to press.
type (
	diffPlace    struct{ target any }
	listPlace    struct{ target any }
	popupPlace   struct{ target any }
	gapPlace     struct{}
	messagePlace struct{}
	pickPlace    struct{} // what sends to the agent chosen in the list
	configPlace  struct{} // the count of mistakes in the config file
	scopePlace   struct{ scope comment.Scope }
)

// wheelRows is how far a step of the wheel scrolls.
const wheelRows = 3

const (
	// doublePress is how soon the second press of a double click comes.
	doublePress = 500 * time.Millisecond
	// dragGap is how often the lines go on while the mouse is past the edge.
	dragGap = 50 * time.Millisecond
)

// drag is what the mouse holds while its button is down: the gap between the
// panes, the scrollbar that bar presses again for each row, or lines of the
// diff.
type drag struct {
	gap       bool
	bar       func(draw.Hit)
	hit       draw.Hit // where the scrollbar was pressed
	top, rows int      // where it starts on the screen, and how high it is

	lines bool
	y     int // the row of the screen the mouse is in
}

// letGo ends a drag.
func (m *model) letGo() {
	m.drag = drag{}
	m.dragOn.stop()
}

func (m *model) onClick(e tea.Mouse) tea.Cmd {
	m.letGo()
	m.leaveThread()
	if e.Button != tea.MouseLeft {
		return nil
	}
	hit := m.screen().places.At(e.X, e.Y)
	l := m.layout()
	if m.writing() {
		// What is written is saved by a press elsewhere, but for the keys at the
		// bottom, which are those of the box, and for making room for it.
		switch hit.Target.(type) {
		case diffPlace: // the pane tells what is elsewhere
		case gapPlace, messagePlace:
			m.unask()
		default:
			// Where there is hardly any room the header is in their place.
			if _, scope := hit.Target.(scopePlace); scope || e.Y < m.height-l.keys {
				return tea.Batch(m.leaveDraft(), m.press(e, hit, l))
			}
		}
	}
	return m.press(e, hit, l)
}

// press does what is for a place of the screen.
func (m *model) press(e tea.Mouse, hit draw.Hit, l layout) tea.Cmd {
	again := m.asking.what == askSend
	if again {
		m.asking = question{}
	}
	switch t := hit.Target.(type) {
	case keymap.Action:
		if t == keymap.Send && !again && m.set.Len() > 0 {
			m.unask()
			return m.ask(question{what: askSend})
		}
		return m.do(t)
	case scopePlace:
		m.unask()
		return m.toScope(t.scope)
	case modePlace:
		if p, ok := m.over.(*searchPopup); ok {
			return p.switchTo(t.code)
		}
		return nil
	case pickPlace:
		p, ok := m.over.(*agentsPopup)
		if !ok {
			return nil
		}
		p.clicks.stop()
		if again {
			return p.pick(p.at)
		}
		return m.ask(question{what: askSend})
	}
	if m.over != nil {
		p, ok := hit.Target.(popupPlace)
		if !ok {
			m.closePopup()
			return nil
		}
		hit.Target = p.target
		over, at := m.over, m.framedPopup()
		cmd, bar := over.press(hit)
		if bar {
			m.hold(func(h draw.Hit) { over.press(h) }, hit, e.Y, at.h-2)
		}
		return cmd
	}
	switch hit.Target.(type) {
	case pullTextPlace, pullListPlace, pullPlace:
		return m.pressPull(hit, e.Y, l)
	}
	if t, ok := hit.Target.(diffPlace); ok {
		m.inList = false
		hit.Target = t.target
		return m.pressDiff(hit, e.Y)
	}
	m.unask()
	switch t := hit.Target.(type) {
	case listPlace:
		// The list learns of the focus after this, so that its rows do not
		// move away under the mouse.
		m.inList = true
		hit.Target = t.target
		did := m.list.Press(hit)
		if did == listpane.Scrolled {
			m.hold(func(h draw.Hit) { m.list.Press(h) }, hit, e.Y, m.inside(l.list, false).h)
		}
		return m.afterList(did, false)
	case gapPlace:
		m.drag.gap = true
	case messagePlace:
		m.hush()
	case configPlace:
		return m.say(text.Const("rexiew config check tells what is wrong in config.toml"))
	}
	return nil
}

// hold starts dragging the thumb of a scrollbar. A press on one of its arrows
// is only a step.
func (m *model) hold(bar func(draw.Hit), hit draw.Hit, y, rows int) {
	if hit.Y > 0 && hit.Y < rows-1 {
		m.drag = drag{bar: bar, hit: hit, top: y - hit.Y, rows: rows}
	}
}

func (m *model) onDrag(e tea.Mouse) tea.Cmd {
	switch {
	case m.drag.gap:
		l := m.layout()
		switch m.position {
		case config.PositionTop:
			m.resize(e.Y - l.header)
		case config.PositionBottom:
			m.resize(m.height - l.keys - 1 - e.Y)
		case config.PositionLeft:
			m.resize(e.X)
		default:
			m.resize(m.width - 1 - e.X)
		}
	case m.drag.bar != nil:
		// Past its ends the thumb stays at the end, and does not come to the
		// arrows, which would move it by one row.
		hit := m.drag.hit
		hit.Y = min(max(e.Y-m.drag.top, 1), m.drag.rows-2)
		m.drag.bar(hit)
	case m.drag.lines:
		m.drag.y = e.Y
		return m.dragLines()
	}
	return nil
}

func (m *model) onRelease() tea.Cmd {
	m.letGo()
	if m.over == nil {
		m.diff.Release()
	}
	return m.save()
}

// onWheel scrolls what is under the mouse, whichever pane has the focus.
func (m *model) onWheel(e tea.Mouse) tea.Cmd {
	if m.asking.what == askQuit {
		m.unask()
	}
	n := wheelRows
	switch e.Button {
	case tea.MouseWheelUp:
		n = -n
	case tea.MouseWheelDown:
	default:
		return nil
	}
	if p, ok := m.over.(*searchPopup); ok {
		return p.wheel(m.screen().places.At(e.X, e.Y), n)
	}
	if m.over != nil {
		m.over.scroll(n)
		return nil
	}
	switch m.screen().places.At(e.X, e.Y).Target.(type) {
	case diffPlace:
		m.diff.Scroll(n)
	case listPlace:
		m.list.Scroll(n)
	case pullTextPlace:
		m.pr.pane.Body().Down(n)
	case pullListPlace:
		m.pr.pane.ScrollList(n)
	}
	return nil
}
