package tui

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/theme"
)

const (
	commitsWidth = 88 // columns of the list of commits, with its frame
	// authorMost is how wide the names of the authors can get.
	authorMost = 16
	ageWidth   = 3
)

// commitsPopup is the list of commits to look at, one or several next to each
// other.
type commitsPopup struct {
	pickList
	m       *model
	known   bool // the answer is there
	err     error
	history git.History
	branch  string // empty when none is checked out
	base    string
	// end is the end of a range that stays, and ranged that there is one. The
	// other end is the row chosen.
	end    int
	ranged bool

	width int
	now   time.Time
}

type historyMsg struct {
	p       *commitsPopup
	history git.History
	branch  string
	err     error
}

// openCommits opens the list, and asks for the commits. When they come it can
// be closed: then they are for nobody.
func (m *model) openCommits() tea.Cmd {
	p := &commitsPopup{m: m, base: m.base, now: time.Now()}
	p.tapped = -1
	m.over = p
	return m.call(func(ctx context.Context) tea.Msg {
		h, err := m.refs.History(ctx, p.base)
		if err != nil {
			return historyMsg{p: p, err: err}
		}
		branch, err := m.refs.CurrentBranch(ctx)
		return historyMsg{p, h, branch, err}
	})
}

func (m *model) onHistory(msg historyMsg) {
	if msg.err != nil {
		m.log.Warn("cannot list the commits", logging.KeyError, msg.err)
	}
	p := msg.p
	if m.over != popup(p) {
		return
	}
	p.known, p.err, p.history, p.branch = true, msg.err, msg.history, msg.branch
	at := 0
	if to, from, ok := p.find(m.picked); ok {
		// It opens as it was left.
		at, p.end, p.ranged = from, to, from != to
	}
	p.set(len(p.history.Commits), at)
}

// find is where the newest and the oldest commit of v are in the list.
func (p *commitsPopup) find(v comment.View) (to, from int, ok bool) {
	index := func(id string) int {
		return slices.IndexFunc(p.history.Commits, func(c git.Commit) bool { return c.ID == id })
	}
	to, from = index(v.To), index(v.From)
	return to, from, v.Scope == comment.Commits && to >= 0 && from >= to
}

// chosen are the rows that enter opens.
func (p *commitsPopup) chosen() (to, from int) {
	if !p.ranged {
		return p.at, p.at
	}
	return min(p.at, p.end), max(p.at, p.end)
}

func (p *commitsPopup) picks() *pickList { return &p.pickList }

func (p *commitsPopup) keys() keymap.Place { return keymap.InCommits }

func (p *commitsPopup) hints() []hint {
	h := func(a keymap.Action, what text.Line) hint { return p.m.hint(a, p.keys(), what) }
	if p.n == 0 {
		return []hint{h(keymap.Escape, text.Const("close"))}
	}
	open, moves := text.Const("open"), hint{key: text.Clean(p.m.moveKeys(keymap.Up, keymap.Down, p.keys())).Line(), what: text.Const("move")}
	mark, leave := text.Const("range"), text.Const("close")
	if p.ranged {
		to, from := p.chosen()
		open = text.Concat(text.Const("open "), text.Int(from-to+1))
		mark, leave = text.Const("clear"), text.Const("clear")
		k := p.m.settings.Keys
		if a, b := k.Hint(keymap.Down, p.keys()), k.Hint(keymap.Up, p.keys()); a != "" && b != "" {
			moves = hint{key: text.Clean(a + "/" + b).Line(), what: text.Const("stretch")}
		}
	}
	if moves.key == (text.Line{}) {
		moves = hint{}
	}
	switch {
	case p.m.narrow(): // nothing on the rows does what the key for a range does
		return []hint{h(keymap.Select, mark), h(keymap.Escape, leave)}
	case p.ranged:
		return []hint{h(keymap.Enter, open), moves, h(keymap.Select, mark), h(keymap.Escape, leave)}
	}
	return []hint{h(keymap.Enter, open), h(keymap.Select, mark), moves, h(keymap.Escape, leave)}
}

func (p *commitsPopup) do(a keymap.Action) tea.Cmd {
	p.tapped = -1
	switch a {
	case keymap.Escape:
		if p.ranged {
			p.ranged = false
			return nil
		}
		p.m.over = nil
	case keymap.Quit, keymap.CommitPick:
		p.m.over = nil
	case keymap.Select:
		if p.n > 0 {
			p.ranged, p.end = !p.ranged, p.at
		}
	case keymap.Enter:
		return p.open()
	default:
		move(p, a)
	}
	return nil
}

func (p *commitsPopup) open() tea.Cmd {
	if p.n == 0 {
		return nil
	}
	to, from := p.chosen()
	p.m.over = nil
	return p.m.useCommits(p.history.Commits[from], p.history.Commits[to], from-to+1)
}

func (p *commitsPopup) press(h draw.Hit) (tea.Cmd, bool) {
	t, ok := h.Target.(pickTarget)
	if !ok || t.n >= p.n {
		p.tapped = -1
		return nil, false
	}
	if p.tap(t.n) {
		return p.open(), false
	}
	return p.m.waitTap(p.taps), false
}

func (p *commitsPopup) place(rows int) area {
	return p.m.quarter(rows, commitsWidth, max(p.n, 1))
}

func (p *commitsPopup) arrange(w, h int) {
	p.width = max(w, 0)
	p.size(h)
}

// title tells what the list is of. One that does not begin where the branch does
// says so, as a merge or the work of others can be in it.
func (p *commitsPopup) title() text.Line {
	count := text.Int(p.n)
	if p.history.More {
		count = text.Concat(count, text.Const("+"))
	}
	count = text.Concat(text.Const(" ("), count, text.Const(")"))
	out := text.Const("commits")
	switch {
	case !p.known || p.n == 0:
		return out
	case p.m.narrow():
		return text.Concat(out, count)
	case !p.history.Since:
		out = text.Const("the last commits")
	}
	if p.branch != "" {
		out = text.Concat(out, text.Const(" on "), text.Name(p.branch))
	}
	if p.history.Since {
		out = text.Concat(out, text.Const(" since "), text.Name(p.base))
	}
	return text.Concat(p.m.cut(out, p.width-2-p.m.pen.Width(count)), count)
}

func (p *commitsPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	var lines []draw.Line
	switch {
	case !p.known:
		lines = append(lines, p.m.faintRow(text.Const("reading the commits…")))
	case p.err != nil:
		lines = append(lines, p.m.faintRow(text.Concat(text.Const("could not list the commits: "), text.Clean(p.err.Error()).Line())))
	case p.n == 0:
		lines = append(lines, p.m.faintRow(text.Const("no commits yet")))
	}
	authors, written := p.authors(), p.written()
	rows, places := p.m.viewPicks(&p.pickList, p.width, 0, func(n int) draw.Line { return p.row(n, authors, written[n]) })
	return p.m.popupTitle(p.title()), append(lines, rows...), places
}

// authors is the width of the names in sight. A narrow screen has no room for
// them.
func (p *commitsPopup) authors() int {
	w := 0
	if p.m.narrow() {
		return 0
	}
	for n := p.top; n < min(p.top+p.rows(), p.n); n++ {
		w = max(w, p.m.pen.Width(text.Clean(p.history.Commits[n].Author).Line()))
	}
	return min(w, authorMost)
}

// written is how many comments that were not sent yet are about each commit.
func (p *commitsPopup) written() []int {
	out := make([]int, p.n)
	for _, i := range p.m.set.List(nil) {
		if to, from, ok := p.find(i.Code.View); ok {
			for n := to; n <= from; n++ {
				out[n]++
			}
		}
	}
	return out
}

// row is a commit. Its subject is what gives way when there is no room for all.
func (p *commitsPopup) row(n, authors, written int) draw.Line {
	c, on, mark, warm := p.history.Commits[n], p.m.theme.Plain, text.Const(" "), false
	if to, from := p.chosen(); p.ranged && to <= n && n <= from {
		on, _ = p.m.theme.Line(theme.LineRange, false)
		mark, warm = text.Const("▎"), true
	}
	if n == p.at {
		on, mark = p.m.theme.Selected, text.Const("▎")
	}
	run := func(t text.Line, s draw.Style) draw.Run { s.Ground = on.Ground; return draw.Run{Text: t, Style: s} }
	edge := draw.Style{Ink: p.m.theme.Plain.Frame, Bold: true}
	if warm {
		edge.Ink = p.m.theme.Range
	}
	head := p.m.pen.Line(run(mark, edge), run(text.Concat(text.Const(" "), short(c.ID), text.Const("  ")), draw.Style{Ink: on.Faint}))

	var trail []draw.Run
	add := func(t text.Line, s draw.Style) {
		sep := text.Const(" · ")
		if len(trail) == 0 {
			sep = text.Const("  ")
		}
		trail = append(trail, run(sep, draw.Style{Ink: on.Faint}), run(t, s))
	}
	if to, from, ok := p.find(p.m.view); ok && to <= n && n <= from {
		add(text.Const("in use"), draw.Style{Ink: on.Comment, Bold: true})
	}
	if written > 0 {
		add(text.Concat(text.Const("●"), text.Int(written)), draw.Style{Ink: on.Comment, Bold: true})
	}
	if c.Merge {
		add(text.Const("merge"), draw.Style{Ink: on.Faint})
	}
	if pr := p.m.pull(); pr != nil && c.ID == pr.HeadCommit {
		add(text.Const("pr"), draw.Style{Ink: on.Name})
	}
	after := p.m.pen.Line(trail...)

	pad := func(t text.Line, w int) text.Line { return text.Const(" ").Repeat(w - p.m.pen.Width(t)) }
	when := draw.Age(c.Time, p.now)
	right := text.Concat(text.Const("  "), pad(when, ageWidth), when, text.Const(" "))
	if authors > 0 {
		who := p.m.cut(text.Clean(c.Author).Line(), authors)
		right = text.Concat(text.Const("  "), who, pad(who, authors), right)
	}
	end := p.m.pen.Line(run(right, draw.Style{Ink: on.Faint}))

	room := max(p.width-2, 0)
	subject := p.m.cut(text.Clean(c.Subject).Line(), max(room-head.Width()-after.Width()-end.Width(), 1))
	left := draw.Join(head, p.m.pen.Line(run(subject, draw.Style{Ink: on.Text, Bold: n == p.at})), after)
	if end.Width() >= room {
		end = draw.Line{}
	}
	return p.m.padded(draw.Join(p.m.pen.Fit(left, room-end.Width(), on.Ground), end), p.width)
}
