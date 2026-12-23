package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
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
	configPlace  struct{} // the count of mistakes in the config file
)

// wheelRows is how far a step of the wheel scrolls.
const wheelRows = 3

// drag is what the mouse holds while its button is down: the gap between the
// panes, or the scrollbar that bar presses again for each row.
type drag struct {
	gap       bool
	bar       func(draw.Hit)
	hit       draw.Hit // where the scrollbar was pressed
	top, rows int      // where it starts on the screen, and how high it is
}

func (m *model) onClick(e tea.Mouse) tea.Cmd {
	m.drag = drag{}
	if e.Button != tea.MouseLeft {
		return nil
	}
	hit := m.screen().places.At(e.X, e.Y)
	if a, ok := hit.Target.(keymap.Action); ok {
		return m.do(a)
	}
	if m.over != nil {
		p, ok := hit.Target.(popupPlace)
		if !ok {
			m.over = nil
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
	l := m.layout()
	switch t := hit.Target.(type) {
	case diffPlace:
		m.inList = false
		hit.Target = t.target
		if m.diff.Press(hit, false) == diffpane.OnBar {
			m.hold(func(h draw.Hit) { m.diff.Press(h, false) }, hit, e.Y, m.inside(l.diff, l.narrow).h)
		}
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

func (m *model) onDrag(e tea.Mouse) {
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
	}
}

func (m *model) onRelease() tea.Cmd {
	m.drag = drag{}
	return m.save()
}

// onWheel scrolls what is under the mouse, whichever pane has the focus.
func (m *model) onWheel(e tea.Mouse) {
	n := wheelRows
	switch e.Button {
	case tea.MouseWheelUp:
		n = -n
	case tea.MouseWheelDown:
	default:
		return
	}
	if m.over != nil {
		m.over.scroll(n)
		return
	}
	switch m.screen().places.At(e.X, e.Y).Target.(type) {
	case diffPlace:
		m.diff.Scroll(n)
	case listPlace:
		m.list.Scroll(n)
	}
}
