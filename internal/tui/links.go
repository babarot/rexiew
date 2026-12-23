package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
)

// copyPicked copies the text that is chosen when the mouse is released. A drag
// that ends in another way copies nothing.
func (m *model) copyPicked() tea.Cmd {
	if m.over != nil {
		return nil
	}
	take := m.diff.Picked
	if m.pr.open {
		take = m.pr.pane.Picked
	}
	s, lost := take()
	switch {
	case lost:
		return m.say(text.Const("not copied: the text has changed, choose it again"))
	case s == "":
		return nil
	}
	m.unask()
	return tea.Batch(tea.SetClipboard(s),
		m.say(text.Concat(text.Const("copied "), plural(len([]rune(s)), text.Const(" char"), text.Const(" chars")))))
}
