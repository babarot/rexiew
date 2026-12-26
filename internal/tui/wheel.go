package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/tui/draw"
)

// wheelRows is how far a step of the wheel scrolls a text.
const wheelRows = 3

// wheelPause is how long nothing has to come from the wheel for the next step to be
// a new turn of it. A trackpad and a finger go on for a while by themselves, with
// more and more time between the steps.
const wheelPause = 300 * time.Millisecond

// turning is the turn of the wheel that came last.
type turning struct {
	at   time.Time
	over popup // the popup it began in, or nil
}

// goesOn reports whether a step is of a turn that began before a popup opened or
// closed. It was for what was there then.
func (t *turning) goesOn(over popup) bool {
	now := time.Now()
	rest := now.Sub(t.at) < wheelPause && t.over != over
	t.at = now
	if !rest {
		t.over = over
	}
	return rest
}

// wheeled is what the wheel turns: a list or a text, and nothing else. Whatever is
// under the mouse says which of the two it is, a pane by the type of its places and
// a popup by a method of its own, so that neither can be made without saying it.
type wheeled interface {
	// turn is by steps of the wheel, up when by is below 0.
	turn(m *model, by int) tea.Cmd
}

// listWheel is a list with a chosen row, which goes on by so many rows, as with the
// arrow keys. So the wheel does the same whether or not all of the list is in
// sight.
type listWheel func(by int) tea.Cmd

// textWheel is a text, which scrolls by so many rows and does nothing when all of it
// is in sight.
type textWheel func(rows int) tea.Cmd

func (w listWheel) turn(m *model, by int) tea.Cmd {
	m.unask() // it was about the row that was chosen
	return w(by)
}

func (w textWheel) turn(_ *model, by int) tea.Cmd { return w(by * wheelRows) }

// scrolling is a textWheel for what has nothing else to do.
func scrolling(scroll func(rows int)) textWheel {
	return func(rows int) tea.Cmd {
		scroll(rows)
		return nil
	}
}

// panePlace is a place of a pane.
type panePlace interface{ wheel(m *model) wheeled }

// onWheel turns what is under the mouse, whichever pane has the focus, and leaves
// the focus where it is. A popup has the wheel wherever the mouse is.
func (m *model) onWheel(e tea.Mouse) tea.Cmd {
	if m.holdsGap() { // its release was lost, and nothing else may come to tell
		return tea.Batch(m.lostRelease(), m.onWheel(e))
	}
	if m.turning.goesOn(m.over) {
		return nil
	}
	if m.asking.what == askQuit {
		m.unask()
	}
	by, across := 0, 0
	switch e.Button {
	case tea.MouseWheelUp:
		by = -1
	case tea.MouseWheelDown:
		by = 1
	case tea.MouseWheelLeft:
		across = -1
	case tea.MouseWheelRight:
		across = 1
	default:
		return nil
	}
	if e.Mod.Contains(tea.ModShift) && by != 0 {
		across = by
	}
	at := m.screen().places.At(e.X, e.Y)
	if t, ok := at.Target.(diffPlace); ok && across != 0 && m.over == nil {
		pane := m.diff
		if t.sheet != nil {
			pane = t.sheet.diff
		}
		if pane.Sideways(across) {
			return m.scrolled()
		}
	}
	if by == 0 {
		return nil
	}
	if w := m.wheeledAt(at); w != nil {
		return w.turn(m, by)
	}
	return nil
}

// wheeledAt is what the wheel turns at a place of the screen, or nil.
func (m *model) wheeledAt(at draw.Hit) wheeled {
	if m.over != nil {
		p, _ := at.Target.(popupPlace)
		return m.over.wheel(p.target)
	}
	if p, ok := at.Target.(panePlace); ok {
		return p.wheel(m)
	}
	return nil
}

// staysPut reports whether something goes on that is about the lines on the
// screen: a comment that is written, or typed for lines that are still to come, or
// a button of the mouse that is down. The wheel only scrolls then, as another file
// would end it and another line change it.
func (m *model) staysPut() bool {
	return m.writing() || m.drag != nil || m.trip.visit != nil || m.trip.typed || len(m.held) > 0
}

// wheel goes from line to line in a file that is all in sight.
func (diffPlace) wheel(m *model) wheeled {
	if m.inStack() {
		if m.stack.total() <= m.stack.height && !m.staysPut() {
			return listWheel(m.stepStack)
		}
		return textWheel(func(rows int) tea.Cmd { return tea.Batch(m.scrollStack(rows), m.scrolled()) })
	}
	if m.diff.AllInSight() && !m.staysPut() {
		return listWheel(func(by int) tea.Cmd {
			m.diff.Down(by)
			return nil
		})
	}
	return textWheel(func(rows int) tea.Cmd {
		m.diff.Scroll(rows)
		return m.scrolled()
	})
}

func (listPlace) wheel(m *model) wheeled { return m.wheelFiles() }

// wheelFiles is for the list of the files, in its pane or its popup. A file it
// comes to is opened, and the one before not read any further.
func (m *model) wheelFiles() wheeled {
	if m.staysPut() {
		return scrolling(m.list.Scroll)
	}
	return listWheel(func(by int) tea.Cmd {
		was, _ := m.list.Shown()
		m.list.Wheel(by)
		if now, _ := m.list.Shown(); now.Path == was.Path {
			return nil
		}
		return m.follow()
	})
}

func (pullTextPlace) wheel(m *model) wheeled {
	return textWheel(func(rows int) tea.Cmd {
		m.pr.pane.Body().Down(rows)
		return m.scrolled()
	})
}

func (pullInfoPlace) wheel(m *model) wheeled { return scrolling(m.pr.pane.ScrollInfo) }
