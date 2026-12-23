package tui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

const (
	listedWidth = 76 // columns of the list of comments, with its frame
	// whereWide and whereNarrow are the columns that tell the lines.
	whereWide, whereNarrow = 14, 6
)

// commentsPopup is the list of all comments, file by file.
type commentsPopup struct {
	m     *model
	items []comment.Item
	at    int // the one that is chosen
	// asked is the one that is to be deleted when that is asked for again, and
	// tapped the one that was clicked, to go to with the second click.
	asked, tapped string
	taps          int // the number of the last first click

	width, height int
	top           int
	free          bool // the wheel moved the rows
}

type commentTapOverMsg struct{ n int }

// listedTarget is a comment in the list.
type listedTarget struct{ id string }

// openComments opens the list, on the comment the cursor is on or the next
// one.
func (m *model) openComments() tea.Cmd {
	if m.set.Len() == 0 {
		return m.say(text.Const("no comments yet"))
	}
	p := &commentsPopup{m: m}
	m.over = p
	p.reload()
	if m.current() {
		c, _ := m.diff.Cursor()
		for _, b := range m.page.Boxes { // from the top down
			if m.lost[b.ID] {
				continue
			}
			if c.Comment == b.ID || c.Comment == "" && b.To >= c.Row {
				p.choose(b.ID)
				break
			}
		}
	}
	return nil
}

func (p *commentsPopup) choose(id string) bool {
	i := slices.IndexFunc(p.items, func(i comment.Item) bool { return i.ID == id })
	if i >= 0 {
		p.at = i
	}
	return i >= 0
}

// reload takes the comments as they are now, and reports whether there are any.
func (p *commentsPopup) reload() bool {
	id := ""
	if p.at < len(p.items) {
		id = p.items[p.at].ID
	}
	p.items = p.m.set.List(p.m.list.Paths())
	if !p.choose(id) {
		p.at = max(min(p.at, len(p.items)-1), 0)
	}
	return len(p.items) > 0
}

func (p *commentsPopup) keys() keymap.Place { return keymap.InComments }

func (p *commentsPopup) hints() []hint {
	h := func(a keymap.Action, what text.Line) hint { return p.m.hint(a, p.keys(), what) }
	if p.asked != "" {
		return []hint{h(keymap.Delete, text.Const("delete")), h(keymap.Escape, text.Const("keep"))}
	}
	return []hint{h(keymap.Enter, text.Const("jump")), h(keymap.Edit, text.Const("edit")),
		h(keymap.Delete, text.Const("delete")), h(keymap.Escape, text.Const("close"))}
}

func (p *commentsPopup) do(a keymap.Action) tea.Cmd {
	asked := p.asked
	p.asked, p.tapped, p.free = "", "", false
	id := p.items[p.at].ID
	switch a {
	case keymap.Escape:
		if asked != "" {
			return p.m.say(text.Const("kept the comment"))
		}
		p.m.over = nil
	case keymap.Quit, keymap.Comments:
		p.m.over = nil
	case keymap.Enter:
		return p.m.goTo(id, false)
	case keymap.Edit:
		return p.m.goTo(id, true)
	case keymap.Delete:
		if asked == id {
			return p.m.remove(id)
		}
		p.asked = id
		return p.m.ask(askListed)
	default:
		move(p, a)
	}
	return nil
}

func (p *commentsPopup) Down(n int) { p.at = min(max(p.at+n, 0), len(p.items)-1) }

func (p *commentsPopup) Page(n int) { p.Down(n * max(p.height-1, 1)) }

func (p *commentsPopup) HalfPage(n int) { p.Down(n * max(p.height/2, 1)) }

func (p *commentsPopup) press(h draw.Hit) (tea.Cmd, bool) {
	tapped := p.tapped
	p.asked, p.tapped = "", ""
	t, ok := h.Target.(listedTarget)
	if !ok || !p.choose(t.id) {
		return nil, false
	}
	if tapped == t.id {
		return p.m.goTo(t.id, false), false
	}
	p.tapped = t.id
	p.taps++
	n := p.taps
	return tea.Tick(askTime, func(time.Time) tea.Msg { return commentTapOverMsg{n} }), false
}

func (m *model) onCommentTapOver(msg commentTapOverMsg) {
	if p, ok := m.over.(*commentsPopup); ok && p.taps == msg.n {
		p.tapped = ""
	}
}

func (p *commentsPopup) scroll(n int) {
	p.free = true
	p.top += n
	p.fit()
}

// place is a fifth down the screen.
func (p *commentsPopup) place(rows int) area {
	need := max(min(len(p.rows()), rows-6), 1) + 2
	if p.m.narrow() {
		return area{0, 2, p.m.width, max(min(need, rows-2), 0)}
	}
	w := min(listedWidth, p.m.width-8)
	y := max(rows/5, 1)
	y = max(min(y, rows-need), 0)
	return area{(p.m.width - w) / 2, y, w, min(need, rows-y)}
}

func (p *commentsPopup) arrange(w, h int) {
	p.width, p.height = max(w, 0), max(h, 0)
	p.fit()
}

// fit keeps the rows within the popup, and the comment chosen in sight.
func (p *commentsPopup) fit() {
	rows := p.rows()
	if !p.free {
		at := slices.Index(rows, p.at)
		if at > 0 && rows[at-1] < 0 && at-1 < p.top {
			p.top = at - 1 // with the name of its file
		}
		p.top = max(min(p.top, at), at-p.height+1)
	}
	p.top = max(min(p.top, len(rows)-p.height), 0)
}

// rows are the comments by their index, with -1 for the file above its first.
func (p *commentsPopup) rows() []int {
	out := make([]int, 0, len(p.items)*2)
	for i, it := range p.items {
		if i == 0 || p.items[i-1].Place.Path != it.Place.Path {
			out = append(out, -1)
		}
		out = append(out, i)
	}
	return out
}

func (p *commentsPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	in := p.m.theme.Plain
	title := []draw.Run{{Text: text.Concat(text.Const("Comments ("), text.Int(len(p.items)), text.Const(")")),
		Style: draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true}}}
	rows := p.rows()
	var lines []draw.Line
	var places draw.Places
	for y := 0; y < p.height && p.top+y < len(rows); y++ {
		i := rows[p.top+y]
		if i < 0 {
			lines = append(lines, p.file(p.items[rows[p.top+y+1]].Place.Path))
			continue
		}
		lines = append(lines, p.row(i))
		places = append(places, draw.Place{Y: y, W: p.width, H: 1, Target: listedTarget{p.items[i].ID}})
	}
	return title, lines, places
}

func (p *commentsPopup) file(path string) draw.Line {
	in, n := p.m.theme.Plain, 0
	for _, i := range p.items {
		if i.Place.Path == path {
			n++
		}
	}
	count := p.m.pen.Line(draw.Run{Text: text.Concat(text.Const("  "), text.Int(n)), Style: draw.Style{Ink: in.Faint, Ground: in.Ground}})
	name := p.m.pen.Line(draw.Run{Text: text.Name(path), Style: draw.Style{Ink: in.Text, Ground: in.Ground, Bold: true}})
	name = p.m.pen.Fit(name, min(name.Width(), max(p.width-2-count.Width(), 1)), in.Ground)
	return draw.Join(draw.Blank(1, in.Ground), name, count)
}

func (p *commentsPopup) row(i int) draw.Line {
	it, on, mark := p.items[i], p.m.theme.Plain, text.Const(" ")
	if i == p.at {
		on, mark = p.m.theme.Selected, text.Const("▎")
	}
	var runs []draw.Run
	add := func(t text.Line, s draw.Style) {
		s.Ground = on.Ground
		runs = append(runs, draw.Run{Text: t, Style: s})
	}
	column := whereWide
	if p.m.narrow() {
		column = whereNarrow
	}
	lines := linesOf(it.Place.Range)
	add(text.Const(" "), draw.Style{})
	runs[0].Ground = p.m.theme.Plain.Ground
	add(mark, draw.Style{Ink: on.Frame, Bold: true})
	add(text.Concat(text.Const(" "), lines, text.Const(" ").Repeat(max(column-p.m.pen.Width(lines), 0))), draw.Style{Ink: on.Faint})
	if it.Place.Gone || !p.m.has(it.Place.Path) {
		add(text.Const(" not among the changes ·"), draw.Style{Ink: on.Faint, Italic: true})
	}
	if it.Place.Stale {
		add(text.Const(" stale"), draw.Style{Ink: on.Modified, Bold: true})
	}
	if p.asked == it.ID {
		k := p.m.settings.Keys.Hint(keymap.Delete, p.keys())
		add(text.Concat(text.Const(" "), text.Clean(k).Line(), text.Const(" again to delete ·")), draw.Style{Ink: on.Modified, Bold: true})
	}
	add(text.Concat(text.Const(" "), firstLine(it.Text)), draw.Style{Ink: on.Text})
	return draw.Join(p.m.pen.Fit(p.m.pen.Line(runs...), max(p.width-1, 0), on.Ground), draw.Blank(min(1, p.width), p.m.theme.Plain.Ground))
}

// goTo puts the cursor on a comment, in whichever file it is, and opens it to
// be changed when edit is set.
func (m *model) goTo(id string, edit bool) tea.Cmd {
	i, ok := m.set.Get(id)
	if !ok {
		return nil
	}
	if m.lost[id] && m.state != nil { // without any changes there is no place to wait for
		return m.placing()
	}
	if i.Place.Gone || !m.has(i.Place.Path) || !m.list.ShowFile(i.Place.Path) {
		return m.say(text.Concat(text.Name(i.Place.Path), text.Const(" is not among the changes: its lines cannot be shown")))
	}
	m.over, m.inList = nil, false
	m.target = target{id, i.Place.Path, edit}
	if cmd := m.follow(); cmd != nil {
		return cmd
	}
	return m.arrive()
}

// arrive goes to the comment that was asked for, once its file is there.
func (m *model) arrive() tea.Cmd {
	t := m.target
	if t.id == "" || !m.current() {
		return nil
	}
	m.target = target{}
	if t.path != m.shown.Path {
		return nil
	}
	if !m.diff.ToComment(t.id) {
		return m.say(text.Const("the lines of this comment are not shown"))
	}
	if t.edit {
		m.rewrite(t.id)
	}
	return nil
}
