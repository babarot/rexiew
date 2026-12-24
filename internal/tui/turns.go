package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/lastturn"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/turn"
)

// Turns tells of the last turn of the agents.
type Turns interface {
	// Next waits until the last turn is not as it last told. Its error is for
	// the end of ctx only.
	Next(ctx context.Context) (lastturn.Update, error)
}

// turns is what is known of the last turn. The view of it that is on the screen
// can be of the turn before.
type turns struct {
	from  Turns
	last  lastturn.Update
	heard bool // last was told, or never will be
	// earlier are the turns after which there may have been others that rexiew
	// did not see, by their snapshot. A view of one can stay on the screen when
	// last is another one already.
	earlier map[string]lastturn.Update
}

type turnMsg struct{ lastturn.Update }

func (m *model) nextTurn() tea.Cmd {
	if m.turns.from == nil {
		return nil
	}
	return m.call(func(ctx context.Context) tea.Msg {
		u, err := m.turns.from.Next(ctx)
		if err != nil { // the program has ended
			return nil
		}
		return turnMsg{u}
	})
}

func (m *model) onTurn(msg turnMsg) tea.Cmd {
	m.turns.last, m.turns.heard = msg.Update, true
	if !msg.Earlier {
		delete(m.turns.earlier, msg.Tree)
	} else {
		if m.turns.earlier == nil {
			m.turns.earlier = map[string]lastturn.Update{}
		}
		m.turns.earlier[msg.Tree] = msg.Update
	}
	return tea.Batch(m.followTurn(), m.nextTurn())
}

// lastTurn is the view of the last turn. It has no snapshot when there is no
// turn whose start is known.
func (m *model) lastTurn() comment.View {
	return comment.View{Scope: comment.LastTurn, From: m.turns.last.Tree}
}

// noTurn reports that the last turn was chosen and there is nothing to compare
// with, which note tells the reason of.
func (m *model) noTurn() bool {
	return m.view.Scope == comment.LastTurn && m.view.From == "" && m.turns.heard
}

// followTurn goes over to the last turn as it is now. Files that are on the
// screen are not taken from under the user, who may be reading them or writing
// a comment: they stay the changes since the turn before began, and newTurn
// tells of the other one.
func (m *model) followTurn() tea.Cmd {
	if m.view.Scope != comment.LastTurn {
		return nil
	}
	if m.view == m.lastTurn() {
		m.noteTurn()
		return nil
	}
	if m.tab == changesTab && m.state != nil && len(m.byPath) > 0 {
		return nil
	}
	return m.look(m.lastTurn())
}

// newTurn reports that what is on the screen is not the last turn any more.
func (m *model) newTurn() bool {
	return m.tab == changesTab && m.view.Scope == comment.LastTurn && m.view.From != "" && m.view != m.lastTurn()
}

// earlierTurn reports that what is on the screen has more in it than the last
// turn: what changed while rexiew could not see who did it.
func (m *model) earlierTurn() bool {
	_, ok := m.turns.earlier[m.view.From]
	return ok && m.view.From != "" && m.tab == changesTab && m.view.Scope == comment.LastTurn
}

// earlierRow tells that, in the longest words there is room for.
func (m *model) earlierRow() draw.Line {
	seen := m.turns.earlier[m.view.From]
	began := seen.Began.Local()
	day, short := text.Line{}, text.Line{}
	if !seen.Began.IsZero() {
		short = text.Clean(began.Format("15:04")).Line()
		day = short
		if time.Since(began) > 12*time.Hour {
			short = text.Clean(began.Format("Jan 2")).Line()
			day = text.Concat(short, text.Const(" "), day)
		}
		day = text.Concat(text.Const(" ("), day, text.Const(")"))
		short = text.Concat(text.Const(" ("), short, text.Const(")"))
	}
	var words text.Line
	for _, words = range []text.Line{
		text.Concat(text.Const("All since an earlier turn began"), day, text.Const(", with what changed while rexiew could not see it")),
		text.Concat(text.Const("Since earlier turn"), short, text.Const(", some of it unseen")),
	} {
		if m.pen.Width(words)+3 < m.width {
			break
		}
	}
	ink := m.strip()
	l, _ := m.pen.Labels(m.stripLabel(text.Const(" ● "), ink.Modified, false, ""), m.stripLabel(words, ink.Modified, false, ""))
	return m.pen.Fit(l, m.width, ink.Ground)
}

// noteTurn tells anew why there is no turn, which can be for another reason now.
func (m *model) noteTurn() {
	if m.noTurn() {
		m.onChanges(func() {
			m.list.SetFiles(nil)
			if m.tab == changesTab {
				m.showNote()
			}
		})
	}
}

// turnNote is why there is no last turn to show.
func (m *model) turnNote() diffpane.Note {
	next := text.Const("What the agent changes in its next turn shows here.")
	switch t := m.turns.last; {
	case m.turns.from == nil:
		return diffpane.Note{Head: text.Const("The last turn is not known here"),
			Why: []text.Line{text.Clean(m.out.why.Error()).Line(), text.Const("Rex tells when an agent begins and ends.")}}
	case t.Known == turn.Missed:
		return diffpane.Note{Head: text.Const("The last turn started before rexiew could see it"), Why: []text.Line{next}}
	case t.Err != nil:
		return diffpane.Note{Head: text.Const("Cannot follow the agents"), Tone: diffpane.Bad,
			Why: []text.Line{text.Clean(t.Err.Error()).Line(), text.Const("rexiew keeps trying by itself.")}}
	case t.Here == lastturn.Nobody:
		return diffpane.Note{Head: text.Const("No agent works here")}
	}
	return diffpane.Note{Head: text.Const("Waiting for the first turn"), Why: []text.Line{next}}
}
