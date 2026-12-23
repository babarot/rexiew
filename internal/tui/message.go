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
	text text.Line
	over timer
	// drops is set while keys that are text do nothing, see refuse.
	drops bool
	// news tells that it is about a release of rexiew, which gives way to
	// anything else.
	news bool
}

func (m *message) shown() bool { return m.text.String() != "" }

// say shows t until its time is over, a key is pressed or it is clicked.
func (m *model) say(t text.Line) tea.Cmd { return m.sayFor(t, messageTime) }

func (m *model) sayFor(t text.Line, d time.Duration) tea.Cmd {
	m.message.text, m.message.news = t, false
	return m.message.over.after(d, func() tea.Cmd {
		m.hush()
		return nil
	})
}

// hush takes the message away.
func (m *model) hush() { m.message.text, m.message.drops, m.message.news = text.Line{}, false, false }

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
