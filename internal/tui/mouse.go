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
	newsPlace    struct{} // the way to the release notes in the row of keys
)

// wheelRows is how far a step of the wheel scrolls.
const wheelRows = 3

const (
	// doublePress is how soon the second press of a double click comes.
	doublePress = 500 * time.Millisecond
	// dragGap is how often the lines go on while the mouse is past the edge.
	dragGap = 50 * time.Millisecond
	// gapPause is the pause of a gapDrag, about as long as a frame.
	gapPause = 16 * time.Millisecond
)

// drag is what the mouse holds from the press to the release: one value of a type
// for each thing that can be dragged, or nil.
type drag interface {
	// to is for the mouse being moved to e with its button down.
	to(m *model, e tea.Mouse) tea.Cmd
	// end is for the end, after which none of the others is called.
	end(m *model) tea.Cmd
}

// letGo ends a drag, if there is one.
func (m *model) letGo() tea.Cmd {
	d := m.drag
	m.drag = nil
	m.dragOn.stop()
	if d == nil {
		return nil
	}
	return d.end(m)
}

// lostRelease ends a drag that is still going on when the mouse or a key tells
// that the button is up. A release can get lost, such as one outside of the
// window.
func (m *model) lostRelease() tea.Cmd {
	if m.drag == nil {
		return nil
	}
	return m.onRelease()
}

// barDrag is the thumb of a scrollbar. press presses the bar again, as hit but in
// the row that the mouse is in.
type barDrag struct {
	press func(draw.Hit)
	hit   draw.Hit
	top   int // the row of the screen the bar begins at
}

func (d *barDrag) to(_ *model, e tea.Mouse) tea.Cmd {
	d.hit.Y = e.Y - d.top
	d.press(d.hit)
	return nil
}

func (d *barDrag) end(*model) tea.Cmd { return nil }

// hold starts dragging the thumb of a scrollbar that was pressed in row y of the
// screen. A press on one of its arrows is only a step.
func (m *model) hold(press func(draw.Hit), hit draw.Hit, y int) {
	if hit.Grip.Held() {
		m.drag = &barDrag{press, hit, y - hit.Y}
	}
}

// gapDrag is the gap between the panes. A large file takes longer to be broken
// into lines of another width than the mouse takes to its next cell. So after
// each time there is a pause, in which where the mouse went is only noted: the
// panes are late by one time then, however far it goes.
type gapDrag struct {
	at  int // the column or row of the screen the mouse is in
	due bool
}

func (m *model) holdsGap() bool {
	_, ok := m.drag.(*gapDrag)
	return ok
}

func (d *gapDrag) to(m *model, e tea.Mouse) tea.Cmd {
	at := m.across(e)
	if at == d.at {
		return nil
	}
	d.at, d.due = at, true
	if m.dragOn.runs {
		return nil
	}
	return d.follow(m)
}

func (d *gapDrag) follow(m *model) tea.Cmd {
	if !d.due {
		return nil
	}
	d.due = false
	m.resizeTo(d.at)
	return m.dragOn.after(gapPause, func() tea.Cmd { return d.follow(m) })
}

func (d *gapDrag) end(m *model) tea.Cmd {
	if d.due {
		m.resizeTo(d.at)
	}
	return m.save()
}

// across is where the mouse is in the direction the gap can go.
func (m *model) across(e tea.Mouse) int {
	if m.layout().stacked {
		return e.Y
	}
	return e.X
}

// resizeTo has the gap at a column of the screen, or at a row.
func (m *model) resizeTo(at int) {
	l := m.layout()
	switch m.position {
	case config.PositionTop:
		m.resize(at - l.header)
	case config.PositionBottom:
		m.resize(m.height - l.keys - 1 - at)
	case config.PositionLeft:
		m.resize(at)
	default:
		m.resize(m.width - 1 - at)
	}
}

// chooseDrag chooses lines or text in the large pane. choose has it go on to a
// cell of that pane, and tells whether there is more while the mouse stays past
// the edge.
type chooseDrag struct {
	at     tea.Mouse
	choose func(x, y int) (more bool)
}

func (d *chooseDrag) to(m *model, e tea.Mouse) tea.Cmd {
	d.at = e
	return d.follow(m)
}

// end drops text that is still chosen. What a release copies was taken before.
func (d *chooseDrag) end(m *model) tea.Cmd {
	m.diff.Unpick()
	m.pr.pane.Unpick()
	return nil
}

// follow has what is chosen go on to the mouse. Past the edge of the pane it goes
// on by itself.
func (d *chooseDrag) follow(m *model) tea.Cmd {
	if m.over != nil {
		return nil
	}
	l := m.layout()
	in := m.inside(l.diff, l.narrow)
	if !d.choose(d.at.X-in.x, d.at.Y-in.y) || m.dragOn.runs {
		return nil
	}
	return m.dragOn.after(dragGap, func() tea.Cmd { return d.follow(m) })
}

// scrolled has what is chosen follow the text that moved under the mouse.
func (m *model) scrolled() tea.Cmd {
	if d, ok := m.drag.(*chooseDrag); ok {
		return d.follow(m)
	}
	return nil
}

func (m *model) onClick(e tea.Mouse) tea.Cmd {
	// The end of a drag can move things, and the press is on what was seen.
	hit := m.screen().places.At(e.X, e.Y)
	return tea.Batch(m.letGo(), m.click(e, hit))
}

func (m *model) click(e tea.Mouse, hit draw.Hit) tea.Cmd {
	m.leaveThread()
	if e.Button != tea.MouseLeft {
		return nil
	}
	hit.Grip = &draw.Grip{}
	l := m.layout()
	if m.writing() {
		// What is written is saved by a press elsewhere, but for the keys at the
		// bottom, which are those of the box, and for making room for it.
		switch t := hit.Target.(type) {
		case diffPlace: // the pane tells what is elsewhere
		case listPlace:
			if !listpane.OnBar(t.target) { // that only scrolls, as the wheel does
				return tea.Batch(m.leaveDraft(), m.press(e, hit))
			}
		case gapPlace, messagePlace:
			m.unask()
		default:
			// Where there is hardly any room the header is in their place.
			if _, scope := hit.Target.(scopePlace); scope || e.Y < m.height-l.keys {
				return tea.Batch(m.leaveDraft(), m.press(e, hit))
			}
		}
	}
	return m.press(e, hit)
}

// press does what is for a place of the screen.
func (m *model) press(e tea.Mouse, hit draw.Hit) tea.Cmd {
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
		if m.asking.what == askOpen {
			m.asking = question{}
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
		over := m.over
		cmd, bar := over.press(hit)
		if bar {
			m.hold(func(h draw.Hit) {
				if m.over == over { // it can be closed by what comes meanwhile
					over.press(h)
				}
			}, hit, e.Y)
		}
		return cmd
	}
	switch hit.Target.(type) {
	case pullTextPlace, pullListPlace, pullPlace:
		return m.pressPull(hit, e)
	}
	if t, ok := hit.Target.(diffPlace); ok {
		m.inList = false
		hit.Target = t.target
		return m.pressDiff(hit, e)
	}
	m.unask()
	switch t := hit.Target.(type) {
	case listPlace:
		// The list learns of the focus after this, so that its rows do not
		// move away under the mouse. What is written keeps the focus.
		m.inList = !m.writing()
		hit.Target = t.target
		did := m.list.Press(hit)
		if did == listpane.Scrolled {
			m.hold(func(h draw.Hit) { m.list.Press(h) }, hit, e.Y)
		}
		return m.afterList(did, false)
	case gapPlace:
		m.drag = &gapDrag{at: m.across(e)}
	case messagePlace:
		m.hush()
	case newsPlace:
		return m.openWhatsNew()
	case configPlace:
		return m.say(text.Const("rexiew config check tells what is wrong in config.toml"))
	}
	return nil
}

func (m *model) onDrag(e tea.Mouse) tea.Cmd {
	if m.drag == nil {
		return nil
	}
	return m.drag.to(m, e)
}

func (m *model) onRelease() tea.Cmd {
	cmd := m.letGo()
	if m.over == nil {
		m.diff.Release()
	}
	return cmd
}

// onWheel scrolls what is under the mouse, whichever pane has the focus.
func (m *model) onWheel(e tea.Mouse) tea.Cmd {
	if m.holdsGap() { // its release was lost, and nothing else may come to tell
		return tea.Batch(m.lostRelease(), m.onWheel(e))
	}
	if m.asking.what == askQuit {
		m.unask()
	}
	n, across := wheelRows, 0
	switch e.Button {
	case tea.MouseWheelUp:
		n = -n
	case tea.MouseWheelDown:
	case tea.MouseWheelLeft:
		n, across = 0, -1
	case tea.MouseWheelRight:
		n, across = 0, 1
	default:
		return nil
	}
	if e.Mod.Contains(tea.ModShift) && n != 0 {
		across = n / wheelRows
	}
	at := m.screen().places.At(e.X, e.Y)
	if _, ok := at.Target.(diffPlace); ok && across != 0 && m.over == nil && m.diff.Sideways(across) {
		return m.scrolled()
	}
	if n == 0 {
		return nil
	}
	if p, ok := m.over.(*searchPopup); ok {
		return p.wheel(at, n)
	}
	if m.over != nil {
		m.over.scroll(n)
		return nil
	}
	switch at.Target.(type) {
	case diffPlace:
		m.diff.Scroll(n)
		return m.scrolled()
	case listPlace:
		m.list.Scroll(n)
	case pullTextPlace:
		m.pr.pane.Body().Down(n)
		return m.scrolled()
	case pullListPlace:
		m.pr.pane.ScrollList(n)
	}
	return nil
}
