package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// messageTime is how long a message is on the line of keys.
const messageTime = 5 * time.Second

// message is what the screen has to say, in place of the keys.
type message struct {
	id   int // the last one given
	text text.Line
	// drops is set while keys that are text do nothing, see refuse.
	drops bool
}

type messageOverMsg struct{ id int }

func (m message) shown() bool { return m.text.String() != "" }

// say shows t until its time is over, a key is pressed or it is clicked.
func (m *model) say(t text.Line) tea.Cmd {
	m.message = message{m.message.id + 1, t, m.message.drops}
	id := m.message.id
	return tea.Tick(messageTime, func(time.Time) tea.Msg { return messageOverMsg{id} })
}

// hush takes the message away.
func (m *model) hush() { m.message.text, m.message.drops = text.Line{}, false }

// refuse tells why there is nothing to write in, though a key asked for it.
// What is typed next was meant for it, and is dropped for as long as the message
// is there: else it would send the comments or quit.
func (m *model) refuse(why text.Line) tea.Cmd {
	cmd := m.say(why)
	m.message.drops = true
	return cmd
}

// dropped reports whether a key is one that refuse drops. The message stays for
// longer then. A key that is no text ends it, and so does one that asks again:
// it opens what the rest is for, or is refused once more.
func (m *model) dropped(name string) (tea.Cmd, bool) {
	if !m.message.drops || !m.message.shown() || m.writing() || m.typesInto() != nil {
		return nil, false
	}
	a, _ := m.lookup(name)
	if _, ok := typed(name); !ok || a == keymap.Comment {
		m.message.drops = false
		return nil, false
	}
	return m.say(m.message.text), true
}
