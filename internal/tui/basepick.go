package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/field"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

const (
	basesWidth = 64 // columns of the list of branches, with its frame
	// filterRows are the rows above the list: the field and a rule.
	filterRows = 2
	// maxFilter is the longest text that is taken to filter by.
	maxFilter = 256
)

// basesPopup is the list of branches to compare with. What is typed filters it,
// and names a commit when no branch has it in its name.
type basesPopup struct {
	pickList
	m      *model
	filter *field.Field
	known  bool // the answer is there
	err    error
	names  []git.Branch // those there are, in the order they are listed
	// base is the default one, and rows are what the filter leaves.
	base string
	rows []baseRow
	// rev is the commit the text names, or none.
	rev  git.Commit
	drop context.CancelFunc // ends what is asked for
	// asks is the number of the last question about a text.
	asks  int
	width int
	now   time.Time
}

// baseRow is a branch, or a commit that is named in another way.
type baseRow struct {
	name string
	b    git.Branch
	id   string // of a commit that is not listed as a branch
}

type (
	branchesMsg struct {
		p        *basesPopup
		branches []git.Branch
		base     string
		err      error
	}
	revisionMsg struct {
		p    *basesPopup
		n    int
		what git.Commit
	}
	filterTarget struct{}
)

// openBases opens the list, and asks for the branches. When they come it can be
// closed: then they are for nobody.
func (m *model) openBases() tea.Cmd {
	p := &basesPopup{m: m, filter: field.NewLine(maxFilter), now: time.Now()}
	p.filter.SetPen(m.pen)
	p.tapped = -1
	m.over = p
	return m.call(func(ctx context.Context) tea.Msg {
		bs, err := m.refs.Branches(ctx)
		if err != nil {
			return branchesMsg{p: p, err: err}
		}
		base, err := m.refs.DefaultBase(ctx)
		return branchesMsg{p, bs, base, err}
	})
}

func (m *model) onBranches(msg branchesMsg) tea.Cmd {
	if msg.err != nil {
		m.log.Warn("cannot list the branches", logging.KeyError, msg.err)
	}
	p := msg.p
	if m.over != popup(p) {
		return nil
	}
	p.known, p.err, p.base, p.names = true, msg.err, msg.base, msg.branches
	// These two are what is looked for most.
	rank := func(b git.Branch) int {
		switch {
		case p.ofPR(b):
			return 0
		case b.Name == p.base:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(p.names, func(a, b git.Branch) int { return rank(a) - rank(b) })
	return p.filtered()
}

// ofPR reports whether b is the branch that the pull request goes into.
func (p *basesPopup) ofPR(b git.Branch) bool {
	pr := p.m.pull()
	name := text.Clean(strings.TrimPrefix(b.Name, "origin/")).Line()
	return pr != nil && b.Name != "" && name == pr.Base
}

// filtered lists what the text leaves. Case makes no difference.
func (p *basesPopup) filtered() tea.Cmd {
	p.asks++
	if p.drop != nil {
		p.drop()
		p.drop = nil
	}
	if !p.known {
		return nil
	}
	p.rev = git.Commit{}
	q := strings.TrimSpace(p.filter.Text())
	p.list(q)
	if q == "" || len(p.rows) > 0 {
		return nil
	}
	ctx, drop := context.WithCancel(p.m.jobs.ctx)
	p.drop = drop
	n := p.asks
	return p.m.call(func(context.Context) tea.Msg {
		c, err := p.m.refs.FindCommit(ctx, q)
		if err != nil { // it names nothing, or not yet
			return nil
		}
		return revisionMsg{p, n, c}
	})
}

func (p *basesPopup) list(q string) {
	p.rows = nil
	at := 0
	for _, b := range p.names {
		if !strings.Contains(strings.ToLower(b.Name), strings.ToLower(q)) {
			continue
		}
		if q == "" && b.Name == p.m.base {
			at = len(p.rows)
		}
		p.rows = append(p.rows, baseRow{name: b.Name, b: b})
	}
	if q == "" && p.err == nil && p.m.base != "" && !slices.ContainsFunc(p.rows, func(r baseRow) bool { return r.name == p.m.base }) {
		// What was typed the last time is in no list, and is still in use.
		p.rows = slices.Insert(p.rows, 0, baseRow{name: p.m.base})
	}
	if p.rev.ID != "" {
		p.rows = append(p.rows, baseRow{name: q, id: p.rev.ID})
	}
	p.set(len(p.rows), at)
}

func (m *model) onRevision(msg revisionMsg) {
	if p := msg.p; m.over == popup(p) && msg.n == p.asks {
		p.rev = msg.what
		p.list(strings.TrimSpace(p.filter.Text()))
	}
}

func (p *basesPopup) picks() *pickList { return &p.pickList }

func (p *basesPopup) keys() keymap.Place { return keymap.InFilter }

func (p *basesPopup) hints() []hint {
	leave := text.Const("close")
	if p.filter.Text() != "" {
		leave = text.Const("clear")
	}
	esc := p.m.hint(keymap.Escape, p.keys(), leave)
	if p.m.narrow() {
		return []hint{esc}
	}
	return []hint{p.m.hint(keymap.Enter, p.keys(), text.Const("use")),
		{key: text.Clean(p.m.moveKeys(keymap.Up, keymap.Down, p.keys())).Line(), what: text.Const("move")}, esc}
}

func (p *basesPopup) do(a keymap.Action) tea.Cmd {
	p.tapped = -1
	switch a {
	case keymap.Escape:
		if p.filter.Text() != "" {
			p.filter.SetText("")
			return p.filtered()
		}
		p.m.over = nil
	case keymap.Enter:
		return p.use()
	default:
		move(p, a)
	}
	return nil
}

func (p *basesPopup) use() tea.Cmd {
	if p.at >= len(p.rows) {
		return nil
	}
	p.m.over = nil
	return p.m.useBase(p.rows[p.at].name)
}

// insert and key are what is typed.
func (p *basesPopup) insert(s string) tea.Cmd {
	p.filter.Insert(s)
	return p.filtered()
}

func (p *basesPopup) key(name string) tea.Cmd {
	was := p.filter.Text()
	p.filter.Key(name)
	if p.filter.Text() == was {
		return nil
	}
	return p.filtered()
}

func (p *basesPopup) press(h draw.Hit) (tea.Cmd, bool) {
	switch t := h.Target.(type) {
	case filterTarget:
		p.filter.Press(h.X, 0)
	case pickTarget:
		if t.n >= len(p.rows) {
			break
		}
		if p.tap(t.n) {
			return p.use(), false
		}
		return p.m.waitTap(p.taps), false
	}
	p.tapped = -1
	return nil, false
}

// place has room for all branches, however many the filter leaves: a frame that
// goes smaller with each letter is hard to follow.
func (p *basesPopup) place(rows int) area {
	n := len(p.names)
	if p.filter.Text() == "" {
		n = len(p.rows) // with a base that is no branch
	}
	return p.m.quarter(rows, basesWidth, filterRows+max(n, 1))
}

func (p *basesPopup) arrange(w, h int) {
	p.width = max(w, 0)
	p.filter.SetSize(max(w-4, 0), 1)
	p.size(h - filterRows)
}

// cursor is where the terminal's cursor is to be, inside of the frame.
func (p *basesPopup) cursor() draw.Point {
	x, _ := p.filter.Cursor()
	return draw.Point{X: 3 + x}
}

func (p *basesPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	in := p.m.theme.Plain
	total := len(p.names)
	words := text.Const("base branch")
	switch {
	case !p.known || p.err != nil:
	case p.filter.Text() != "":
		found := 0
		for _, r := range p.rows {
			if r.id == "" {
				found++
			}
		}
		words = text.Concat(words, text.Const(" ("), text.Int(found), text.Const("/"), text.Int(total), text.Const(")"))
	default:
		words = text.Concat(words, text.Const(" ("), text.Int(total), text.Const(")"))
	}

	prompt := p.m.pen.Line(draw.Run{Text: text.Const("› "), Style: draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true}})
	typed := p.filter.View(draw.Style{Ink: in.Text, Ground: in.Ground})[0]
	if p.filter.Text() == "" {
		help := text.Const("filter, or type a revision (HEAD~2, a sha)")
		if p.m.narrow() {
			help = text.Const("filter, or a revision")
		}
		typed = p.m.pen.Line(draw.Run{Text: help, Style: draw.Style{Ink: in.Faint, Ground: in.Ground}})
	}
	rule := p.m.pen.Line(draw.Run{Text: text.Const("─").Repeat(p.width - 2), Style: draw.Style{Ink: in.Faint, Ground: in.Ground}})
	lines := []draw.Line{p.m.padded(draw.Join(prompt, typed), p.width), p.m.padded(rule, p.width)}
	places := draw.Places{{X: 3, W: max(p.width-3, 0), H: 1, Target: filterTarget{}}}
	switch {
	case !p.known:
		lines = append(lines, p.m.faintRow(text.Const("reading the branches…")))
	case p.err != nil && len(p.rows) == 0:
		lines = append(lines, p.m.faintRow(text.Concat(text.Const("could not list the branches: "), text.Clean(p.err.Error()).Line())))
	case len(p.rows) == 0 && p.filter.Text() == "":
		lines = append(lines, p.m.faintRow(text.Const("no branches")))
	case len(p.rows) == 0:
		lines = append(lines, p.m.faintRow(text.Const("no branches match")))
	}
	rows, at := p.m.viewPicks(&p.pickList, p.width, filterRows, p.row)
	return p.m.popupTitle(words), append(lines, rows...), append(places, at...)
}

// row is a branch with what there is to know of it. That is left out word by
// word from its end before the name is cut.
func (p *basesPopup) row(n int) draw.Line {
	r, on, mark := p.rows[n], p.m.theme.Plain, text.Const(" ")
	if n == p.at {
		on, mark = p.m.theme.Selected, text.Const("▎")
	}
	room := max(p.width-2, 0)
	run := func(t text.Line, s draw.Style) draw.Run { s.Ground = on.Ground; return draw.Run{Text: t, Style: s} }
	head := p.m.pen.Line(run(mark, draw.Style{Ink: on.Frame, Bold: true}),
		run(text.Concat(text.Const(" "), text.Name(r.name)), draw.Style{Ink: on.Text, Bold: n == p.at}))

	var words []text.Line
	if r.id != "" {
		words = append(words, text.Concat(text.Const("revision "), short(r.id)))
	}
	if p.ofPR(r.b) {
		words = append(words, text.Const("pr base"))
	}
	if r.name == p.base {
		words = append(words, text.Const("default"))
	}
	if r.b.Current {
		words = append(words, text.Const("current"))
	}
	if !r.b.Time.IsZero() {
		words = append(words, draw.Age(r.b.Time, p.now))
	}
	dot := text.Const(" · ")
	tail := func() draw.Line {
		var runs []draw.Run
		if r.name == p.m.base {
			runs = append(runs, run(text.Const("in use"), draw.Style{Ink: on.Comment, Bold: true}))
		}
		for i, w := range words {
			if i > 0 || len(runs) > 0 {
				w = text.Concat(dot, w)
			}
			runs = append(runs, run(w, draw.Style{Ink: on.Faint}))
		}
		return p.m.pen.Line(append(runs, run(text.Const(" "), draw.Style{}))...)
	}
	t := tail()
	for len(words) > 0 && head.Width()+2+t.Width() > room {
		words = words[:len(words)-1]
		t = tail()
	}
	if t.Width()+8 > room {
		t = draw.Line{}
	}
	return p.m.padded(draw.Join(p.m.pen.Fit(head, room-t.Width(), on.Ground), t), p.width)
}
