package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// mouseOnText drags over the text of the large pane, with something else on the
// way half of the time.
func (s *simulation) mouseOnText() string {
	s.t.Helper()
	m := s.m
	l := m.layout()
	in := m.inside(l.diff, l.narrow)
	if in.w < 1 || in.h < 1 {
		return "no room to drag"
	}
	at := func() (x, y int) { return in.x + s.rnd.IntN(in.w), in.y + s.rnd.IntN(in.h+4) - 2 }
	x, y := at()
	what := fmt.Sprintf("drag from %d,%d", x, y)
	copied, narrow, popup := len(s.copied), m.narrow(), m.over != nil
	s.asked = true // it can be a press on the key that quits
	s.take(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	busy := m.out.copying // the comments, by a press on its key
	for range 1 + s.rnd.IntN(3) {
		x, y = at()
		what += fmt.Sprintf(" to %d,%d", x, y)
		s.take(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
		switch s.rnd.IntN(10) {
		case 0:
			what += ", " + s.change()
		case 1:
			what += ", " + s.pull()
		case 2:
			s.pass(time.Duration(s.rnd.IntN(300)) * time.Millisecond)
		case 3:
			what += " with the wheel"
			s.take(tea.MouseWheelMsg{X: x, Y: y, Button: []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelRight}[s.rnd.IntN(2)]})
		}
	}
	busy = busy || m.out.copying
	s.take(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	s.down = false
	s.settle()
	for _, c := range s.copied[copied:] {
		if busy {
			break
		}
		if narrow || popup {
			s.t.Fatalf("%s copied %q, narrow %v", what, c, narrow)
		}
		if c == "" || strings.ContainsFunc(c, func(r rune) bool { return r != '\n' && r != '\t' && unicode.IsControl(r) }) {
			s.t.Fatalf("%s copied %q", what, c)
		}
	}
	return what
}
