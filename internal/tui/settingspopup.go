package tui

import (
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

const settingsWidth = 56

// settingsPopup is where the settings are tried and saved. It stands beside what
// it changes, which stays as it is, for one to see what a value does.
type settingsPopup struct {
	m *model
	pickList
	width, height int
	// refused is why the file cannot be written, while the popup tells that. It
	// was to be edited then, or else saved, and the popup shows what to put in it
	// by hand. top is the first row of that in sight.
	refused *config.Unwritable
	editing bool
	top     int
}

// What can be pressed in it, besides a row and an action.
type stepTarget struct{ n, by int }

func (m *model) openSettings() {
	p := &settingsPopup{m: m}
	p.set(len(offered()), 0)
	m.openPopup(p)
}

// refuse has the popup tell why the file cannot be written.
func (p *settingsPopup) refuse(u *config.Unwritable, editing bool) {
	p.refused, p.editing, p.top = u, editing, 0
}

func (p *settingsPopup) keys() keymap.Place { return keymap.InSettings }

func (p *settingsPopup) hints() []hint {
	m, in := p.m, p.keys()
	if p.refused != nil {
		back := m.hint(keymap.Escape, in, text.Const("back"))
		if p.editing {
			return []hint{back}
		}
		return []hint{m.hint(keymap.Copy, in, text.Const("copy")), back}
	}
	esc := m.hint(keymap.Escape, in, text.Const("close"))
	if m.narrow() {
		return []hint{esc}
	}
	var out []hint
	if k := m.moveKeys(keymap.Up, keymap.Down, in); k != "" {
		out = append(out, hint{key: text.Clean(k).Line(), what: text.Const("move")})
	}
	return append(out, hint{key: text.Clean(m.moveKeys(keymap.ScrollLeft, keymap.ScrollRight, in)).Line(), what: text.Const("change")},
		m.hint(keymap.SaveSettings, in, text.Const("save")), m.hint(keymap.RevertSettings, in, text.Const("revert")),
		m.hint(keymap.EditConfig, in, text.Const("edit file")), esc)
}

func (p *settingsPopup) do(a keymap.Action) tea.Cmd {
	if p.refused != nil {
		switch a {
		case keymap.Escape, keymap.Quit:
			p.refused, p.editing = nil, false
		case keymap.Copy:
			if !p.editing {
				return p.copy()
			}
		case keymap.Down:
			p.scroll(1)
		case keymap.Up:
			p.scroll(-1)
		}
		return nil
	}
	switch a {
	case keymap.Escape, keymap.Quit, keymap.Settings:
		p.m.closePopup()
	case keymap.ScrollLeft:
		return p.step(p.at, -1)
	case keymap.ScrollRight, keymap.Enter:
		return p.step(p.at, 1)
	case keymap.SaveSettings:
		return p.save()
	case keymap.RevertSettings:
		return p.m.revertSettings()
	case keymap.EditConfig:
		return p.edit()
	default:
		move(p, a)
	}
	return nil
}

// step tries the value after that of row n, or before it. After the last one
// comes the first.
func (p *settingsPopup) step(n, by int) tea.Cmd {
	p.goTo(n)
	d := offered()[n]
	v := d.Get(p.m.settings.Settings)
	if on, ok := v.(bool); ok {
		return p.m.try(d, !on)
	}
	i := slices.IndexFunc(d.Values, func(s string) bool { return s == v })
	return p.m.try(d, d.Values[(i+by+len(d.Values))%len(d.Values)])
}

// copy copies what to put in the file.
func (p *settingsPopup) copy() tea.Cmd {
	p.m.closePopup()
	return tea.Batch(tea.SetClipboard(config.Fragment(p.m.settings.unsaved())),
		p.m.say(text.Const("copied; until it is in config.toml, these settings last until rexiew quits")))
}

func (p *settingsPopup) press(h draw.Hit) (tea.Cmd, bool) {
	switch t := h.Target.(type) {
	case keymap.Action:
		return p.do(t), false
	case pickTarget:
		p.goTo(t.n)
	case stepTarget:
		return p.step(t.n, t.by), false
	}
	return nil, false
}

func (p *settingsPopup) wheel(target any) wheeled {
	if p.refused != nil {
		return scrolling(p.scroll)
	}
	return p.pickList.wheel(target)
}

// scroll is for what is to be put in by hand.
func (p *settingsPopup) scroll(n int) {
	p.top = max(min(p.top+n, len(p.byHand(p.width))-p.handRows()), 0)
}

func (p *settingsPopup) widest() int { return settingsWidth }

// place is at the right, or at the bottom of a narrow screen, so that what the
// settings change is in sight.
func (p *settingsPopup) place(rows int) (area, bool) {
	if p.m.narrow() {
		h := max(min(p.need(p.m.width-2)+2, rows-1), 0)
		return area{0, rows - h, p.m.width, h}, true
	}
	w, y := p.widest(), min(p.m.layout().header, rows)
	return area{p.m.width - w - 1, y, w, min(p.need(w-2)+2, rows-y)}, true
}

// need is how many rows all of it has.
func (p *settingsPopup) need(w int) int {
	if p.refused != nil {
		return len(p.byHand(w)) + len(p.foot())
	}
	return len(p.mistakes(w)) + p.n + len(p.foot())
}

func (p *settingsPopup) arrange(w, h int) {
	p.width, p.height = max(w, 0), max(h, 0)
	if !p.editing && len(p.m.settings.unsaved()) == 0 {
		p.refused = nil // the file has them by now
	}
	p.size(p.height - len(p.shownFoot()) - len(p.shownMistakes()))
	p.scrollHand()
}

// scrollHand keeps what is to be put in by hand in sight.
func (p *settingsPopup) scrollHand() {
	if p.refused != nil {
		p.scroll(0)
	}
}

// foot is what is below the rows. A popup that has too little room for the rows
// has the buttons alone, which are its last row.
func (p *settingsPopup) foot() []draw.Line {
	if p.refused != nil && p.editing {
		return []draw.Line{{}, {}}
	}
	if p.refused != nil {
		return []draw.Line{{}, p.m.noteRow(text.Const("Until then they last until rexiew quits.")), {}, {}}
	}
	note := text.Const("Values apply as you change them.")
	if n := len(p.m.settings.unsaved()); n > 0 {
		note = text.Concat(settingsOf(n), text.Const(" not saved."))
	}
	return []draw.Line{{}, p.m.noteRow(note), p.m.noteRow(text.Const("Keys and the rest are in config.toml.")), {}, {}}
}

// rest is how high the rest is.
func (p *settingsPopup) rest() int {
	if p.refused != nil {
		return len(p.byHand(p.width))
	}
	return p.n + len(p.mistakes(p.width))
}

func (p *settingsPopup) shownFoot() []draw.Line {
	foot := p.foot()
	if p.height < p.rest()+len(foot) {
		return foot[min(len(foot)-1, max(p.rest()+len(foot)-p.height, 0)):]
	}
	return foot
}

func (p *settingsPopup) handRows() int { return max(p.height-len(p.shownFoot()), 0) }

// mistakes are what is wrong in the config file.
func (p *settingsPopup) mistakes(w int) []draw.Line {
	m := p.m
	n := m.settings.problems.Errors()
	if n == 0 {
		return nil
	}
	red := draw.Style{Ink: m.theme.Plain.Deleted, Ground: m.theme.Plain.Ground}
	head, tail := red, text.Const(" errors; these are not used:")
	head.Bold = true
	if n == 1 {
		tail = text.Const(" error; this is not used:")
	}
	out := p.wrapped(w, head, text.Line{}, text.Concat(text.Const("config.toml has "), text.Int(n), tail))
	for _, e := range m.settings.problems {
		if !e.Warning {
			out = append(out, p.wrapped(w, red, text.Const("• "), text.Clean(e.Message()).Line())...)
		}
	}
	return append(out, draw.Line{})
}

// shownMistakes are as many of them as leave half of the room to the rows.
func (p *settingsPopup) shownMistakes() []draw.Line {
	all := p.mistakes(p.width)
	room := p.height - len(p.shownFoot())
	room = max(room-p.n, room/2, 0)
	if len(all) <= room {
		return all
	}
	if room == 0 {
		return nil
	}
	return append(slices.Clone(all[:room-1]), p.m.noteRow(text.Const("… rexiew config check tells all")))
}

// wrapped is t in rows of a popup, w wide inside, after a mark that the rows
// below the first one leave room for.
func (p *settingsPopup) wrapped(w int, s draw.Style, mark, t text.Line) []draw.Line {
	m := p.m
	var out []draw.Line
	for i, l := range m.pen.WrapWords(t, max(w-2-m.pen.Width(mark), 1)) {
		lead := mark
		if i > 0 {
			lead = text.Const(" ").Repeat(m.pen.Width(mark))
		}
		out = append(out, m.padded(m.pen.Line(draw.Run{Text: text.Concat(lead, l), Style: s}), w))
	}
	return out
}

// byHand is what the popup tells when the file cannot be written: why, and what
// to do instead.
func (p *settingsPopup) byHand(w int) []draw.Line {
	in := p.m.theme.Plain
	plain := draw.Style{Ink: in.Text, Ground: in.Ground}
	faint, table, value := plain, plain, plain
	faint.Ink, table.Ink, value.Ink = in.Faint, in.Name, in.Comment
	what := text.Const("Put these in it by hand:")
	if errors.Is(p.refused.Err, config.ErrNix) {
		what = text.Const("Put these in your Nix config:")
	}
	out := p.wrapped(w, plain, text.Line{}, text.Concat(text.Const("config.toml cannot be written: "),
		text.Clean(p.refused.Err.Error()).Line(), text.Const(".")))
	out = append(out, p.wrapped(w, faint, text.Line{}, text.Name(p.refused.Path))...)
	if p.editing {
		if errors.Is(p.refused.Err, config.ErrNix) {
			out = append(append(out, draw.Line{}), p.wrapped(w, plain, text.Line{}, text.Const("Change it in your Nix config. What can be set there:"))...)
			out = append(out, p.wrapped(w, value, text.Const("  "), text.Const("rexiew config reference"))...)
		}
		return out
	}
	out = append(append(out, draw.Line{}), p.wrapped(w, plain, text.Line{}, what)...)
	for l := range strings.Lines(strings.TrimSpace(config.Fragment(p.m.settings.unsaved()))) {
		s := value
		if strings.HasPrefix(l, "[") {
			s = table
		}
		out = append(out, p.wrapped(w, s, text.Const("  "), text.Clean(l).Line())...)
	}
	return out
}

func (p *settingsPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	m := p.m
	foot := p.shownFoot()
	title := text.Const("settings")
	var out []draw.Line
	var places draw.Places
	if p.refused != nil {
		title = text.Const("save settings")
		if p.editing {
			title = text.Const("edit config.toml")
		}
		all, room := p.byHand(p.width), p.handRows()
		top := min(p.top, len(all))
		out = slices.Clone(all[top:min(top+room, len(all))])
	} else {
		out = slices.Clone(p.shownMistakes())
		var rows []draw.Line
		rows, places = p.rowsInSight(len(out))
		out = append(out, rows...)
	}
	out = append(out, foot...)
	if len(foot) > 0 && len(out) > 0 {
		l, at := p.buttons()
		out[len(out)-1] = l
		places = append(places, at.Move(0, len(out)-1)...)
	}
	return m.popupTitle(title), out, places
}

func (p *settingsPopup) rowsInSight(y int) ([]draw.Line, draw.Places) {
	all := offered()
	var steps draw.Places
	lines, places := p.m.viewPicks(&p.pickList, p.width, y, func(n int) draw.Line {
		l, at := p.row(all[n], n)
		steps = append(steps, at.Move(0, y+n-p.sight.Top)...)
		return l
	}, p.m.faintRow)
	return lines, append(places, steps...) // the values are over their rows
}

// row is a setting with its value.
func (p *settingsPopup) row(d config.Setting, n int) (draw.Line, draw.Places) {
	m := p.m
	on, mark := m.rowOn(n == p.at)
	style := func(ink draw.Style) draw.Style { ink.Ground = on.Ground; return ink }
	faint := style(draw.Style{Ink: on.Faint})
	name, value, dot := faint, style(draw.Style{Ink: on.Text, Bold: true}), text.Const("  ")
	if n == p.at {
		name = value
	}
	if d.Get(m.settings.Settings) != d.Get(m.settings.file) {
		value.Ink, dot = on.Modified, text.Const("● ")
	}
	left := []draw.Run{{Text: mark, Style: style(draw.Style{Ink: on.Frame, Bold: true})},
		{Text: dot, Style: style(draw.Style{Ink: on.Modified})}, {Text: text.Clean(d.Name).Line(), Style: name}}
	if m.narrow() && wideOnly(d.Name) {
		italic := faint
		italic.Italic = true
		left = append(left, draw.Run{Text: text.Const("  wide only"), Style: italic})
	}
	right, at := m.pen.Labels(draw.Label{Run: draw.Run{Text: text.Const("‹ "), Style: faint}, Target: stepTarget{n, -1}},
		draw.Label{Run: draw.Run{Text: valueName(d.Get(m.settings.Settings)), Style: value}, Target: stepTarget{n, 1}},
		draw.Label{Run: draw.Run{Text: text.Const(" ›"), Style: faint}, Target: stepTarget{n, 1}})
	room := max(p.width-2, 0)
	l := m.pen.Fit(m.pen.Line(left...), max(room-right.Width(), 0), on.Ground)
	x := l.Width()
	return m.padded(m.pen.Fit(draw.Join(l, right), room, on.Ground), p.width), within(at.Move(1+x, 0), p.width-1)
}

// within leaves out the places that are not before column w.
func within(places draw.Places, w int) draw.Places {
	return slices.DeleteFunc(places, func(p draw.Place) bool { return p.X+p.W > w })
}

// wideOnly reports whether a setting is for what a narrow screen has not. It can
// be changed there all the same: the file is for every screen.
func wideOnly(name string) bool {
	return name == "diff.view" || name == "panes.frame" || name == "file_list.position" || name == "pr_info.position"
}

// valueName is a value as the popup shows it.
func valueName(v any) text.Line {
	switch v {
	case true:
		return text.Const("on")
	case false:
		return text.Const("off")
	}
	s, _ := v.(string)
	return text.Clean(s).Line()
}

// buttons are the last row.
func (p *settingsPopup) buttons() (draw.Line, draw.Places) {
	m, t := p.m, p.m.theme
	var left []draw.Label
	if !p.editing {
		left = append(left, draw.Button(text.Const("copy"), t.ButtonMain, keymap.Copy))
	}
	last := text.Const("back")
	if p.refused == nil {
		save, revert := t.ButtonMain, t.Button
		if len(m.settings.unsaved()) == 0 {
			save, revert = t.ButtonFaint, t.ButtonFaint
		}
		left = []draw.Label{draw.Button(text.Const("save"), save, keymap.SaveSettings), m.label(text.Const(" "), nil, false, ""),
			draw.Button(text.Const("revert"), revert, keymap.RevertSettings)}
		// On a phone an editor is hard to use, and to get out of when it was opened
		// by mistake. The key works all the same: a pane beside others can be as
		// narrow, with a keyboard.
		if !m.narrow() {
			left = append(left, m.label(text.Const(" "), nil, false, ""), draw.Button(text.Const("edit"), t.Button, keymap.EditConfig))
		}
		last = text.Const("close")
	}
	l, places := m.pen.Labels(left...)
	r, at := m.pen.Labels(draw.Button(last, t.Button, keymap.Escape))
	gap := draw.Blank(max(p.width-2-l.Width()-r.Width(), 1), t.Plain.Ground)
	x := l.Width() + gap.Width()
	return m.padded(m.pen.Fit(draw.Join(l, gap, r), max(p.width-2, 0), t.Plain.Ground), p.width),
		within(append(places, at.Move(x, 0)...).Move(1, 0), p.width-1)
}
