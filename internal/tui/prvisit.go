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

// visit is the way from a thread of the pull request to its lines in the file. A
// thread tells the lines by their numbers in the last commit of the pull request,
// and the file can be another one by now.
type visit struct {
	n    int
	path string
	// line is the number to go to as it is, and 0 to go by the texts, or with
	// words to the file alone.
	line int
	// words tell why it is not the very line.
	words text.Line

	// quote is what a comment on the lines begins with, and id what it quotes.
	quote, id string

	// lines are in text was. at are the same in text now, once found is set.
	lines, at comment.Lines
	was, now  string
	found     bool
	finding   bool // the lines are being looked for
}

type (
	tracedMsg struct {
		visit
		err error
	}
	waitOverMsg struct{ n int }
)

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
			cmd := m.goTo(q.ID, true)
			if m.target.id == "" { // it is open, or cannot be
				m.dropTyped()
				return cmd
			}
			m.pr.reopens = true
			return tea.Batch(cmd, m.limitWait())
		}
	}
	if i.Kind != prpane.Thread {
		return m.refuse(noQuoting) // enter does not come here for these
	}
	t, pr := i.Thread, m.pr.ready.PR
	v := visit{path: t.Path.Slash(), id: i.ID, lines: comment.Lines{Start: t.Start, End: t.Line}}
	if v.lines.Start <= 0 || v.lines.Start > v.lines.End {
		v.lines.Start = v.lines.End
	}
	if t.Path == (forge.Path{}) {
		if quote {
			return m.refuse(noQuoting)
		}
		return m.say(text.Const("the file of this comment is not one of this repository"))
	}
	if !t.OnLine() {
		if quote {
			return m.refuse(noQuoting)
		}
		switch {
		case t.Outdated:
			v.words = outdated
		case t.Removed:
			v.words = text.Const("on a removed line" + onlyFile)
		default:
			v.words = text.Const("the comment is on the whole file")
		}
		return m.toFileOf(v)
	}
	if pr.HeadCommit == "" || !pr.HeadHere {
		if quote {
			return m.refuse(text.Const("the PR has commits not fetched here: fetch them to take this comment to the agent"))
		}
		v.line = v.lines.End
		v.words = text.Const("the PR has commits not fetched here: the line may be off")
		return m.toFileOf(v)
	}
	var limit tea.Cmd
	if quote {
		v.quote = m.pr.pane.Quote()
		limit = m.limitWait()
	}
	return tea.Batch(limit, m.trace(v, func(ctx context.Context) (was, now string, err error) {
		old, skip, err := m.pr.from.FileAt(ctx, pr.HeadCommit, v.path)
		if err != nil || skip != git.NotSkipped {
			return "", "", errors.Join(err, skipped(skip))
		}
		c, skip, err := m.tree.ReadFile(v.path)
		return old.Text, c.Text, errors.Join(err, skipped(skip))
	}))
}

var errNoLines = errors.New("it is binary, or too large")

func skipped(s git.Skip) error {
	if s == git.NotSkipped {
		return nil
	}
	return errNoLines
}

// trace looks for the lines of v in the text that read gives. Until that is
// done keys are held, since what is typed can be for the comment.
func (m *model) trace(v visit, read func(context.Context) (was, now string, err error)) tea.Cmd {
	m.pr.visits++
	v.n, v.finding = m.pr.visits, true
	m.pr.visit = &v
	return m.call(func(ctx context.Context) tea.Msg {
		ctx, done := context.WithTimeout(ctx, visitLimit)
		defer done()
		out := tracedMsg{visit: v}
		if out.was, out.now, out.err = read(ctx); out.err == nil {
			out.at, out.found = comment.Trace(out.was, out.now, v.lines)
		}
		return out
	})
}

func (m *model) onTraced(msg tracedMsg) tea.Cmd {
	if m.pr.visit == nil || m.pr.visit.n != msg.n {
		return nil // one went somewhere else
	}
	v := msg.visit
	v.finding = false
	if msg.err != nil {
		m.log.Debug("the lines of a comment are not found", logging.KeyError, msg.err)
		v.found = false
	}
	switch {
	case errors.Is(msg.err, fs.ErrNotExist):
		return m.giveUp(text.Concat(text.Name(v.path), text.Const(" is not there any more")))
	case msg.err != nil:
		v.words = text.Const("the line cannot be told" + onlyFile)
	case !v.found:
		v.words = outdated
	}
	if !m.pr.open { // it is on the screen already, and was written to since
		m.pr.visit = &v
		return nil
	}
	if !v.found && v.quote != "" {
		return m.cannotQuote()
	}
	return m.toFileOf(v)
}

// cannotQuote ends a visit that was to begin a comment.
func (m *model) cannotQuote() tea.Cmd { return m.giveUp(noQuoting) }

// giveUp ends a visit and tells why. When a comment was to open, what is typed
// next is still meant for that.
func (m *model) giveUp(why text.Line) tea.Cmd {
	begins := m.begins()
	m.endVisit()
	if begins {
		return m.refuse(why)
	}
	return m.say(why)
}

// dropTyped has what is typed next dropped, as refuse does, when no comment is
// open and a message told why already.
func (m *model) dropTyped() {
	if !m.writing() && m.message.shown() {
		m.message.drops = true
	}
}

// begins reports that a comment is to open for a thread, and is not open yet.
// All keys are for it.
func (m *model) begins() bool {
	return m.pr.visit != nil && m.pr.visit.quote != "" || m.pr.reopens
}

// endVisit is over with a visit. The keys that were held for a comment go to it
// when it is open, and nowhere when it is not: they are text, and no commands.
func (m *model) endVisit() {
	if m.begins() && !m.writing() {
		m.held = nil
	}
	m.pr.visit, m.pr.reopens = nil, false
}

// limitWait has a comment that is not open in time given up.
func (m *model) limitWait() tea.Cmd {
	m.pr.waits++
	n := m.pr.waits
	return tea.Tick(visitLimit, func(time.Time) tea.Msg { return waitOverMsg{n} })
}

// onWaitOver gives up a comment whose file does not come, as when it cannot be
// read: until then all keys are for it.
func (m *model) onWaitOver(msg waitOverMsg) tea.Cmd {
	if !m.begins() || msg.n != m.pr.waits {
		return nil
	}
	m.target, m.heading = target{}, false
	return m.giveUp(text.Const("the lines of this comment could not be shown in time"))
}

// reopened ends the wait for a comment that is there already, once it is open or
// will not be. Update calls it after every message.
func (m *model) reopened() {
	if m.pr.reopens && m.target.id == "" {
		m.endVisit()
		m.dropTyped()
	}
}

// toFileOf leaves the PR tab for the file of v: in Changes when it is among the
// files that changed and has lines there, and else in Files. arriveVisit goes on
// from there.
func (m *model) toFileOf(v visit) tea.Cmd {
	held := m.held
	m.leavePull()
	m.over, m.inList = nil, false
	to := filesTab
	if f, ok := m.byPath[v.path]; ok && m.state != nil && m.view.Scope != comment.Commits && why(f) == hasLines {
		to = changesTab
	}
	if m.tab == filesTab && to == changesTab {
		if _, gone := m.newer(v.path); gone {
			to = filesTab
		}
	}
	var cmd tea.Cmd
	if m.tab != to {
		cmd = m.switchTab(to, spot{path: v.path})
	} else {
		m.unask()
		m.target, m.heading = target{}, false
		m.landing = spot{path: v.path}
		if !m.loading() {
			cmd = m.land()
			next := m.follow()
			if next == nil && m.current() { // or the next read would still look for it
				m.goLand()
			}
			cmd = tea.Batch(cmd, next)
		}
	}
	m.held = held
	m.pr.visit = &v
	return cmd
}

// arriveVisit goes on to the lines once their file is on the screen. Update calls
// it after every message.
func (m *model) arriveVisit() tea.Cmd {
	v := m.pr.visit
	if v == nil || v.finding || m.pr.open || m.loading() {
		return nil
	}
	if m.over == nil && m.tab == filesTab && m.all.sought.path == v.path { // the list is read once more for it
		return nil
	}
	if m.over != nil || m.chosen.Path != v.path { // land has told that the file is not there
		begins := m.begins()
		m.endVisit()
		if begins {
			m.dropTyped()
		}
		return nil
	}
	if !m.current() {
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
		again := *v
		return m.trace(again, func(context.Context) (string, string, error) { return again.was, now, nil })
	}
	if !v.found {
		if v.line > 0 {
			m.diff.ToLine(v.line)
		}
		return m.giveUp(v.words)
	}
	if v.quote != "" && m.writing() {
		m.held = nil // it is another comment that is open
		m.endVisit()
		return m.say(text.Const("another comment is being written: save or drop it first"))
	}
	m.diff.ToLine(v.at.End)
	if v.quote == "" {
		m.endVisit()
		return nil
	}
	from, to := rowsWith(m.lines.Rows, v.at)
	if from < 0 {
		return m.cannotQuote()
	}
	m.write(m.page.Quote(from, to, v.quote, v.id), from, to)
	m.endVisit()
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
