package tui

import (
	"image/color"
	"slices"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// leastRuled is how high a narrow screen is for a rule above the keys.
const leastRuled = 12

// messageRows is how many rows a narrow screen has at least for a message that
// takes them.
const messageRows = 2

// hint tells what a key does, and does it when it is pressed. A mark is not
// about a key: it tells how things are, in a color of its own.
type hint struct {
	key, what text.Line
	target    any // nil when it stands for several keys
	mark      color.Color
}

// marks are what stays wrong until something is done about it, and how many
// comments there are to be sent.
func (m *model) marks() []hint {
	var out []hint
	dot := text.Const("●")
	if n := m.settings.problems.Errors(); n > 0 {
		errs := text.Const(" errors")
		if n == 1 {
			errs = text.Const(" error")
		}
		out = append(out, hint{dot, text.Concat(text.Const("config: "), text.Int(n), errs), configPlace{}, m.theme.Plain.Deleted})
	}
	if m.pr.open && m.pullBehind() || !m.pr.open && m.behind() {
		out = append(out, hint{dot, text.Const("not up to date"), keymap.Refresh, m.theme.Plain.Deleted})
	}
	if m.newTurn() && !m.pr.open {
		out = append(out, hint{dot, text.Const("new turn"), keymap.Refresh, m.theme.Plain.Modified})
	}
	if n := len(m.settings.unsaved()); n > 0 {
		out = append(out, hint{dot, text.Concat(settingsOf(n), text.Const(" not saved")), configPlace{}, m.theme.Plain.Modified})
	}
	if n := m.set.Len(); n > 0 && m.loaded && !m.narrow() { // a narrow screen tells it for its file
		out = append(out, hint{dot, plural(n, text.Const(" unsent comment"), text.Const(" unsent comments")),
			nil, m.theme.Plain.Comment})
	}
	return out
}

// hint is the hint for an action, and an empty one when no key does it.
func (m *model) hint(a keymap.Action, in keymap.Place, what text.Line) hint {
	k := m.settings.Keys.Hint(a, in)
	if k == "" {
		return hint{}
	}
	return hint{key: text.Clean(k).Line(), what: what, target: a}
}

// hints are the ways to go on from here. Only what works where the focus is
// stands there; every other key is in the list of keys, and the header has the
// tabs.
func (m *model) hints() []hint {
	if m.pr.open {
		return m.pullHints()
	}
	in := keymap.InDiff
	if m.listFocused() {
		in = keymap.InList
	}
	var out []hint
	add := func(a keymap.Action, what text.Line) { out = append(out, m.hint(a, in, what)) }
	arrows := func(back, on keymap.Action, what text.Line) {
		if k := m.moveKeys(back, on, in); k != "" {
			out = append(out, hint{key: text.Clean(k).Line(), what: what})
		}
	}
	_, blank := m.note()
	if in == keymap.InDiff && !blank && !m.onHeading() {
		if hs := m.linesHints(); hs != nil {
			return hs
		}
	}
	switch c, _ := m.diff.Cursor(); {
	case blank:
		if m.failed() != nil {
			add(keymap.Refresh, text.Const("try again"))
			if m.tab == changesTab && m.view.Scope == comment.Branch {
				add(keymap.BasePick, text.Const("base branch"))
			}
		}
		if !m.narrow() {
			add(keymap.ScopeNext, text.Const("scope"))
		}
		out = append(out, m.sendHint(in))
	case m.narrow():
		if _, ok := m.diff.Chosen(); ok && !m.onHeading() {
			add(keymap.Comment, m.commentWords())
		}
		out = append(out, m.sendHint(in), m.renderHint(in))
		add(keymap.ListHide, text.Const("files"))
	default:
		switch {
		case in == keymap.InList:
			add(keymap.Focus, text.Const("diff pane"))
		case m.hasList():
			add(keymap.Focus, text.Const("list pane"))
		}
		if !m.behind() {
			add(keymap.ScopeNext, text.Const("scope"))
		}
		switch {
		case in != keymap.InDiff:
		case m.onHeading() && !m.stack.folded[m.chosen.Path]:
			add(keymap.Enter, text.Const("fold"))
		case m.onHeading() || c.Folded > 0:
			add(keymap.Enter, text.Const("open"))
		}
		if _, ok := m.diff.Chosen(); ok && in == keymap.InDiff && !m.onHeading() {
			add(keymap.Comment, m.commentWords())
		}
		out = append(out, m.sendHint(in))
		if in == keymap.InDiff {
			out = append(out, m.renderHint(in))
		}
		// These give way to the mark of a diff that is not up to date.
		if !m.behind() {
			arrows(keymap.Up, keymap.Down, text.Const("move"))
		}
		if in == keymap.InList && m.list.OnFolder() {
			arrows(keymap.Fold, keymap.Unfold, text.Const("fold"))
		} else if in == keymap.InList {
			add(keymap.Enter, text.Const("diff"))
		}
	}
	return append(out, m.lastHints(in, out)...)
}

// lastHints are the hints that end the row in every pane, after those before them.
// A narrow screen has room for few: the way to quit is there where it takes no
// more rows, and the list of keys tells of the settings.
func (m *model) lastHints(in keymap.Place, before []hint) []hint {
	quit := m.hint(keymap.Quit, in, text.Const("quit"))
	if !m.narrow() {
		return []hint{m.hint(keymap.Settings, in, text.Const("settings")), m.hint(keymap.KeyList, in, text.Const("all keys")), quit}
	}
	last := []hint{m.hint(keymap.KeyList, in, text.Const("keys"))}
	all := slices.Concat(m.marks(), before, last)
	if with := append(all, quit); len(m.breakHints(with, m.width-1)) == len(m.breakHints(all, m.width-1)) {
		last = append(last, quit)
	}
	return last
}

// tapWords is what a press on a hint that sends does. The first one asks for
// another, as a finger can land there by mistake.
func (m *model) tapWords(does, again text.Line) text.Line {
	if m.asking.what == askSend {
		return again
	}
	return does
}

// sendHint is the way to get the comments to an agent, or out of here at least,
// when there are any.
func (m *model) sendHint(in keymap.Place) hint {
	n := m.set.Len()
	if !m.loaded || n == 0 {
		return hint{}
	}
	does, instead := text.Const("send to agent"), text.Concat(text.Const("copy "), m.count(n))
	if m.narrow() {
		does, instead = text.Const("send"), text.Const("copy")
	}
	if m.noAgent() {
		return m.hint(keymap.Copy, in, instead)
	}
	return m.hint(keymap.Send, in, m.tapWords(does, text.Concat(text.Const("tap again to send "), text.Int(n))))
}

// commentWords tell what the key for a comment does on the cursor's line.
func (m *model) commentWords() text.Line {
	if c, ok := m.diff.Chosen(); ok && m.current(m.sheet) {
		if b, there := m.page.At(c.From, c.To); there && !m.lost[b.ID] {
			return text.Const("edit comment")
		}
	}
	return text.Const("comment")
}

// writingHints are the keys while a comment is written. On a narrow screen the
// buttons of the box do what the others do.
func (m *model) writingHints() []hint {
	in := keymap.InText
	line := m.hint(keymap.NewLine, in, text.Const("newline"))
	if m.narrow() {
		return []hint{line}
	}
	return []hint{m.hint(keymap.Enter, in, text.Const("save")), line, m.hint(keymap.Escape, in, text.Const("cancel"))}
}

// linesHints are the keys while lines are chosen or the cursor is on a comment,
// and nil when neither is.
func (m *model) linesHints() []hint {
	in := keymap.InDiff
	c, _ := m.diff.Cursor()
	chosen, _ := m.diff.Chosen()
	_, sent := m.diff.OnSent()
	escape := func(what text.Line) hint { return m.hint(keymap.Escape, in, what) }
	moves := hint{key: text.Clean(m.moveKeys(keymap.Up, keymap.Down, in)).Line(), what: text.Const("move")}
	if moves.key.String() == "" {
		moves = hint{}
	}
	switch {
	case m.diff.AsksDelete():
		return []hint{m.hint(keymap.Delete, in, text.Const("delete")), escape(text.Const("keep"))}
	case sent:
		does := text.Const("fold")
		if m.diff.Folds() {
			does = text.Const("open")
		}
		return []hint{m.hint(keymap.Enter, in, does), m.hint(keymap.Delete, in, text.Const("dismiss")),
			moves, m.hint(keymap.KeyList, in, text.Const("all keys"))}
	case c.Comment != "" && m.narrow(): // the buttons of the box do the rest
		return []hint{moves}
	case c.Comment != "":
		return []hint{m.hint(keymap.Enter, in, text.Const("edit")), m.hint(keymap.Delete, in, text.Const("delete")),
			moves, m.hint(keymap.KeyList, in, text.Const("all keys"))}
	case chosen.How == diffpane.ByCursor:
		return nil
	}
	n := plural(chosen.Lines, text.Const(" line"), text.Const(" lines"))
	comment := m.hint(keymap.Comment, in, text.Concat(text.Const("comment on "), n))
	switch chosen.How {
	case diffpane.Stretched:
		var stretch hint
		k := m.settings.Keys
		if a, b := k.Hint(keymap.Down, in), k.Hint(keymap.Up, in); a != "" && b != "" {
			stretch = hint{key: text.Clean(a + "/" + b).Line(), what: text.Const("stretch")}
		}
		return []hint{stretch, comment, m.hint(keymap.Select, in, text.Const("clear")), escape(text.Const("clear"))}
	case diffpane.Added:
		return []hint{m.hint(keymap.SelectDown, in, text.Const("add line")), comment, escape(text.Const("clear"))}
	}
	return []hint{comment, escape(text.Const("clear"))}
}

// moveKeys are the keys that go back and on. The arrows are told when they do,
// since they say by themselves what they are for.
func (m *model) moveKeys(back, on keymap.Action, in keymap.Place) string {
	k := m.settings.Keys
	for _, pair := range [][3]string{{"up", "down", "↑↓"}, {"left", "right", "←→"}} {
		if slices.Contains(k.Live(back, in), pair[0]) && slices.Contains(k.Live(on, in), pair[1]) {
			return pair[2]
		}
	}
	a, b := k.Hint(on, in), k.Hint(back, in)
	if a == "" || b == "" {
		return ""
	}
	return a + "/" + b
}

// row is what the keys tell: of the popup, else the marks and the hints.
func (m *model) row() []hint {
	var hs []hint
	switch {
	case m.asking.what == askOpen:
		hs = []hint{m.openHint()}
	case m.over != nil:
		hs = m.over.hints()
	case m.writing():
		hs = m.writingHints()
	case m.bar != nil:
		hs = m.bar.hints()
	case m.asking.what == askQuit:
		drop := text.Concat(text.Const("drop "), plural(m.set.Len(), text.Const(" comment"), text.Const(" comments")), text.Const(" and quit"))
		hs = []hint{m.hint(keymap.QuitDiscard, keymap.InDiff, drop), m.hint(keymap.Escape, keymap.InDiff, text.Const("keep"))}
	default:
		hs = append(m.marks(), m.hints()...)
	}
	return slices.DeleteFunc(hs, func(h hint) bool { return h.what.String() == "" })
}

// labels are a hint as it is drawn.
func (m *model) labels(h hint) []draw.Label {
	ink := m.theme.Plain
	run := func(t text.Line, c color.Color, bold bool) draw.Label {
		return draw.Label{Run: draw.Run{Text: t, Style: draw.Style{Ink: c, Ground: ink.Ground, Bold: bold}}, Target: h.target}
	}
	what := text.Concat(text.Const(" "), h.what)
	if h.mark != nil {
		return []draw.Label{run(text.Concat(h.key, what), h.mark, true)}
	}
	return []draw.Label{run(h.key, ink.Text, true), run(what, ink.Faint, false)}
}

// messageRun is the message as it is drawn.
func (m *model) messageRun(t text.Line) draw.Run {
	return draw.Run{Text: t, Style: draw.Style{Ink: m.theme.Plain.Comment, Ground: m.theme.Plain.Ground, Bold: true}}
}

// keyLine is the last row: the marks and the hints, or a message in place of
// them all.
func (m *model) keyLine() (draw.Line, draw.Places) {
	ground := m.theme.Plain.Ground
	first := draw.Blank(1, ground)
	if m.message.shown() {
		l := m.pen.Fit(draw.Join(first, m.pen.Line(m.messageRun(m.message.text))), m.width, ground)
		return l, draw.Places{{W: m.width, H: 1, Target: messagePlace{}}}
	}
	var labels []draw.Label
	for _, h := range m.row() {
		if len(labels) > 0 {
			labels = append(labels, m.label(text.Const("  "), nil, false, ""))
		}
		labels = append(labels, m.labels(h)...)
	}
	l, places := m.pen.Labels(labels...)
	l, places = draw.Join(first, l), places.Move(1, 0)
	if news, at := m.pen.Labels(m.newsLabels()...); news.Width() > 0 && l.Width()+news.Width()+4 <= m.width {
		x := m.width - news.Width()
		l = draw.Join(l, draw.Blank(x-l.Width(), ground), news)
		places = append(places, at.Move(x, 0)...)
	}
	return m.pen.Fit(l, m.width, ground), places
}

type keyRow struct {
	line   draw.Line
	places draw.Places
}

// keyRows is keyLine for a narrow screen: as many rows as it takes, broken
// between the hints. A message has as many, so that the diff does not move, or
// messageRows when it would be cut in fewer. The
// panes have no frame there, so a rule above tells where they end. A screen of a
// few rows has none, for the diff to have the row.
func (m *model) keyRows() []keyRow {
	ground := m.theme.Plain.Ground
	first := draw.Blank(1, ground)
	room := m.width - 1
	rows := m.breakHints(m.row(), room)
	if m.asking.what == askOpen { // the link is to stay under the finger
		under := append(m.marks(), m.hints()...)
		if m.over != nil {
			under = m.over.hints()
		}
		for n := len(m.breakHints(under, room)); len(rows) < n; {
			rows = append(rows, nil)
		}
	}
	var joins []int
	if m.hasFileBar() {
		joins = m.fileBarJoins()
		rows = m.steadyKeys(rows, room)
	}
	var rule []keyRow
	if m.height >= leastRuled {
		rule = []keyRow{{line: m.rule(text.Const("┴"), joins)}}
	}
	var said []text.Line
	if m.message.shown() {
		said = m.pen.WrapWords(m.message.text, max(room, 1))
		rows = append(rows, make([][]draw.Label, max(min(len(said), messageRows)-len(rows), 0))...)
	}
	out := make([]keyRow, len(rows))
	if m.message.shown() {
		for i := range out {
			var t text.Line
			if i < len(said) {
				t = said[i]
			}
			if i == len(out)-1 && len(said) > len(out) {
				t = m.cut(text.Concat(t, text.Const(" …")), room)
			}
			out[i] = keyRow{m.pen.Fit(draw.Join(first, m.pen.Line(m.messageRun(t))), m.width, ground),
				draw.Places{{W: m.width, H: 1, Target: messagePlace{}}}}
		}
		return append(rule, out...)
	}
	for i, r := range rows {
		l, places := m.pen.Labels(r...)
		out[i] = keyRow{m.pen.Fit(draw.Join(first, l), m.width, ground), places.Move(1, 0)}
	}
	return append(rule, out...)
}

// breakHints are the hints in rows of so many cells.
func (m *model) breakHints(hs []hint, room int) [][]draw.Label {
	var rows [][]draw.Label
	used := 0
	for _, h := range hs {
		if h.what.String() == "" {
			continue
		}
		labels := m.labels(h)
		l, _ := m.pen.Labels(labels...)
		apart := m.label(text.Const(" · "), m.theme.Plain.Faint, false, "")
		gap := m.pen.Width(apart.Text)
		if used == 0 || used+gap+l.Width() > room {
			rows, used = append(rows, nil), 0
		} else {
			labels = append([]draw.Label{apart}, labels...)
			used += gap
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], labels...)
		used += l.Width()
	}
	return rows
}
