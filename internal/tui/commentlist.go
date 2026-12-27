package tui

import (
	"cmp"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/field"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

const (
	listedWidth = 76 // columns of the list of comments, with its frame
	// whereWide and whereNarrow are the columns that tell the lines.
	whereWide, whereNarrow = 14, 6
	// sentWide and sentNarrow are those for a comment that was sent, and
	// changeWide is for what became of its lines.
	sentWide, sentNarrow = 17, 10
	changeWide           = 14
	// repliedWide is for whether it has a reply, once any has. openIndent is
	// how far the text of one that is open stands from the left.
	repliedWide = 7
	openIndent  = 5
)

// commentsPopup is the list of all comments, file by file, and below them those
// that were sent, send by send.
type commentsPopup struct {
	m      *model
	picks  []listedPick
	unsent int // how many of picks are comments to be sent, which come first
	sent   int // how many are comments that were sent
	at     int // what is chosen
	// asked are the comments that a second press dismisses. Those that another
	// rexiew sends meanwhile were not in the number the user was told.
	asked []string
	// open are the comments that are shown with their replies, by ID, and broken
	// is what is shown of them, for the width it was broken to.
	open   map[string]bool
	broken map[string]unfolded
	// replied tells that any comment has a reply.
	replied bool
	// clicks are those on a comment, by its ID. The second one goes to it.
	clicks twice[string]

	sight         draw.Sight
	width, height int
}

// listedPick is what can be chosen: a comment, or a send, which has the ID of the
// send and its first comment.
type listedPick struct {
	id   string
	send bool
	of   int // for a send, how many of its comments there are
	comment.Item
}

// unfolded is a comment that was sent, and its replies, in rows.
type unfolded struct {
	of    *comment.Sent // another one once there is a new reply
	width int
	rows  []openedRow
}

type openedRow struct {
	text text.Line
	head bool
}

// listedTarget is a comment or a send in the list.
type listedTarget struct{ id string }

// openComments opens the list, on the comment the cursor is on or the next
// one.
func (m *model) openComments() tea.Cmd {
	p := &commentsPopup{m: m}
	if !p.reload() {
		return m.say(text.Const("no comments yet"))
	}
	m.looking.due = true // what they are compared with may have moved
	m.openPopup(p)
	if m.current(m.sheet) {
		c, _ := m.diff.Cursor()
		if p.choose(c.Comment) {
			return nil
		}
		for _, b := range m.page.Boxes { // from the top down
			if m.lost[b.ID] {
				continue
			}
			if b.To >= c.Row {
				p.choose(b.ID)
				break
			}
		}
	}
	return nil
}

func (p *commentsPopup) choose(id string) bool {
	i := slices.IndexFunc(p.picks, func(l listedPick) bool { return l.id == id })
	if i >= 0 {
		p.at = i
	}
	return i >= 0
}

// reload takes the comments as they are now, and reports whether there are any.
func (p *commentsPopup) reload() bool {
	was, unsent, top := p.pick(), p.at < p.unsent, p.topRow()
	p.picks = nil
	for _, i := range p.m.set.List(p.m.list.Paths()) {
		p.picks = append(p.picks, listedPick{id: i.ID, Item: i})
	}
	p.unsent = len(p.picks)
	items := p.m.sentItems()
	p.sent = len(items)
	p.replied = slices.ContainsFunc(items, func(i comment.Item) bool { return len(i.Sent.Replies) > 0 })
	// By send, the latest first, and each as the others are.
	slices.SortStableFunc(items, func(a, b comment.Item) int {
		return cmp.Or(b.Sent.At.Compare(a.Sent.At), strings.Compare(a.Sent.Send, b.Sent.Send))
	})
	head := 0
	for n, i := range items {
		if n == 0 || items[n-1].Sent.Send != i.Sent.Send {
			head = len(p.picks)
			p.picks = append(p.picks, listedPick{id: i.Sent.Send, send: true, Item: i})
		}
		p.picks[head].of++
		p.picks = append(p.picks, listedPick{id: i.ID, Item: i})
	}
	last := len(p.picks) - 1
	if unsent && p.unsent > 0 {
		last = p.unsent - 1
	}
	if !p.choose(was.id) {
		p.at = max(min(p.at, last), 0)
		p.sight.Choose() // a key may be meant for it, so it has to be in sight
	}
	// What one reads stays where it is when a reply comes in above it.
	if top.id != "" {
		if i := slices.IndexFunc(p.rows(), func(r listedRow) bool { return p.keyOf(r) == top }); i >= 0 {
			p.sight.Top = i
		}
	}
	return len(p.picks) > 0
}

// rowKey is a row of the list as it is found again when there are other rows.
type rowKey struct {
	id   string
	kind rowKind
	line int
}

func (p *commentsPopup) keyOf(r listedRow) rowKey {
	if r.n >= len(p.picks) {
		return rowKey{}
	}
	return rowKey{p.picks[r.n].id, r.kind, r.line}
}

// topRow is the first row in sight, and nothing at the top of the list, which
// stays there.
func (p *commentsPopup) topRow() rowKey {
	rows := p.rows()
	if p.sight.Top <= 0 || p.sight.Top >= len(rows) {
		return rowKey{}
	}
	return p.keyOf(rows[p.sight.Top])
}

// pick is what is chosen.
func (p *commentsPopup) pick() listedPick {
	if p.at >= len(p.picks) {
		return listedPick{}
	}
	return p.picks[p.at]
}

func (p *commentsPopup) keys() keymap.Place { return keymap.InComments }

func (p *commentsPopup) hints() []hint {
	h := func(a keymap.Action, what text.Line) hint { return p.m.hint(a, p.keys(), what) }
	switch p.m.asking.what {
	case askAll:
		return []hint{h(keymap.DismissAll, dismissAll(len(p.asked))), h(keymap.Escape, text.Const("keep"))}
	case askListed:
		return []hint{h(keymap.Delete, text.Const("delete")), h(keymap.Escape, text.Const("keep"))}
	}
	var send hint
	if n := p.unsent; n > 0 && !p.m.noAgent() {
		send = h(keymap.Send, p.m.tapWords(text.Concat(text.Const("send "), text.Int(n)),
			text.Concat(text.Const("tap again to send "), text.Int(n))))
	}
	var all hint
	if p.sent > 0 {
		all = h(keymap.DismissAll, dismissAll(p.sent))
	}
	leave := h(keymap.Escape, text.Const("close"))
	switch on := p.pick(); {
	case on.send:
		var again hint
		if _, ok := p.m.sendOf(on.id); ok {
			again = h(keymap.Copy, text.Const("copy again"))
		}
		return []hint{again, all, leave}
	case on.Sent != nil:
		var reply hint
		switch {
		case p.isOpen(on):
			reply = h(keymap.ScrollLeft, text.Const("fold"))
		case len(on.Sent.Replies) > 0:
			reply = h(keymap.ScrollRight, text.Const("open"))
		}
		return []hint{h(keymap.Enter, text.Const("jump")), reply, h(keymap.Delete, text.Const("dismiss")), all, leave}
	}
	return []hint{h(keymap.Enter, text.Const("jump")), h(keymap.Edit, text.Const("edit")),
		h(keymap.Delete, text.Const("delete")), send, h(keymap.Copy, text.Const("copy")), all, leave}
}

func dismissAll(n int) text.Line { return text.Concat(text.Const("dismiss all "), text.Int(n)) }

// sendOf is what the agent got in a send, when rexiew was started before that.
func (m *model) sendOf(id string) (send.Sent, bool) {
	for n := range m.out.history.Len() {
		if s := m.out.history.At(n); s.ID == id {
			return s, true
		}
	}
	return send.Sent{}, false
}

func (p *commentsPopup) do(a keymap.Action) tea.Cmd {
	asked := p.m.asking
	p.m.unask()
	p.clicks.stop()
	on := p.pick()
	id := on.id
	if on.Sent != nil {
		if cmd, ok := p.doSent(on, a); ok {
			return cmd
		}
	}
	switch a {
	case keymap.Escape:
		if asked.what == askListed {
			return p.m.say(text.Const("kept the comment"))
		}
		if asked.what == askAll {
			return p.m.say(text.Const("kept the sent comments"))
		}
		p.m.closePopup()
	case keymap.Quit, keymap.Comments:
		p.m.closePopup()
	case keymap.Send, keymap.SendTo:
		if p.unsent > 0 {
			p.m.closePopup()
		}
		return p.m.startSend(a == keymap.SendTo)
	case keymap.Copy:
		p.m.closePopup()
		return p.m.copyComments()
	case keymap.Enter:
		return p.m.goTo(id, false)
	case keymap.Edit:
		return p.m.goTo(id, true)
	case keymap.DismissAll:
		if asked.what == askAll {
			return p.m.dismiss(p.asked...)
		}
		if p.sent == 0 {
			return p.m.say(text.Const("no sent comments"))
		}
		p.asked = nil
		for _, l := range p.picks[p.unsent:] {
			if !l.send {
				p.asked = append(p.asked, l.id)
			}
		}
		return p.m.ask(question{what: askAll})
	case keymap.Delete:
		again := question{what: askListed, id: id}
		if asked == again {
			return p.m.remove(id)
		}
		return p.m.ask(again)
	default:
		move(p, a)
	}
	return nil
}

// doSent is do for what is only for a send, or for a comment that was sent.
func (p *commentsPopup) doSent(on listedPick, a keymap.Action) (tea.Cmd, bool) {
	switch a {
	case keymap.Copy:
		if s, ok := p.m.sendOf(on.Sent.Send); ok {
			return p.m.copySent(s), true
		}
		return p.m.say(text.Const("sent before rexiew was started: it cannot be copied again")), true
	case keymap.Edit:
		return p.m.say(text.Const("sent: it cannot be changed")), true
	case keymap.ScrollLeft:
		delete(p.open, on.id)
		p.sight.Choose()
		return nil, true
	case keymap.Enter, keymap.Delete, keymap.ScrollRight:
		if on.send {
			return p.m.say(text.Const("choose one of its comments")), true
		}
		if a == keymap.Delete {
			return p.m.dismiss(on.id), true
		}
		if a == keymap.ScrollRight {
			if len(on.Sent.Replies) == 0 {
				return p.m.say(text.Const("no reply yet")), true
			}
			if p.open == nil {
				p.open = map[string]bool{}
			}
			p.open[on.id] = true
			p.sight.Choose()
			return nil, true
		}
	}
	return nil, false
}

func (p *commentsPopup) Down(n int) {
	p.at = min(max(p.at+n, 0), len(p.picks)-1)
	p.sight.Choose()
}

func (p *commentsPopup) Page(n int) { p.turn(n * max(p.height-1, 1)) }

func (p *commentsPopup) HalfPage(n int) { p.turn(n * max(p.height/2, 1)) }

// turn goes n rows on in what is chosen when that is open and goes on out of
// sight, and else to another.
func (p *commentsPopup) turn(n int) {
	if p.isOpen(p.pick()) {
		rows := p.rows()
		first, last := p.extent(rows)
		top := p.sight.Top
		if below := last - (top + p.height - 1); n > 0 && below > 0 {
			p.sight.Move(len(rows), p.height, top+min(n, below))
			return
		}
		if above := top - first; n < 0 && above > 0 {
			p.sight.Move(len(rows), p.height, top-min(-n, above))
			return
		}
	}
	p.Down(n)
}

// isOpen reports whether a comment is shown with its replies.
func (p *commentsPopup) isOpen(l listedPick) bool {
	return !l.send && l.Sent != nil && p.open[l.id] && len(l.Sent.Replies) > 0
}

// extent is the first and the last row of what is chosen.
func (p *commentsPopup) extent(rows []listedRow) (first, last int) {
	first = slices.Index(rows, listedRow{n: p.at})
	for last = first; last+1 < len(rows) && rows[last+1].kind == openRow; {
		last++
	}
	return first, last
}

// openReply is what is chosen when it is open and the start of its last reply is
// in sight, and else empty.
func (p *commentsPopup) openReply() string {
	on := p.pick()
	if !p.isOpen(on) {
		return ""
	}
	head := 0
	for n, r := range p.opened(on) {
		if r.head {
			head = n
		}
	}
	first, _ := p.extent(p.rows())
	if head += first + 1; head < p.sight.Top || head+1 >= p.sight.Top+p.height {
		return ""
	}
	return on.id
}

func (p *commentsPopup) press(h draw.Hit) (tea.Cmd, bool) {
	p.m.unask()
	t, ok := h.Target.(listedTarget)
	if !ok || !p.choose(t.id) {
		p.clicks.stop()
		return nil, false
	}
	if p.pick().send {
		p.clicks.stop()
		return nil, false
	}
	cmd, second := p.clicks.click(t.id)
	if second {
		cmd = p.m.goTo(t.id, false)
	}
	return cmd, false
}

func (p *commentsPopup) wheel(any) wheeled {
	return listWheel(func(by int) tea.Cmd {
		p.clicks.stop()
		p.turn(by)
		return nil
	})
}

func (p *commentsPopup) widest() int { return listedWidth }

func (p *commentsPopup) need(w int) int {
	p.width = w // what is open is broken to it
	return max(len(p.rows()), 1)
}

// place on a narrow screen leaves two rows free below it.
func (p *commentsPopup) place(rows int) (area, bool) {
	if !p.m.narrow() {
		return area{}, false
	}
	need := p.need(max(p.m.width-2, 0))
	return p.m.centered(rows, listedWidth, max(min(need, rows-6), 1)), true
}

func (p *commentsPopup) arrange(w, h int) {
	p.width, p.height = max(w, 0), max(h, 0)
	p.fit()
}

// fit keeps the rows within the popup, and what is chosen in sight.
func (p *commentsPopup) fit() {
	rows := p.rows()
	at := slices.Index(rows, listedRow{n: p.at})
	head := at
	if at > 0 && rows[at-1].kind != chooseRow {
		head--
	}
	if !p.sight.KeepBoth(len(rows), p.height, head, at) {
		return
	}
	if _, last := p.extent(rows); last >= p.sight.Top+p.height { // as much of what is open as there is room for
		p.sight.Top = min(last-p.height+1, at)
	}
}

// listedRow is a row of the list.
type listedRow struct {
	kind rowKind
	// n is what is chosen on the row, or for a fileRow the first comment of the
	// file.
	n int
	// line is that of the text, for an openRow.
	line int
}

type rowKind uint8

const (
	chooseRow rowKind = iota // a comment or a send
	fileRow
	blankRow
	sentHead
	openRow // a row of a comment that is open, below its own
)

// rows are the comments below their files, and below those the ones that were
// sent, below their sends.
func (p *commentsPopup) rows() []listedRow {
	out := make([]listedRow, 0, len(p.picks)*2)
	for i, it := range p.picks {
		switch {
		case i == p.unsent:
			if i > 0 {
				out = append(out, listedRow{kind: blankRow})
			}
			out = append(out, listedRow{kind: sentHead})
		case i < p.unsent && (i == 0 || p.picks[i-1].Place.Path != it.Place.Path):
			out = append(out, listedRow{kind: fileRow, n: i})
		}
		out = append(out, listedRow{n: i})
		if p.isOpen(it) {
			for line := range p.opened(it) {
				out = append(out, listedRow{kind: openRow, n: i, line: line})
			}
		}
	}
	return out
}

// opened is what is shown below a comment that is open: all it says, and its
// replies.
func (p *commentsPopup) opened(it listedPick) []openedRow {
	if o, ok := p.broken[it.id]; ok && o.of == it.Sent && o.width == p.width {
		return o.rows
	}
	o := unfolded{of: it.Sent, width: p.width}
	add := func(s string) {
		for _, r := range field.Wrap(p.m.pen, s, p.width-2-openIndent) {
			o.rows = append(o.rows, openedRow{text: r.Text})
		}
	}
	add(it.Text)
	for _, r := range it.Sent.Replies {
		o.rows = append(o.rows, openedRow{text.Concat(text.Const("reply "), sentAt(r.At)), true})
		add(r.Text)
	}
	o.rows = append(o.rows, openedRow{})
	if p.broken == nil {
		p.broken = map[string]unfolded{}
	}
	p.broken[it.id] = o
	return o.rows
}

func (p *commentsPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	words := text.Concat(text.Const("Comments ("), text.Int(p.unsent), text.Const(")"))
	if p.sent > 0 {
		words = text.Concat(words, text.Const(" · sent "), text.Int(p.sent))
	}
	rows := p.rows()
	var lines []draw.Line
	var places draw.Places
	for y := 0; y < p.height && p.sight.Top+y < len(rows); y++ {
		switch r := rows[p.sight.Top+y]; r.kind {
		case fileRow:
			lines = append(lines, p.file(p.picks[r.n].Place.Path))
		case blankRow:
			lines = append(lines, draw.Line{})
		case sentHead:
			lines = append(lines, p.m.noteRow(text.Const("sent  for 30 days, or until you dismiss them")))
		case openRow:
			lines = append(lines, p.openedRow(r))
			places = append(places, draw.Place{Y: y, W: p.width, H: 1, Target: listedTarget{p.picks[r.n].id}})
		default:
			on := p.picks[r.n]
			switch {
			case on.send:
				lines = append(lines, p.send(r.n))
			case on.Sent != nil:
				lines = append(lines, p.sentRow(r.n))
			default:
				lines = append(lines, p.row(r.n))
			}
			places = append(places, draw.Place{Y: y, W: p.width, H: 1, Target: listedTarget{on.id}})
		}
	}
	return p.m.popupTitle(words), lines, places
}

// openedRow is a row of a comment that is open.
func (p *commentsPopup) openedRow(r listedRow) draw.Line {
	in, row := p.m.theme.Plain, p.opened(p.picks[r.n])[r.line]
	mark, says := text.Const(" "), draw.Style{Ink: p.m.theme.Arrow, Ground: in.Ground}
	if r.n == p.at {
		mark, says.Ink = text.Const("▎"), in.Text
	}
	if row.head {
		says.Ink, says.Bold = in.Faint, true
	}
	return p.m.fullRow(in, p.width, draw.Run{Text: mark, Style: draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true}},
		draw.Run{Text: text.Const(" ").Repeat(openIndent - 1), Style: draw.Style{Ground: in.Ground}}, draw.Run{Text: row.text, Style: says})
}

// send is the row of a send.
func (p *commentsPopup) send(n int) draw.Line {
	s := p.picks[n]
	on, mark := p.m.rowOn(p.at == n)
	run := func(t text.Line, ink color.Color, bold bool) draw.Run {
		return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: on.Ground, Bold: bold}}
	}
	return p.m.fullRow(on, p.width, run(mark, on.Frame, true), run(text.Concat(text.Const(" "), sentAt(s.Sent.At)), on.Faint, false),
		run(text.Concat(text.Const("  → "), text.Clean(s.Sent.To).Line()), on.Text, false),
		run(text.Concat(text.Const("  "), p.m.count(s.of)), on.Faint, false))
}

// sentRow is the row of a comment that was sent.
func (p *commentsPopup) sentRow(n int) draw.Line {
	it := p.picks[n].Item
	on, mark := p.m.rowOn(p.at == n)
	run := func(t text.Line, s draw.Style) draw.Run {
		s.Ground = on.Ground
		return draw.Run{Text: t, Style: s}
	}
	padded := func(t text.Line, w int) text.Line {
		return text.Concat(t, text.Const(" ").Repeat(max(w-p.m.pen.Width(t), 0)))
	}
	column, narrow := sentWide, p.m.narrow()
	if narrow {
		column = sentNarrow
	}
	faint := draw.Style{Ink: on.Faint}
	runs := []draw.Run{run(mark, draw.Style{Ink: on.Frame, Bold: true}),
		run(text.Concat(text.Const("  "), padded(where(it.Place.Path, it.Place.Range), column), text.Const(" ")), faint)}
	change, weight := p.m.changeOf(it)
	inked := faint
	if weight != diffpane.Faint {
		inked = draw.Style{Ink: on.Modified, Bold: weight == diffpane.Strong}
	}
	var replied text.Line
	if len(it.Sent.Replies) > 0 {
		replied = diffpane.Replied
	}
	word := draw.Style{Ink: on.Text, Bold: true}
	if narrow {
		if change.String() != "" {
			runs = append(runs, run(change, inked), run(text.Const(" · "), faint))
		}
		if replied.String() != "" {
			runs = append(runs, run(replied, word), run(text.Const(" · "), faint))
		}
	} else {
		runs = append(runs, run(padded(change, changeWide), inked), run(text.Const(" "), faint))
		if p.replied {
			runs = append(runs, run(padded(replied, repliedWide), word), run(text.Const(" "), faint))
		}
	}
	if at := p.m.elsewhere(it); at != (text.Line{}) {
		italic := faint
		italic.Italic = true
		runs = append(runs, run(text.Concat(at, text.Const(" · ")), italic))
	}
	return p.m.fullRow(on, p.width, append(runs, run(firstLine(it.Text), draw.Style{Ink: on.Text}))...)
}

func (p *commentsPopup) file(path string) draw.Line {
	in, n := p.m.theme.Plain, 0
	for _, i := range p.picks[:p.unsent] {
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
	it := p.picks[i]
	on, mark := p.m.rowOn(i == p.at)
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
	if n := p.m.elsewhere(it.Item); n != (text.Line{}) {
		add(text.Concat(text.Const(" "), n, text.Const(" ·")), draw.Style{Ink: on.Faint, Italic: true})
	}
	if it.Place.Stale {
		add(text.Const(" stale"), draw.Style{Ink: on.Modified, Bold: true})
	}
	if p.m.looking.unseen[it.ID] {
		add(text.Const(" not looked at ·"), draw.Style{Ink: on.Modified, Italic: true})
	}
	if p.m.asking == (question{what: askListed, id: it.ID}) {
		k := p.m.settings.Keys.Hint(keymap.Delete, p.keys())
		add(text.Concat(text.Const(" "), text.Clean(k).Line(), text.Const(" again to delete ·")), draw.Style{Ink: on.Modified, Bold: true})
	}
	add(text.Concat(text.Const(" "), firstLine(it.Text)), draw.Style{Ink: on.Text})
	return draw.Join(p.m.pen.Fit(p.m.pen.Line(runs...), max(p.width-1, 0), on.Ground), draw.Blank(min(1, p.width), p.m.theme.Plain.Ground))
}

// elsewhere is where a comment is to be seen when it is not in what is on the
// screen, and empty when it is there.
func (m *model) elsewhere(i comment.Item) text.Line {
	if i.ShownIn(m.seen()) && (m.has(i.Place.Path) || m.inClosed(i.Place.Path)) {
		return text.Line{}
	}
	if v, ok := m.homeOf(i); ok {
		return text.Concat(text.Const("in "), m.viewWords(v))
	}
	return text.Const("not among the changes")
}

// homeOf is where a comment that is not in what is on the screen is to be seen:
// where it was written, or else in the Files tab, which has every line there is
// now. ok is false when it is nowhere.
func (m *model) homeOf(i comment.Item) (v comment.View, ok bool) {
	v = i.Code.View
	files := v.Scope == comment.Files
	switch {
	case i.Place.Gone || files && m.tab == filesTab:
		return comment.View{}, false
	case files || m.tab == changesTab && v == m.view:
		return comment.View{Scope: comment.Files}, i.Code.Now()
	}
	return v, scopeOf(v) != nil
}

// viewWords is viewName, but for a turn before the last one.
func (m *model) viewWords(v comment.View) text.Line {
	if v.Scope == comment.LastTurn && v != m.lastTurn() {
		return text.Const("an earlier turn")
	}
	return viewName(v)
}

// goTo puts the cursor on a comment, in whichever file it is, and opens it to
// be changed when edit is set. For one that is not in what is on the screen, the
// view it was written in is read first.
func (m *model) goTo(id string, edit bool) tea.Cmd { return m.toComment(trip{id: id, edit: edit}) }

// toComment is goTo for a trip that may be on its way already.
func (m *model) toComment(t trip) tea.Cmd {
	i, ok := m.itemOf(t.id)
	if !ok {
		return nil
	}
	if m.lost[t.id] && m.state != nil { // without any changes there is no place to wait for
		return m.placing()
	}
	t.stage, t.spot = arriving, spot{path: i.Place.Path}
	if m.elsewhere(i) != (text.Line{}) {
		v, ok := m.homeOf(i)
		if !ok {
			return m.notHere(i)
		}
		return m.headFor(v, t)
	}
	m.leavePull()
	if m.inClosed(t.path) {
		return m.openTo(t)
	}
	m.list.ShowFile(t.path)
	m.closePopup()
	m.inList = false
	m.begin(t)
	if cmd := m.follow(); cmd != nil {
		return cmd
	}
	return m.arrive()
}

// headFor goes to another tab or view for a comment. landed goes on from there.
func (m *model) headFor(v comment.View, t trip) tea.Cmd {
	m.leavePull()
	m.closePopup()
	m.inList = false
	t.stage = reading
	switch {
	case v.Scope == comment.Files:
		return m.switchTab(filesTab, t)
	case m.tab == filesTab:
		cmd := m.switchTab(changesTab, t)
		return tea.Batch(cmd, m.lookFor(v))
	}
	m.begin(t)
	return m.lookFor(v)
}

func (m *model) notHere(i comment.Item) tea.Cmd {
	return m.say(text.Concat(text.Name(i.Place.Path), text.Const(" is not among the changes: its lines cannot be shown")))
}

// landed goes on to the comment that another scope or tab was opened for, once
// what it shows is here. Where the comment is can be known better by now. Update
// calls it after every message.
func (m *model) landed() tea.Cmd {
	if m.trip.stage != reading || m.loading() ||
		m.tab == changesTab && (m.running || m.pending != nil || m.unplaced && m.state != nil) {
		return nil
	}
	t := m.trip
	i, ok := m.itemOf(t.id)
	switch {
	case !ok || m.over != nil: // something else was opened meanwhile
		m.cancel()
		return nil
	case m.elsewhere(i) != (text.Line{}):
		// Its lines can be as they were before, and be no change any more.
		if m.tab == changesTab && i.Code.Now() && !i.Place.Gone {
			return m.headFor(comment.View{Scope: comment.Files}, t)
		}
		cmd := m.notHere(i)
		m.cancel()
		return cmd
	}
	cmd := tea.Batch(m.toComment(t), m.say(text.Concat(text.Const("went to "), m.viewWords(m.seen()))))
	if m.trip.n == t.n { // there is no way to it after all
		m.cancel()
	}
	if t.typed && !m.trip.typed { // the message is another one by now
		m.dropTyped()
	}
	return cmd
}
