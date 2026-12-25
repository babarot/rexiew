package tui

import (
	"context"
	"errors"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// Agents are the coding agents in the session of the terminal. Every method
// can block.
type Agents interface {
	// Next waits until the agents are not as it last told. Its error is for the
	// end of ctx only.
	Next(ctx context.Context) (AgentsUpdate, error)
	// List asks for all of them anew. With an error there can be more than it
	// gives.
	List(ctx context.Context) ([]send.Agent, error)
	// Paste puts t into the input of an agent, after another look at it. Its
	// errors wrap those below, and have none of the text.
	Paste(ctx context.Context, to send.Agent, t text.Prose) error
	// PasteToSubmit is Paste, and gives what to call once to have enter pressed
	// after it. That presses it only when it does no harm, and tells what came
	// of it, with the errors below; once its ctx ends it presses nothing.
	PasteToSubmit(ctx context.Context, to send.Agent, t text.Prose) (submit func(context.Context) send.Submitted, err error)
	// Focus moves the keyboard to the pane of an agent.
	Focus(ctx context.Context, to send.Agent) error
}

// AgentsUpdate is the agents as they are now. Err is why there can be others.
type AgentsUpdate struct {
	Agents []send.Agent
	Err    error
}

// What keeps an agent from getting a text.
var (
	ErrAgentGone    = errors.New("the agent is closed")
	ErrAtPrompt     = errors.New("the agent is at a prompt")
	ErrTakesNoPaste = errors.New("the agent takes no paste now")
)

// Why enter was not pressed after a paste, beside the first two above.
var (
	ErrInput    = errors.New("the input of the agent cannot be read")
	ErrHadText  = errors.New("there was text in the input")
	ErrBusy     = errors.New("the agent is not at rest")
	ErrLong     = errors.New("too long to press enter after it")
	ErrNotTaken = errors.New("the text is not seen in the input")
	// ErrNotBegun is for an agent that has the text in its input after enter,
	// ErrNotKnown for one that may have begun, and ErrPress for an enter that
	// may not have been pressed.
	ErrNotBegun = errors.New("the agent did not begin")
	ErrNotKnown = errors.New("the agent may not have begun")
	ErrPress    = errors.New("enter may not be pressed")
)

// PartlyError is the error of a paste that failed on its way. Arrived of Parts
// are in the input of the agent for certain. The next one can be there too,
// unless Err wraps one of the errors above.
type PartlyError struct {
	Arrived, Parts int
	Err            error
}

func (e *PartlyError) Error() string {
	return fmt.Sprintf("%d of %d parts pasted: %v", e.Arrived, e.Parts, e.Err)
}

func (e *PartlyError) Unwrap() error { return e.Err }

type agentsMsg struct{ AgentsUpdate }

// nextAgents waits for the agents to change.
func (m *model) nextAgents() tea.Cmd {
	if m.out.agents == nil {
		return nil
	}
	return m.call(func(ctx context.Context) tea.Msg {
		u, err := m.out.agents.Next(ctx)
		if err != nil { // the program has ended
			return nil
		}
		return agentsMsg{u}
	})
}

func (m *model) onAgents(msg agentsMsg) tea.Cmd {
	m.out.heard, m.out.unsure = true, msg.Err != nil
	m.out.choice = m.choose(msg.AgentsUpdate)
	return m.nextAgents()
}

// choose finds who gets the comments. When there can be agents that are not
// known, one is not taken for being the only one.
func (m *model) choose(u AgentsUpdate) send.Choice {
	c := send.Choose(u.Agents, m.out.beside, m.out.root)
	if u.Err != nil && c.One && c.To.ID != m.out.beside {
		c.To, c.One = send.Agent{}, false
	}
	return c
}

// noAgent reports that there is nobody to send to, as far as is known.
func (m *model) noAgent() bool {
	return m.out.agents == nil || m.out.heard && !m.out.unsure && len(m.out.choice.Options) == 0
}

// leastTarget is the fewest columns that tell an agent.
const leastTarget = 8

// sendTarget is the right end of the header, in at most room columns: the name of
// the program unless it is to be without the brand, and who gets the comments as
// long as that is known and fits.
func (m *model) sendTarget(room int, brand bool) (draw.Line, draw.Places) {
	ink := m.theme.Plain
	var alone, labels []draw.Label
	if brand {
		alone = []draw.Label{m.label(text.Const("rexiew "), ink.Heading, true, "")}
		labels = []draw.Label{m.label(text.Const("rexiew"), ink.Heading, true, ""), m.label(text.Const(" // "), ink.Faint, false, "")}
	}
	if m.out.agents == nil || !m.out.heard {
		return m.pen.Labels(alone...)
	}
	words := m.out.choice.Words()
	if m.out.unsure && len(m.out.choice.Options) == 0 {
		words = text.Const("not known")
	}
	used, _ := m.pen.Labels(labels...)
	room -= used.Width() + 1
	before := m.sendWords(false)
	if all := m.pen.Width(words); m.pen.Width(before)+all > room {
		// They are short where that leaves all of the name in sight.
		if short := m.sendWords(true); m.pen.Width(short)+all <= room {
			before = short
		}
	}
	labels = append(labels, m.label(before, ink.Faint, false, keymap.SendTo))
	room -= m.pen.Width(before)
	if room < leastTarget {
		return m.pen.Labels(alone...)
	}
	labels = append(labels, m.label(m.cut(words, room), ink.Text, false, keymap.SendTo), m.label(text.Const(" "), nil, false, ""))
	return m.pen.Labels(labels...)
}

// sendWords come before who gets the comments, short where there is little room.
// They tell whether the agent is to begin at once.
func (m *model) sendWords(short bool) text.Line {
	switch enter := m.settings.Agent.SubmitAfterSend; {
	case enter && short:
		return text.Const("enter → ")
	case enter:
		return text.Const("send + enter → ")
	case short:
		return text.Const("→ ")
	}
	return text.Const("send → ")
}
