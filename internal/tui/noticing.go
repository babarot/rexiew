package tui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
)

// noticeTime is how long a reply, or what is said of it, has to be on the screen
// for the user to have noticed it. That it was said is not enough: something else
// can be said in the same moment, and between two presses of d that are meant for
// other comments a message is there for a blink. The comment would go, and its
// reply with it, unseen.
const noticeTime = time.Second

// unnoticed are the comments with a reply that the user did not notice. They are
// not dismissed. A reply is noticed once it was told of, or open, for noticeTime.
//
// There is no timer. The model looks before each message it takes in, as only a
// message can change the screen, and notes after it what is there from then on.
type unnoticed struct {
	ids map[string]bool

	// said is what the message on the screen is about: these comments, and
	// whether it tells that they were kept. number is that of its wait, which no
	// other message has, not even one with the same words.
	said struct {
		ids    []string
		kept   bool
		number int
		since  time.Time // zero while it does not count
	}
	// open is the comment whose last reply is on the screen, and empty for none.
	open struct {
		id    string
		since time.Time
	}
}

func (u *unnoticed) has(id string) bool { return u.ids[id] }

// add is for a comment that got a reply. What was on the screen until now was not
// about that one.
func (u *unnoticed) add(id string) {
	if u.ids == nil {
		u.ids = map[string]bool{}
	}
	u.ids[id] = true
	u.said.ids = slices.DeleteFunc(slices.Clone(u.said.ids), func(s string) bool { return s == id })
	if u.open.id == id {
		u.open.id = ""
	}
}

// sayOf is say for what is about the replies to these comments.
func (m *model) sayOf(words text.Line, ids []string, kept bool) tea.Cmd {
	cmd := m.say(words)
	said := &m.sent.unnoticed.said
	said.ids, said.kept, said.number, said.since = ids, kept, m.message.over.n, time.Time{}
	return cmd
}

// saying reports whether the message on the screen is that of sayOf.
func (m *model) saying() bool {
	return m.message.shown() && m.message.over.n == m.sent.unnoticed.said.number
}

// tellKept tells that comments were not dismissed, together with those that the
// same is being told of.
func (m *model) tellKept(ids []string) tea.Cmd {
	if said := m.sent.unnoticed.said; said.kept && m.saying() {
		ids = slices.Concat(said.ids, slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(said.ids, id) }))
	}
	words := text.Const("kept the comment: a reply came in meanwhile")
	if len(ids) > 1 {
		words = text.Concat(text.Const("kept "), m.count(len(ids)), text.Const(": replies came in meanwhile"))
	}
	return m.sayOf(words, ids, true)
}

// noticed takes note of what was on the screen for long enough by now.
func (m *model) noticed() {
	u := &m.sent.unnoticed
	long := func(since time.Time) bool { return !since.IsZero() && time.Since(since) >= noticeTime }
	if m.saying() && long(u.said.since) {
		for _, id := range u.said.ids {
			delete(u.ids, id)
		}
	}
	if u.open.id != "" && long(u.open.since) {
		delete(u.ids, u.open.id)
	}
}

// notices begins the time of what is on the screen now. There is none while an
// editor is being opened, as it takes the terminal and no message comes until it
// has ended, nor while keys are held: they were pressed before what comes now.
func (m *model) notices() {
	u := &m.sent.unnoticed
	unseen := m.opening || len(m.held) > 0
	switch {
	case unseen || !m.saying():
		u.said.since = time.Time{}
	case u.said.since.IsZero():
		u.said.since = time.Now()
	}
	id := ""
	if !unseen {
		id = m.openReply()
	}
	if id != u.open.id {
		u.open.id, u.open.since = id, time.Now()
	}
}

// openReply is the comment whose last reply the user can read now. What comes in
// while a question waits for its answer is not what one looks at.
func (m *model) openReply() string {
	if m.writing() || m.asking != (question{}) {
		return ""
	}
	if p, ok := m.over.(*commentsPopup); ok {
		return p.openReply()
	}
	if m.over != nil || m.pr.open {
		return ""
	}
	return m.diff.OpenReply()
}
