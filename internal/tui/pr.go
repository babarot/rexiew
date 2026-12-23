package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/prpane"
)

// PullRequests reads the pull request of the branch that is checked out. It
// writes nothing to a forge, and every method can block.
type PullRequests interface {
	// Changed waits until the pull request can be another one, or have other
	// commits, as after a commit, a push or going to another branch. The first call
	// returns at once. Its error is for the end of ctx only.
	Changed(ctx context.Context) error
	Place(ctx context.Context) (forge.Place, error)
	Read(ctx context.Context, p forge.Place) (*forge.PR, error)
	// FileAt is a file as it is in a commit the repository has.
	FileAt(ctx context.Context, commit, path string) (git.Content, git.Skip, error)
}

// Browser opens an address where the user can see it.
type Browser interface {
	Open(ctx context.Context, url forge.Link) error
}

// pulls is the PR tab. It covers the tab below it, which stays as it is and goes
// on being read: model.tab is still that one, so that going from it over the PR
// to the other takes the line along.
type pulls struct {
	from    PullRequests
	browser Browser
	color   prpane.Colorer

	// next decides when to read, and knows what came of it.
	next    forge.Follower
	stop    context.CancelFunc // ends the reading that goes on
	reading int                // its number
	ended   chan struct{}      // closed when the last one is over, and nil before the first
	// ready is what the pane has, or nil.
	ready *prpane.Ready
	pane  *prpane.Pane
	// blank tells why there is no pull request to show.
	blank *diffpane.Pane

	open   bool // the tab is on the screen
	opened bool // it was, at some time
	inList bool // the list has the focus

	ticks    int  // the number of the last wait for the time to read again
	spin     int  // steps of the spinner, 0 while it is not shown yet
	spinning bool // it is waited for
	asked    bool // by the user, who is told what came of it

	visit *visit
	// reopens tells that the target is a comment that quotes a thread already.
	reopens bool
	waits   int // the number of the last wait for one
	visits  int
}

type (
	refsMsg   struct{}
	placedMsg struct {
		job int
		at  forge.Place
		err error
	}
	pulledMsg struct {
		job   int
		ready *prpane.Ready
		err   error
	}
	pullTickMsg struct{ n int }
	pullSpinMsg struct{}
	browsedMsg  struct {
		what text.Line
		err  error
	}
)

// pull is the pull request that was read last, or nil.
func (m *model) pull() *forge.PR {
	if m.pr.ready == nil {
		return nil
	}
	return m.pr.ready.PR
}

// nextRefs waits for the branch to be another one.
func (m *model) nextRefs() tea.Cmd {
	return m.jobs.run(func() tea.Msg {
		if err := m.pr.from.Changed(m.jobs.ctx); err != nil { // the program has ended
			return nil
		}
		return refsMsg{}
	})
}

func (m *model) onRefs() tea.Cmd {
	return tea.Batch(m.follows(m.pr.next.Refs()), m.nextRefs())
}

// follows does what the follower asks for, and has it told the time once that is
// done. It is called after everything the follower was told.
func (m *model) follows(s forge.Step) tea.Cmd {
	var cmds []tea.Cmd
	if s.Stop {
		m.endPull()
	}
	if job := s.Place; job != 0 {
		cmds = append(cmds, m.call(func(ctx context.Context) tea.Msg {
			at, err := m.pr.from.Place(ctx)
			return placedMsg{job, at, err}
		}))
	}
	if job := s.Read; job != 0 {
		m.endPull()
		ctx, stop := context.WithCancel(m.jobs.ctx)
		m.pr.stop, m.pr.reading = stop, job
		before, last, ended := m.pr.ready, m.pr.ended, make(chan struct{})
		m.pr.ended = ended
		cmds = append(cmds, m.jobs.run(func() tea.Msg {
			defer close(ended)
			if last != nil { // it was stopped, and its program may take a moment to end
				<-last
			}
			pr, err := m.pr.from.Read(ctx, s.At)
			var ready *prpane.Ready
			if err == nil {
				ready, err = prpane.Prepare(ctx, pr, before, m.pr.color)
			}
			if ctx.Err() != nil { // nobody waits for it any more
				return nil
			}
			return pulledMsg{job, ready, err}
		}))
	}
	return tea.Batch(append(cmds, m.tickPull(), m.showPull())...)
}

func (m *model) endPull() {
	if m.pr.stop != nil {
		m.pr.stop()
		m.pr.stop = nil
	}
}

func (m *model) onPlaced(msg placedMsg) tea.Cmd {
	was := m.pr.next.Status()
	s := m.pr.next.Placed(time.Now(), msg.job, msg.at, msg.err)
	if msg.err != nil {
		m.log.Debug("no place for a pull request", logging.KeyError, msg.err)
	}
	over := s.Read == 0 && s.Place == 0 && (m.pr.stop == nil || s.Stop)
	return tea.Batch(m.follows(s), m.tellPull(was, over))
}

func (m *model) onPulled(msg pulledMsg) tea.Cmd {
	was := m.pr.next.Status()
	var pr *forge.PR
	if msg.ready != nil {
		pr = msg.ready.PR
	}
	s := m.pr.next.Got(time.Now(), msg.job, pr, msg.err)
	if pr != nil && m.pr.next.Status().PR == pr {
		m.pr.ready = msg.ready
		m.pr.pane.Set(msg.ready)
	}
	if msg.err != nil {
		m.log.Warn("the pull request is not read", logging.KeyError, msg.err)
	}
	if msg.job == m.pr.reading && s.Read == 0 {
		m.endPull()
	}
	return tea.Batch(m.follows(s), m.tellPull(was, s.Read == 0))
}

// tickPull has the pull request read again when it is time to, for as long as it
// is on the screen.
func (m *model) tickPull() tea.Cmd {
	m.pr.ticks++ // the wait before is for nothing now
	s, next := m.pr.next.Tick(time.Now(), m.pr.open)
	if s != (forge.Step{}) {
		return m.follows(s)
	}
	if next.IsZero() {
		return nil
	}
	n := m.pr.ticks
	return tea.Tick(time.Until(next), func(time.Time) tea.Msg { return pullTickMsg{n} })
}

func (m *model) onPullTick(msg pullTickMsg) tea.Cmd {
	if msg.n != m.pr.ticks {
		return nil
	}
	return m.tickPull()
}

// showPull has the panes show what is known now.
func (m *model) showPull() tea.Cmd {
	st := m.pr.next.Status()
	if st.PR == nil && m.pr.ready != nil {
		m.pr.ready = nil
		m.pr.pane.Set(nil)
	}
	var trouble text.Line
	if st.PR != nil && st.Err != nil {
		trouble = pullTrouble(st.Err)
	}
	m.pr.pane.SetTrouble(trouble)
	var cmd tea.Cmd
	switch {
	case !st.Loading || !m.pr.open:
		m.pr.spin = 0
	case !m.pr.spinning:
		m.pr.spinning = true
		cmd = tea.Tick(patience, func(time.Time) tea.Msg { return pullSpinMsg{} })
	}
	if n, ok := m.pullNote(); ok {
		m.pr.blank.Show(diffpane.Content{Note: n}, diffpane.Place{})
	}
	return cmd
}

func (m *model) onPullSpin() tea.Cmd {
	m.pr.spinning = false
	if !m.pr.open || !m.pr.next.Status().Loading {
		return nil
	}
	m.pr.spin++
	m.pr.spinning = true
	_ = m.showPull()
	return tea.Tick(spinnerGap, func(time.Time) tea.Msg { return pullSpinMsg{} })
}

// tellPull says that the pull request was read again when the user asked for
// that, and why it could not be the first time it fails.
func (m *model) tellPull(was forge.Status, over bool) tea.Cmd {
	st := m.pr.next.Status()
	asked := m.pr.asked
	if over {
		m.pr.asked = false
	}
	switch {
	case !m.pr.open || !over:
	case st.PR != nil && st.Err != nil && (asked || was.Err == nil):
		return m.say(text.Concat(text.Const("refresh failed: "), pullTrouble(st.Err)))
	case st.PR != nil && asked:
		return m.say(text.Const("read the PR again"))
	}
	return nil
}

// pullTrouble is why the pull request on the screen may be out of date.
func pullTrouble(err error) text.Line {
	p, ok := errors.AsType[*forge.ProgramError](err)
	switch {
	case errors.Is(err, forge.ErrNoBranch):
		return text.Const("no branch is checked out, and this is the PR of the one before")
	case ok && p.Fix != (text.Line{}):
		return text.Concat(text.Const("run "), p.Fix, text.Const(" in a shell"))
	}
	return text.Clean(err.Error()).Line()
}

// pullBehind reports that the pull request on the screen may not be what it is
// now.
func (m *model) pullBehind() bool {
	st := m.pr.next.Status()
	return st.PR != nil && st.Err != nil
}

// pullNote is why there is no pull request to show, and false when there is one.
func (m *model) pullNote() (diffpane.Note, bool) {
	const spinner = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
	st := m.pr.next.Status()
	none, isNone := errors.AsType[*forge.NoPRError](st.Err)
	program, isProgram := errors.AsType[*forge.ProgramError](st.Err)
	switch {
	case st.PR != nil:
		return diffpane.Note{}, false
	case st.Loading && m.pr.spin == 0:
		return diffpane.Note{}, true
	case st.Loading:
		steps := []rune(spinner)
		mark := text.Code(string(steps[(m.pr.spin-1)%len(steps)]))
		return diffpane.Note{Head: text.Concat(mark, text.Const(" Loading the pull request…")), Tone: diffpane.Quiet}, true
	case isNone:
		n := diffpane.Note{Head: text.Const("No pull request for this branch")}
		if len(none.Repositories) > 0 {
			in := text.Const("Looked in ")
			for i, r := range none.Repositories {
				if i > 0 {
					in = text.Concat(in, text.Const(" and "))
				}
				in = text.Concat(in, r)
			}
			n.Why = []text.Line{text.Concat(in, text.Const("."))}
		}
		return n, true
	case errors.Is(st.Err, forge.ErrNoPR):
		return diffpane.Note{Head: text.Const("No pull request for this branch")}, true
	case errors.Is(st.Err, forge.ErrNoForge):
		return diffpane.Note{Head: text.Const("The PR tab needs a GitHub, GitLab or Azure DevOps remote")}, true
	case errors.Is(st.Err, forge.ErrNoBranch):
		return diffpane.Note{Head: text.Const("No branch is checked out"),
			Why: []text.Line{text.Const("A pull request is of a branch.")}}, true
	case errors.Is(st.Err, forge.ErrTooMany):
		return diffpane.Note{Head: text.Const("Too many pull requests to find the one of this branch"),
			Why: []text.Line{text.Const("They are from branches of the same name. There may be one of this branch.")}}, true
	case isProgram:
		n := diffpane.Note{Head: text.Concat(text.Const("The PR tab needs "), text.Clean(program.Program).Line())}
		if program.Fix == (text.Line{}) {
			n.Why = []text.Line{text.Const("It is not installed.")}
		} else {
			n.Why = []text.Line{text.Concat(text.Const("Run "), program.Fix, text.Const(" in a shell."))}
		}
		return n, true
	}
	return diffpane.Note{Head: text.Const("Could not read the pull request"), Tone: diffpane.Bad,
		Why: []text.Line{text.Clean(st.Err.Error()).Line(), text.Const("rexiew keeps trying by itself.")}}, true
}

// openPull shows the PR tab, as it was left.
func (m *model) openPull() tea.Cmd {
	if m.pr.open {
		return nil
	}
	m.unask()
	m.target, m.heading, m.pr.visit, m.pr.reopens = target{}, false, nil, false
	m.held = nil
	m.closeBar() // it is about the file, which is not in sight
	if !m.pr.opened {
		m.pr.opened, m.pr.inList = true, true
	}
	m.pr.open = true
	return tea.Batch(m.tickPull(), m.showPull())
}

// leavePull shows the tab below again.
func (m *model) leavePull() {
	m.pr.open = false
	m.pr.asked = false
	m.pr.ticks++
	m.pr.spin = 0
}

// browse opens an address in the browser of the user.
func (m *model) browse(url forge.Link, what text.Line) tea.Cmd {
	if url == (forge.Link{}) {
		return m.say(text.Concat(text.Const("no address is known of "), what))
	}
	return m.call(func(ctx context.Context) tea.Msg { return browsedMsg{what, m.pr.browser.Open(ctx, url)} })
}

func (m *model) onBrowsed(msg browsedMsg) tea.Cmd {
	if msg.err != nil {
		m.log.Warn("cannot open the browser", logging.KeyError, msg.err)
		return m.say(text.Concat(text.Const("could not open the browser: "), text.Clean(msg.err.Error()).Line()))
	}
	return m.say(text.Concat(text.Const("opened "), msg.what, text.Const(" in the browser")))
}

// browsePull opens the pull request itself, or tells why there is none.
func (m *model) browsePull() tea.Cmd {
	st := m.pr.next.Status()
	switch {
	case st.PR != nil:
		return m.browse(st.PR.URL, text.Const("the PR"))
	case st.Loading:
		return m.say(text.Const("the pull request is still being read"))
	}
	n, _ := m.pullNote()
	return m.say(text.Concat(text.Const("no PR to open: "), n.Head))
}

// quotes tells the pane which of the comments are quoted by one of the user.
func (m *model) quotes() {
	ids := map[string]bool{}
	for _, i := range m.set.List(nil) {
		if i.Quote != "" {
			ids[i.Quote] = true
		}
	}
	m.pr.pane.SetQuoted(ids)
}
