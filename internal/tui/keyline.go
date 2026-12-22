package tui

import (
	"image/color"
	"slices"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// hint tells what a key does, and does it when it is pressed. A mark is a hint
// of something wrong.
type hint struct {
	key, what text.Line
	target    any // nil when it stands for several keys
	mark      bool
}

// marks are what stays wrong until something is done about it.
func (m *model) marks() []hint {
	var out []hint
	dot := text.Const("●")
	if n := m.problems.Errors(); n > 0 {
		errs := text.Const(" errors")
		if n == 1 {
			errs = text.Const(" error")
		}
		out = append(out, hint{dot, text.Concat(text.Const("config: "), text.Int(n), errs), configPlace{}, true})
	}
	if m.behind() {
		out = append(out, hint{dot, text.Const("not up to date"), keymap.Refresh, true})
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
// stands there; every other key is in the list of keys.
func (m *model) hints() []hint {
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
	switch c, _ := m.diff.Cursor(); {
	case blank:
		if m.state == nil && m.err != nil {
			add(keymap.Refresh, text.Const("try again"))
		}
	case m.narrow():
		add(keymap.ListHide, text.Const("files"))
	default:
		switch {
		case in == keymap.InList:
			add(keymap.Focus, text.Const("diff pane"))
		case m.hasList():
			add(keymap.Focus, text.Const("list pane"))
		}
		if in == keymap.InDiff && c.Folded > 0 {
			add(keymap.Enter, text.Const("open"))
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
	if m.narrow() {
		add(keymap.KeyList, text.Const("keys"))
	} else {
		add(keymap.KeyList, text.Const("all keys"))
	}
	add(keymap.Quit, text.Const("quit"))
	return out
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
	hs := append(m.marks(), m.hints()...)
	if m.over != nil {
		hs = m.over.hints()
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
	if h.mark {
		return []draw.Label{run(text.Concat(h.key, what), ink.Deleted, true)}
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
		labels = append(labels, m.labels(h)...)
		labels = append(labels, m.label(text.Const("  "), nil, false, ""))
	}
	l, places := m.pen.Labels(labels...)
	return m.pen.Fit(draw.Join(first, l), m.width, ground), places.Move(1, 0)
}

type keyRow struct {
	line   draw.Line
	places draw.Places
}

// keyRows is keyLine for a narrow screen: as many rows as it takes, broken
// between the hints. A message has as many, so that the diff does not move.
func (m *model) keyRows() []keyRow {
	ground := m.theme.Plain.Ground
	first := draw.Blank(1, ground)
	room := m.width - 1
	var rows [][]draw.Label
	used := 0
	for _, h := range m.row() {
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
	out := make([]keyRow, len(rows))
	if m.message.shown() {
		said := m.pen.WrapWords(m.message.text, max(room, 1))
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
		return out
	}
	for i, r := range rows {
		l, places := m.pen.Labels(r...)
		out[i] = keyRow{m.pen.Fit(draw.Join(first, l), m.width, ground), places.Move(1, 0)}
	}
	return out
}
