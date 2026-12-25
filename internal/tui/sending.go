package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// outgoing is what is known of the agents, and of the send that goes on. There
// is one at a time.
type outgoing struct {
	agents Agents
	why    error // why agents is nil
	// beside is the ID of the agent rexiew was opened beside, and root the top
	// folder of the worktree.
	beside, root string

	// choice is who gets the comments, as of the last answer. heard tells that
	// there was one, and unsure that there can be agents it lacks.
	choice        send.Choice
	heard, unsure bool

	// asking tells that a send waits for the agents, and asked is the number
	// of the last question. An answer to an earlier one is dropped.
	asking bool
	asked  int
	// since is what model.touched was when the send was asked for.
	since int
	// by are the settings of when the send was asked for, by which it goes to
	// its end.
	by config.Agent
	// running tells that the comments are on their way.
	running bool
	to      send.Agent // who they are on their way to
	slow    timer
	// over has what came of a send. It is not in a message, since nobody takes
	// those in once the program ends.
	over chan sent
	// pasting is set while the agent is given the text, beside the event loop.
	pasting atomic.Bool
	// leaving is to quit once the send is over.
	leaving bool
	// noEnter has the send that goes on press no enter any more. It is nil until
	// the first one.
	noEnter context.CancelFunc

	last    string // the ID of the agent last sent to
	history send.History
	copying bool
}

func (o *outgoing) busy() bool { return o.asking || o.running }

// sent is what came of a send.
type sent struct {
	to   send.Agent
	done send.Done
	err  error
	// asWritten is how many comments went out as they were written, as what
	// their scopes compare could not be read.
	asWritten int
}

type (
	askedMsg struct {
		n int
		AgentsUpdate
	}
	sentMsg    struct{}
	focusedMsg struct{ err error }
)

const (
	// askLimit is how long the agents may take to be known. One pane that does
	// not answer takes ten seconds of it, and the others are told of then.
	askLimit = 15 * time.Second
	// pasteLimit is for all of a paste. Each step of it has a limit of its own,
	// so this one is only for a terminal that is slow all the time.
	pasteLimit = time.Minute
	// lastPaste is how much longer a paste may take once the program is to
	// end: half of a text in the input of an agent is worse than a short wait.
	lastPaste = 10 * time.Second
	// lastSend is how long a send can keep the end waiting: after the paste the
	// program that pastes may have to be killed, or the file be written.
	lastSend = lastPaste + 5*time.Second
	// focusLimit is how long it may take to go to the agent.
	focusLimit = 5 * time.Second
)

// startSend sends the comments, to the agent that is chosen by itself or, with
// pick, to one from the list. Whatever is written stays as it is.
func (m *model) startSend(pick bool) tea.Cmd {
	switch {
	case !m.loaded || m.loading():
		return m.say(text.Const("not sent: the changes are still being read"))
	case m.out.busy():
		return m.say(text.Const("a send runs"))
	case m.set.Len() == 0:
		return m.say(text.Const("no comments yet"))
	case m.out.agents == nil:
		return m.say(m.orCopy(text.Clean(m.out.why.Error()).Line()))
	case pick:
		m.openAgents()
		return m.askAgents()
	}
	m.out.asking, m.out.since, m.out.by = true, m.touched, m.settings.Agent
	return tea.Batch(m.askAgents(), m.tellWhenSlow())
}

// askAgents asks for the agents as they are now: what is on the screen can be
// some time old.
func (m *model) askAgents() tea.Cmd {
	m.out.asked++
	n := m.out.asked
	return m.call(func(ctx context.Context) tea.Msg {
		ctx, done := context.WithTimeoutCause(ctx, askLimit, errors.New("rex did not answer"))
		defer done()
		agents, err := m.out.agents.List(ctx)
		return askedMsg{n, AgentsUpdate{agents, err}}
	})
}

// tellWhenSlow says that a send goes on when it is not over soon.
func (m *model) tellWhenSlow() tea.Cmd {
	return m.out.slow.after(patience, func() tea.Cmd {
		if !m.out.busy() || m.message.shown() {
			return nil
		}
		return m.say(text.Concat(text.Const("sending "), m.count(m.set.Len()), text.Const("…")))
	})
}

func (m *model) count(n int) text.Line {
	return plural(n, text.Const(" comment"), text.Const(" comments"))
}

func (m *model) onAsked(msg askedMsg) tea.Cmd {
	if msg.n != m.out.asked {
		return nil
	}
	c := m.choose(msg.AgentsUpdate)
	if msg.Err != nil {
		m.log.Warn("cannot ask for all agents", logging.KeyError, msg.Err)
	}
	p, listed := m.over.(*agentsPopup)
	if !listed && !m.out.asking {
		return nil
	}
	m.out.asking = false
	switch {
	case len(c.Options) == 0:
		m.out.leaving = false
		if listed {
			m.closePopup()
		}
		if msg.Err != nil {
			return m.say(m.orCopy(text.Concat(text.Const("cannot ask for the agents: "), text.Clean(msg.Err.Error()).Line())))
		}
		return m.say(m.orCopy(text.Const("no agent in this session")))
	case listed:
		p.take(c, msg.Err != nil)
		return nil
	case c.One && c.To.State == send.Blocked:
		m.out.leaving = false
		return m.say(m.orCopy(promptWords(c.To)))
	case c.One:
		return m.deliver(c.To)
	}
	m.out.leaving = false
	if m.over != nil || m.writing() || len(m.held) > 0 || m.touched != m.out.since {
		// The user went on, and the list would take what is typed for something
		// else.
		return m.say(text.Concat(text.Const("not sent: "), m.keyFor(keymap.SendTo, text.Const("pick an agent"))))
	}
	m.openAgents().take(c, msg.Err != nil)
	return nil
}

// keyFor is what a key does, in words, with the key when there is one.
func (m *model) keyFor(a keymap.Action, does text.Line) text.Line {
	k := m.settings.Keys.Hint(a, keymap.InDiff)
	if k == "" {
		return does
	}
	return text.Concat(text.Const("press "), text.Clean(k).Line(), text.Const(" to "), does)
}

// orCopy is why the comments were not sent, with the other way there is. The
// cause comes first, as a narrow screen may not have room for all.
func (m *model) orCopy(why text.Line) text.Line {
	if m.settings.Keys.Hint(keymap.Copy, keymap.InDiff) == "" {
		return why
	}
	return text.Concat(why, text.Const(", "), m.keyFor(keymap.Copy, text.Const("copy")))
}

func promptWords(a send.Agent) text.Line {
	return text.Concat(text.Const("answer "), a.Name(), text.Const("'s prompt first"))
}

// deliver begins a send. The copy of the comments is made here, once the one
// before is taken in. m.out.by is set by then.
func (m *model) deliver(to send.Agent) tea.Cmd {
	m.out.running, m.out.to = true, to
	unread := 0
	mayEnter, noEnter := context.WithCancel(m.jobs.ctx)
	m.out.noEnter = noEnter
	j := send.Job{
		Store: m.store, Record: m.sent.store, Comments: m.set.Copy(), To: to, Clock: time.Now,
		Prefix: m.out.by.ReviewPrefix, Worktree: m.out.root,
		Now: func(ctx context.Context, items []comment.Item) ([]comment.Now, error) {
			nows, err := m.readNow(ctx, items)
			unread = len(comment.Untold(items, nows...))
			return nows, err
		},
		Paste: func(ctx context.Context, t text.Prose) error {
			return m.paste(ctx, func(ctx context.Context) error { return m.out.agents.Paste(ctx, to, t) })
		},
	}
	if m.out.by.SubmitAfterSend {
		var submit func(context.Context) send.Submitted
		j.Paste = func(ctx context.Context, t text.Prose) error {
			return m.paste(ctx, func(ctx context.Context) (err error) {
				submit, err = m.out.agents.PasteToSubmit(ctx, to, t)
				return err
			})
		}
		j.Submit = func(context.Context) send.Submitted { return submit(mayEnter) }
	}
	return tea.Batch(m.tellWhenSlow(), m.jobs.run(func() tea.Msg {
		defer noEnter()
		done, err := send.Run(m.jobs.ctx, j)
		m.out.over <- sent{to, done, err, unread}
		return sentMsg{}
	}))
}

// paste runs do, which gives the text to an agent. The end of the program does not begin one,
// and leaves one that goes on some time.
func (m *model) paste(ctx context.Context, do func(context.Context) error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	m.out.pasting.Store(true)
	defer m.out.pasting.Store(false)
	on, stop := context.WithTimeout(context.WithoutCancel(ctx), pasteLimit)
	defer stop()
	defer context.AfterFunc(ctx, func() {
		select {
		case <-time.After(lastPaste):
			stop()
		case <-on.Done():
		}
	})()
	return do(on)
}

// onSent takes in what came of a send.
func (m *model) onSent() tea.Cmd {
	s := <-m.out.over
	m.out.running = false
	leaving := m.out.leaving
	m.out.leaving = false
	var cmds []tea.Cmd
	for _, r := range s.done.Results {
		cmds = append(cmds, m.takeComments(r))
	}
	m.takeSent(s)
	cmds = append(cmds, m.takeRecords(s.done.Recorded))
	if s.done.Unrecorded != nil {
		m.addRecords(s.done.Records)
		cmds = append(cmds, m.saveSent())
	}
	cmds = append(cmds, m.saveComments())
	if s.err != nil {
		m.log.Warn("not sent", logging.KeyError, s.err)
		return tea.Batch(append(cmds, m.say(m.notSent(s.to, s.err)))...)
	}
	m.log.Info("sent", logging.KeyComments, len(s.done.Comments))
	words := m.sentWords(s)
	if s.done.Left != nil {
		m.log.Warn("the comments that were sent are still in the file", logging.KeyError, s.done.Left)
		m.told = s.done.Left.Error() // the next save tells no more than this
		words = text.Concat(words, text.Const(", but they are still in the file: "), text.Clean(s.done.Left.Error()).Line())
	}
	if err := s.done.Unrecorded; err != nil {
		m.log.Warn("the comments that were sent are not kept yet", logging.KeyError, err)
		m.sent.told = err.Error()
		words = text.Concat(words, text.Const(" · "), sentUnsaved, text.Clean(err.Error()).Line())
	}
	cmds = append(cmds, m.say(words))
	if m.writing() {
		// What is typed is for the comment, and enter would send the agent on
		// its way.
		return tea.Batch(cmds...)
	}
	switch {
	case m.out.by.FocusAfterSend:
		m.out.leaving = leaving
		cmds = append(cmds, m.focus(s.to))
	case leaving:
		cmds = append(cmds, tea.Quit)
	}
	return tea.Batch(cmds...)
}

// sentWords tells of a send that went well, and whether the agent began.
func (m *model) sentWords(s sent) text.Line {
	name, did := s.to.Name(), s.done.Submitted
	words := text.Concat(text.Const("sent "), m.count(len(s.done.Comments)))
	if did.State != "" {
		words = text.Concat(words, asWritten(s.asWritten), text.Const(" · "), name)
		switch did.State {
		case send.Blocked:
			return text.Concat(words, text.Const(" asks something"))
		case send.Finished:
			return text.Concat(words, text.Const(" has taken it"))
		}
		return text.Concat(words, text.Const(" is working"))
	}
	words = text.Concat(words, text.Const(" to "), name, asWritten(s.asWritten))
	if did.Err == nil {
		return words
	}
	m.log.Info("not submitted", logging.KeyError, did.Err)
	return text.Concat(words, text.Const(" · "), notSubmitted(did.Err))
}

// notSubmitted is what is left to the user, and why. What to do comes first,
// as a narrow screen may not have room for all.
func notSubmitted(err error) text.Line {
	const press = "press enter there: "
	switch {
	case errors.Is(err, ErrNotKnown):
		return text.Const("look there whether it began: enter was pressed")
	case errors.Is(err, ErrAgentGone):
		return text.Const("it closed then")
	case errors.Is(err, ErrAtPrompt):
		return text.Const("answer its prompt first, then press enter there")
	case errors.Is(err, ErrPress):
		return text.Const("look there whether enter was pressed: Rex did not tell")
	case errors.Is(err, ErrNotBegun):
		return text.Const(press + "the review is still in its input")
	case errors.Is(err, ErrHadText):
		return text.Const(press + "its input had text before")
	case errors.Is(err, ErrBusy):
		return text.Const(press + "it was not at rest")
	case errors.Is(err, ErrLong):
		return text.Const(press + "the review is long")
	case errors.Is(err, ErrNotTaken):
		return text.Const(press + "its input does not show just the review")
	case errors.Is(err, ErrInput):
		return text.Const(press + "its input could not be read")
	}
	return text.Const("press enter there")
}

// takeSent has the comments that were sent out of the set, and notes the send.
// The Results come before it.
func (m *model) takeSent(s sent) {
	m.set.DeleteUnchanged(s.done.Comments)
	if s.done.Sent != nil {
		m.out.history.Add(*s.done.Sent)
		m.out.last = s.to.ID
	}
}

func (m *model) focus(a send.Agent) tea.Cmd {
	return m.call(func(ctx context.Context) tea.Msg {
		ctx, done := context.WithTimeout(ctx, focusLimit)
		defer done()
		return focusedMsg{m.out.agents.Focus(ctx, a)}
	})
}

func (m *model) onFocused(msg focusedMsg) tea.Cmd {
	if msg.err != nil {
		m.log.Warn("cannot go to the agent", logging.KeyError, msg.err)
	}
	if m.out.leaving {
		m.out.leaving = false
		return tea.Quit
	}
	if msg.err != nil && m.message.shown() && !m.message.news {
		return m.say(text.Concat(m.message.text, text.Const(" · its pane could not be focused")))
	}
	return nil
}

// notSent tells why a send failed.
func (m *model) notSent(to send.Agent, err error) text.Line {
	name := to.Name()
	partly, isPartly := errors.AsType[*PartlyError](err)
	known := errors.Is(err, ErrAgentGone) || errors.Is(err, ErrAtPrompt) || errors.Is(err, ErrTakesNoPaste)
	switch {
	case isPartly && partly.Arrived > 0 && !errors.Is(err, ErrAgentGone):
		return partlyWords(name, partly)
	case isPartly && partly.Arrived == 0 && !known:
		return text.Concat(text.Const("look at the input of "), name, text.Const(" before sending again: the review may be there"))
	case errors.Is(err, comment.ErrSending):
		return text.Const("a send runs")
	case errors.Is(err, comment.ErrNewer):
		return m.orCopy(text.Const("restart rexiew to send"))
	case errors.Is(err, send.ErrNothing):
		return text.Const("no comments left: another rexiew sent or deleted them")
	case errors.Is(err, send.ErrTooLarge):
		return m.orCopy(text.Concat(text.Const("the review is over "), text.Int(send.MaxBytes>>10), text.Const(" KB")))
	case errors.Is(err, ErrAtPrompt):
		return m.orCopy(promptWords(to))
	case errors.Is(err, ErrAgentGone):
		return m.orCopy(text.Concat(name, text.Const(" closed")))
	case errors.Is(err, ErrTakesNoPaste):
		return m.orCopy(text.Concat(name, text.Const(" takes no paste now")))
	}
	return m.orCopy(text.Concat(text.Const("not sent: "), text.Clean(err.Error()).Line()))
}

func partlyWords(name text.Line, e *PartlyError) text.Line {
	return text.Concat(text.Const("only "), text.Int(e.Arrived), text.Const(" of "), text.Int(e.Parts),
		text.Const(" parts reached "), name, text.Const(", clear its input"))
}

// quit ends the program, after the send that goes on: whoever sends and quits
// means both. Asked again, it waits only for a paste that has begun.
func (m *model) quit() tea.Cmd {
	if !m.out.busy() || m.out.leaving {
		return tea.Quit
	}
	m.out.leaving = true
	if m.out.noEnter != nil {
		m.out.noEnter() // nobody would see here what came of it
	}
	return m.say(text.Concat(text.Const("a send runs: rexiew quits after it · quit again to wait at most "),
		seconds(lastSend)))
}

func seconds(d time.Duration) text.Line {
	return text.Concat(text.Int(int(d.Seconds())), text.Const(" seconds"))
}

// waitLast waits until nothing runs any more. When that is a paste and takes a
// while, it tells so on out: the screen is gone by then, and a terminal that
// does nothing looks stuck.
func (m *model) waitLast(out io.Writer) {
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		m.jobs.stop()
	}()
	select {
	case <-stopped:
		return
	case <-time.After(patience):
	}
	m.mu.Lock()
	to := m.out.to
	m.mu.Unlock()
	if m.out.pasting.Load() {
		// Nobody may read the terminal any more, and a write can wait for that.
		written := make(chan struct{})
		defer func() {
			select {
			case <-written:
			case <-time.After(patience):
			}
		}()
		go func() {
			defer close(written)
			_, _ = fmt.Fprintf(out, "rexiew: %s is still getting the review; ending after that, in %s at most\n", to.Name(), seconds(lastSend))
		}()
	}
	<-stopped
}

// takeLast takes in a send that ended when nobody did so any more. The error
// tells of a text that is in the input of an agent in part.
func (m *model) takeLast() (took bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case s := <-m.out.over:
		for _, r := range s.done.Results {
			m.set.Take(r)
		}
		m.takeSent(s)
		m.sent.set.Take(s.done.Recorded)
		if s.done.Unrecorded != nil { // keepAll tries once more
			for _, c := range s.done.Records {
				m.sent.set.Add(c)
			}
		}
		if s.err != nil {
			m.log.Warn("not sent before the end", logging.KeyError, s.err)
		}
		if p, ok := errors.AsType[*PartlyError](s.err); ok && !errors.Is(p, ErrAgentGone) {
			err = fmt.Errorf("the send was cut off: look at the input of %s, which can have a part of the review", s.to.Name())
		}
		return true, err
	default:
		return false, nil
	}
}
