package tui

import (
	"context"
	"errors"
	"io/fs"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/prpane"
)

// visit is what the way from a thread of the pull request to its lines goes by. A
// thread tells the lines by their numbers in the last commit of the pull request,
// and the file can be another one by now.
type visit struct {
	// words tell why one is not taken to the very lines. The trip has the line to
	// go to instead, or the file alone.
	words text.Line

	// quote is what a comment on the lines begins with, and id what it quotes.
	quote, id string

	// lines are in text was. at are the same in text now, once found is set.
	lines, at comment.Lines
	was, now  string
	found     bool
}

type tracedMsg struct {
	trip int // the one that the lines are for
	visit
	err error
}

const (
	// visitLimit is how long it may take to find the lines, and to open a comment
	// on them. Keys wait for it.
	visitLimit = 10 * time.Second

	onlyFile = ", so only the file is shown"
)

var (
	outdated  = text.Const("outdated: the line has changed since" + onlyFile)
	noQuoting = text.Const("only a comment that is on a line now can be taken to the agent")
)

// visitThread goes to the lines of the chosen thread, and with quote begins a
// comment there that quotes it. One that quotes it already is opened instead.
func (m *model) visitThread(quote bool) tea.Cmd {
	i, ok := m.pr.pane.Chosen()
	if !ok {
		switch {
		case !quote:
			return nil
		case m.pr.next.Status().Loading:
			return m.refuse(text.Const("the pull request is still being read"))
		}
		return m.refuse(noQuoting)
	}
	if quote {
		if q, ok := m.set.Quoting(i.ID); ok {
			cmd := m.toComment(trip{id: q.ID, edit: true, typed: true})
			if !m.trip.typed { // it is open, or cannot be
				m.dropTyped()
				return cmd
			}
			return tea.Batch(cmd, m.limitWait())
		}
	}
	if i.Kind != prpane.Thread {
		return m.refuse(noQuoting) // enter does not come here for these
	}
	th, pr := i.Thread, m.pr.ready.PR
	v := &visit{id: i.ID, lines: comment.Lines{Start: th.Start, End: th.Line}}
	if v.lines.Start <= 0 || v.lines.Start > v.lines.End {
		v.lines.Start = v.lines.End
	}
	t := trip{spot: spot{path: th.Path.Slash()}, visit: v}
	if th.Path == (forge.Path{}) {
		if quote {
			return m.refuse(noQuoting)
		}
		return m.say(text.Const("the file of this comment is not one of this repository"))
	}
	if !th.OnLine() {
		if quote {
			return m.refuse(noQuoting)
		}
		switch {
		case th.Outdated:
			v.words = outdated
		case th.Removed:
			v.words = text.Const("on a removed line" + onlyFile)
		default:
			v.words = text.Const("the comment is on the whole file")
		}
		return m.toFileOf(t)
	}
	if pr.HeadCommit == "" || !pr.HeadHere {
		if quote {
			return m.refuse(text.Const("the PR has commits not fetched here: fetch them to take this comment to the agent"))
		}
		t.line = v.lines.End
		v.words = text.Const("the PR has commits not fetched here: the line may be off")
		return m.toFileOf(t)
	}
	if quote {
		v.quote, t.typed = m.pr.pane.Quote(), true
	}
	find := m.trace(t, func(ctx context.Context) (was, now string, err error) {
		old, skip, err := m.pr.from.FileAt(ctx, pr.HeadCommit, t.path)
		if err != nil || skip != git.NotSkipped {
			return "", "", errors.Join(err, skipped(skip))
		}
		c, skip, err := m.tree.ReadFile(t.path)
		return old.Text, c.Text, errors.Join(err, skipped(skip))
	})
	if !quote {
		return find
	}
	return tea.Batch(find, m.limitWait())
}

var errNoLines = errors.New("it is binary, or too large")

func skipped(s git.Skip) error {
	if s == git.NotSkipped {
		return nil
	}
	return errNoLines
}

// trace looks for the lines of a thread in the text that read gives. Until that
// is done keys are held, since what is typed can be for the comment.
func (m *model) trace(t trip, read func(context.Context) (was, now string, err error)) tea.Cmd {
	t.stage = tracing
	m.begin(t)
	n, v := m.trip.n, *t.visit
	return m.call(func(ctx context.Context) tea.Msg {
		ctx, done := context.WithTimeout(ctx, visitLimit)
		defer done()
		out := tracedMsg{trip: n, visit: v}
		if out.was, out.now, out.err = read(ctx); out.err == nil {
			out.at, out.found = comment.Trace(out.was, out.now, v.lines)
		}
		return out
	})
}

func (m *model) onTraced(msg tracedMsg) tea.Cmd {
	if m.trip.n != msg.trip {
		return nil // one went somewhere else
	}
	t, v := m.trip, &msg.visit
	t.visit = v
	if msg.err != nil {
		m.log.Debug("the lines of a comment are not found", logging.KeyError, msg.err)
		v.found = false
	}
	switch {
	case errors.Is(msg.err, fs.ErrNotExist):
		return m.giveUp(text.Concat(text.Name(t.path), text.Const(" is not there any more")))
	case msg.err != nil:
		v.words = text.Const("the line cannot be told" + onlyFile)
	case !v.found:
		v.words = outdated
	}
	if !m.pr.open { // it is on the screen already, and was written to since
		t.stage = arriving
		m.trip = t
		return nil
	}
	if !v.found && t.typed {
		return m.giveUp(noQuoting)
	}
	return m.toFileOf(t)
}

// dropTyped has what is typed next dropped, as refuse does, when no comment is
// open and a message told why already.
func (m *model) dropTyped() {
	if !m.writing() && m.message.shown() && !m.message.news {
		m.message.drops = true
	}
}

// limitWait gives up a comment that is not open in time, as when its file cannot
// be read: until then all keys are for it.
func (m *model) limitWait() tea.Cmd {
	return m.limit.after(visitLimit, func() tea.Cmd {
		return m.giveUp(text.Const("the lines of this comment could not be shown in time"))
	})
}

// leaveThread is for the user doing something else on the way to a thread. The
// file still comes on the screen when that has begun, but nothing more.
func (m *model) leaveThread() {
	t := m.trip
	if t.visit == nil && !t.typed {
		return
	}
	m.end()
	if t.stage == landing || t.looksFor() {
		m.begin(trip{stage: t.stage, spot: spot{path: t.path}, from: t.from})
	}
}

// toFileOf leaves the PR tab for the file of a thread: in Changes when it is
// among the files that changed and has lines there, and else in Files.
// arriveVisit goes on from there.
func (m *model) toFileOf(t trip) tea.Cmd {
	m.leavePull()
	m.closePopup()
	m.inList = false
	t.stage = landing
	to := filesTab
	if f, ok := m.byPath[t.path]; ok && m.state != nil && m.view.Scope != comment.Commits && why(f) == hasLines {
		to = changesTab
	}
	if m.tab == filesTab && to == changesTab {
		if _, gone := m.newer(t.path); gone {
			to = filesTab
		}
	}
	if m.tab != to {
		return m.switchTab(to, t)
	}
	m.unask()
	return m.goNear(t)
}

// arriveVisit goes on to the lines once their file is on the screen. Update calls
// it after every message.
func (m *model) arriveVisit() tea.Cmd {
	t, v := m.trip, m.trip.visit
	if v == nil || t.stage == tracing || m.pr.open || m.loading() {
		return nil
	}
	if m.over == nil && t.looksFor() { // the list is read once more for it
		return nil
	}
	if m.over != nil || m.chosen.Path != t.path { // land has told that the file is not there
		m.cancel()
		return nil
	}
	if !m.current(m.sheet) {
		return nil
	}
	if _, ok := m.diff.Cursor(); !ok {
		if v.words != (text.Line{}) {
			return m.giveUp(v.words)
		}
		return m.giveUp(text.Const("the file has no lines to show here"))
	}
	if v.found && v.now != m.shown.New.Text {
		// It was written to since, or what is on the screen is from before that.
		now := m.shown.New.Text
		return m.trace(t, func(context.Context) (string, string, error) { return v.was, now, nil })
	}
	if !v.found {
		if t.line > 0 {
			m.diff.ToLine(t.line)
		}
		return m.giveUp(v.words)
	}
	if t.typed && m.writing() {
		m.held = nil // it is another comment that is open
		m.end()
		return m.say(text.Const("another comment is being written: save or drop it first"))
	}
	m.intoLines()
	m.diff.ToLine(v.at.End)
	if !t.typed {
		m.end()
		return nil
	}
	from, to := rowsWith(m.lines.Rows, v.at)
	if from < 0 {
		return m.giveUp(noQuoting)
	}
	m.write(m.page.Quote(from, to, v.quote, v.id), from, to)
	m.end()
	return nil
}

// rowsWith are the first and the last row of lines of the new version, or -1.
func rowsWith(rows []diff.Row, l comment.Lines) (from, to int) {
	from, to = -1, -1
	for i, r := range rows {
		if r.New == l.Start {
			from = i
		}
		if r.New == l.End {
			to = i
		}
	}
	if from < 0 || to < from {
		return -1, -1
	}
	return from, to
}
