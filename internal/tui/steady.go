package tui

import tea "charm.land/bubbletea/v2"

// steady keeps the last picture of a scope on the screen while the next one is
// read. Most are read in no time, and an empty screen in between would only
// flash. It is the whole picture that stays, with the name of its scope, so no
// line is ever below the name of another. Keys and presses are for the next
// scope all the same: only what is drawn waits.
type steady struct {
	timer         // for how long at most, however often the scope is changed
	on    bool    // the last picture is to stay
	last  picture // what was drawn last
}

// keepPicture has the picture stay until the scope that is looked at now can be
// drawn, for as long as patience.
func (m *model) keepPicture() tea.Cmd {
	if len(m.steady.last.lines) == 0 { // nothing was drawn yet
		return nil
	}
	m.steady.on = true
	if m.steady.runs {
		return nil
	}
	return m.steady.after(patience, func() tea.Cmd {
		m.steady.on = false
		return nil
	})
}

// endSteady ends it once there is something to draw: a file, or why there is none.
func (m *model) endSteady() {
	if m.steady.on && !m.loading() && m.chosen.Path == m.shown.Path {
		m.steady.on = false
		m.steady.stop()
	}
}

// drawn is the picture for the terminal.
func (m *model) drawn() picture {
	if !m.steady.on {
		m.steady.last = m.screen()
	}
	return m.steady.last
}
