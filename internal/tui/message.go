package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
)

// messageTime is how long a message is on the line of keys.
const messageTime = 5 * time.Second

// message is what the screen has to say, in place of the keys.
type message struct {
	id   int // the last one given
	text text.Line
}

type messageOverMsg struct{ id int }

func (m message) shown() bool { return m.text.String() != "" }

// say shows t until its time is over, a key is pressed or it is clicked.
func (m *model) say(t text.Line) tea.Cmd {
	m.message = message{m.message.id + 1, t}
	id := m.message.id
	return tea.Tick(messageTime, func(time.Time) tea.Msg { return messageOverMsg{id} })
}

// hush takes the message away.
func (m *model) hush() { m.message.text = text.Line{} }
