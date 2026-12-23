package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/text"
)

// copyLimit is how long the changes may take to be read for a copy. After it
// those on the screen do: a copy is the way out when something else fails.
const copyLimit = 10 * time.Second

type copiedMsg struct {
	text text.Prose
	n    int
	// asWritten is as that of sent.
	asWritten int
}

// copyComments copies what an agent would be sent. The comments stay, since a
// terminal does not tell whether a copy got anywhere.
func (m *model) copyComments() tea.Cmd {
	switch {
	case !m.loaded:
		return m.say(text.Const("the comments are still being read"))
	case m.set.Len() == 0:
		return m.say(text.Const("no comments yet"))
	case m.out.copying:
		return nil
	}
	m.out.copying = true
	set, state, view := m.set.Copy(), m.state, m.view
	review := send.Review{Prefix: m.settings.Agent.ReviewPrefix, Worktree: m.out.root}
	return m.call(func(ctx context.Context) tea.Msg {
		items := set.List(nil)
		read, done := context.WithTimeout(ctx, copyLimit)
		n, err := m.readNow(read, items)
		done()
		if err != nil {
			var files []comment.File
			if state != nil {
				files = commentedAll(state.Files)
			}
			n = []comment.Now{now(view, files, items, m.tree)}
		}
		places, err := comment.Follow(ctx, items, n...)
		if err != nil { // the program has ended
			return nil
		}
		set.Move(places)
		review.Items, review.Now = set.List(nil), n
		t, err := review.Text(ctx)
		if err != nil {
			return nil
		}
		return copiedMsg{t, len(review.Items), len(comment.Untold(items, n...))}
	})
}

func (m *model) onCopied(msg copiedMsg) tea.Cmd {
	m.out.copying = false
	return tea.Batch(tea.SetClipboard(msg.text.String()),
		m.say(text.Concat(text.Const("copied "), m.count(msg.n), text.Const(" · still unsent"), asWritten(msg.asWritten))))
}

// copySent copies what was sent once more, for another agent.
func (m *model) copySent(s send.Sent) tea.Cmd {
	return tea.Batch(tea.SetClipboard(s.Text.String()),
		m.say(text.Concat(text.Const("copied the review sent at "), clock(s.At), text.Const(" again"))))
}

func clock(t time.Time) text.Line { return text.Clean(t.Local().Format("15:04")).Line() }
