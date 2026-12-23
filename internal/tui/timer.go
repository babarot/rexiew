package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
)

// timer does one thing a while later. To start it again or to stop it drops
// what was still to come, so nobody has to look whether a time that is over is
// that of the last wait. It is not to be copied: a wait knows it by its address.
type timer struct {
	n    int // the number of the last wait
	runs bool
}

// timeUpMsg is the end of a wait.
type timeUpMsg struct {
	of *timer
	n  int
	do func() tea.Cmd
}

// after has do called once d is over.
func (t *timer) after(d time.Duration, do func() tea.Cmd) tea.Cmd {
	t.n++
	t.runs = true
	n := t.n
	return tea.Tick(d, func(time.Time) tea.Msg { return timeUpMsg{t, n, do} })
}

func (t *timer) stop() {
	t.n++
	t.runs = false
}

func onTimeUp(msg timeUpMsg) tea.Cmd {
	if msg.n != msg.of.n {
		return nil
	}
	msg.of.stop()
	return msg.do()
}

const (
	// patience is how long nothing is said about something that takes time.
	// Most of it is over sooner, and would only flicker.
	patience   = 200 * time.Millisecond
	spinnerGap = 100 * time.Millisecond
)

// spinner turns while something takes long.
type spinner struct {
	timer
	step int // 0 while it is not shown yet
}

// turn goes on by a step after d, and then for as long as goes says so. show
// draws it.
func (s *spinner) turn(d time.Duration, goes func() bool, show func()) tea.Cmd {
	return s.after(d, func() tea.Cmd {
		if !goes() {
			return nil
		}
		s.step++
		show()
		return s.turn(spinnerGap, goes, show)
	})
}

func (s *spinner) mark() text.Line {
	steps := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
	return text.Code(string(steps[(s.step-1)%len(steps)]))
}
