package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/prpane"
)

// linkedAt is where the link goes that is at a place of the screen.
func linkedAt(h draw.Hit) string {
	switch t := h.Target.(type) {
	case diffPlace:
		return diffpane.Linked(draw.Hit{Target: t.target})
	case pullTextPlace:
		return prpane.Linked(draw.Hit{Target: t.target})
	}
	return ""
}

// mouseOnText drags over the text of the large pane, with something else on the
// way half of the time, or presses a link there.
func (s *simulation) mouseOnText() string {
	s.t.Helper()
	m := s.m
	l := m.layout()
	in := m.inside(l.diff, l.narrow)
	if in.w < 1 || in.h < 1 {
		return "no room to drag"
	}
	for _, p := range m.screen().places {
		if linkedAt(draw.Hit{Target: p.Target}) != "" && s.rnd.IntN(3) > 0 {
			return s.pressLinks(p.X, p.Y)
		}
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
		if c != "" && c == config.Fragment(m.settings.unsaved()) {
			continue // the settings that could not be saved, by a press on that key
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

// pressLinks presses a link once or more. One press never opens it, nor does a
// double click, and none opens one that hides whose it is.
func (s *simulation) pressLinks(x, y int) string {
	s.t.Helper()
	opened := func() int {
		s.hub.mu.Lock()
		defer s.hub.mu.Unlock()
		return len(s.hub.opened)
	}
	s.settle()
	before := opened()
	s.m.asking = question{}
	link := linkedAt(s.m.screen().places.At(x, y))
	s.click(x, y)
	if n := opened(); link != "" && n != before {
		s.t.Fatalf("one press opened %q", link)
	}
	if asks := s.m.asking; asks.what == askOpen {
		if host, _ := forge.ParseLink(asks.id).Parts(); s.m.width > 60 && !s.m.message.shown() {
			s.want(host)
		}
		if linkedAt(s.m.screen().places.At(x, y)) == link {
			slow := s.rnd.IntN(3) > 0
			if slow {
				time.Sleep(doublePress)
			}
			s.click(x, y)
			if n := opened() - before; n != 0 && !slow || n != 1 && slow {
				s.t.Fatalf("two presses opened %d links, slow %v", n, slow)
			}
		}
	}
	for _, o := range s.hub.opened[before:] {
		if strings.Contains(o, "evil") {
			s.t.Fatalf("%q was opened", o)
		}
	}
	return fmt.Sprintf("press %q at %d,%d", link, x, y)
}
