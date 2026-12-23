package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keyhelp"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/listpane"
)

// popup is a box over the panes. While one is open it has all the keys and
// the mouse.
type popup interface {
	// keys is where its keys are looked up, and hints what the row of keys
	// tells of them.
	keys() keymap.Place
	hints() []hint
	do(a keymap.Action) tea.Cmd
	// press reports whether it was on the scrollbar.
	press(h draw.Hit) (cmd tea.Cmd, bar bool)
	scroll(rows int)
	// place is where it is, with its frame, on a screen that has rows above
	// the keys, and arrange gives it its size inside of the frame.
	place(rows int) area
	arrange(w, h int)
	view() (title []draw.Run, lines []draw.Line, places draw.Places)
}

// openPopup has p in place of the popup that is open, and closePopup none. Nothing
// else changes model.over.
func (m *model) openPopup(p popup) {
	m.closePopup()
	m.over = p
}

func (m *model) closePopup() {
	if p, ok := m.over.(*searchPopup); ok {
		p.end()
	}
	m.over = nil
}

// writer is a popup that has a line to write in, which gets what is typed, or
// the bar below the diff.
type writer interface {
	insert(s string) tea.Cmd
	// key is a key that writes nothing, and is no action of the popup.
	key(name string) tea.Cmd
	// cursor is where the terminal's cursor is to be, from the top left corner
	// of what is inside of the frame.
	cursor() draw.Point
}

// typesInto is what gets the text that is typed now, besides a comment, or nil.
func (m *model) typesInto() writer {
	if w, ok := m.over.(writer); ok {
		return w
	}
	if m.over == nil && m.bar != nil {
		return m.bar
	}
	return nil
}

// typeInto is a key press while w is open.
func (m *model) typeInto(w writer, k tea.Key) tea.Cmd {
	m.hush()
	if k = shifted(k); k.Text != "" {
		return w.insert(k.Text)
	}
	return m.controlOf(w, k.Keystroke())
}

func (m *model) controlOf(w writer, name string) tea.Cmd {
	if a, ok := m.lookup(name); ok {
		return m.do(a)
	}
	return w.key(name)
}

// popupRows are the rows a popup can take: all above the keys.
func (m *model) popupRows() int { return max(m.height-m.layout().keys, 0) }

// framedPopup is the frame of the popup that is open.
func (m *model) framedPopup() area { return m.over.place(m.popupRows()) }

// lay puts the popup over the screen, down to the keys: those are the keys of
// the popup, and can be pressed. The rest is drawn faint, so that only the
// popup has colors, and nothing in it can be pressed.
func (m *model) lay(under picture) picture {
	rows := min(m.popupRows(), len(under.lines))
	at := m.framedPopup()
	ink := m.theme.Plain
	title, inside, places := m.over.view()
	box, _ := m.pen.Frame(draw.Frame{Shape: m.shape(), Edge: draw.Style{Ink: ink.Frame, Ground: ink.Ground}, Title: title}, at.w, at.h, inside)
	for i, l := range under.lines[:rows] {
		runs := slices.Clone(l.Runs())
		for j := range runs {
			runs[j].Style = draw.Style{Ink: ink.Faint, Ground: ink.Ground, Italic: runs[j].Italic}
		}
		l = m.pen.Line(runs...)
		if y := i - at.y; y >= 0 && y < len(box) {
			l = m.pen.Fit(draw.Join(m.clip(l, 0, at.x), box[y], m.clip(l, at.x+at.w, m.width)), m.width, ink.Ground)
		}
		under.lines[i] = l
	}
	under.places = slices.DeleteFunc(under.places, func(p draw.Place) bool { return p.Y < rows })
	under.places = append(under.places, draw.Place{X: at.x, Y: at.y, W: at.w, H: min(at.h, rows-at.y), Target: popupPlace{}})
	under.add(places, at.x+1, at.y+1, func(t any) any { return popupPlace{t} })
	return under
}

// clip is the part of l from one column up to another. Half of a wide
// character is left blank.
func (m *model) clip(l draw.Line, from, to int) draw.Line {
	var out []draw.Line
	x := 0
	for _, r := range l.Runs() {
		w := m.pen.Width(r.Text)
		if a, b := max(from-x, 0), min(to-x, w); a < b {
			p := m.pen.Part(r.Text, a, b)
			part := draw.Join(draw.Blank(p.Lead, r.Ground), m.pen.Line(draw.Run{Text: r.Text.Slice(p.Start, p.End), Style: r.Style}))
			out = append(out, part, draw.Blank(b-a-part.Width(), r.Ground))
		}
		x += w
	}
	return draw.Join(out...)
}

// filesPopup is the list of files on a narrow screen. It is the same list as
// the pane of a wide one.
type filesPopup struct{ m *model }

func (m *model) openFiles() {
	m.openPopup(filesPopup{m})
	m.arrange()
	m.list.ToShown()
}

func (p filesPopup) keys() keymap.Place { return keymap.InList }

func (p filesPopup) hints() []hint {
	return []hint{p.m.hint(keymap.Escape, p.keys(), text.Const("close"))}
}

func (p filesPopup) do(a keymap.Action) tea.Cmd {
	switch a {
	case keymap.Escape, keymap.Quit, keymap.ListHide:
		p.m.closePopup()
	case keymap.Enter:
		return p.m.afterList(p.m.list.Enter(), true)
	case keymap.Search, keymap.Find, keymap.GotoLine, keymap.BasePick, keymap.Comment: // what is typed next is for those
		p.m.closePopup()
		return p.m.do(a)
	default:
		move(p.m.list, a)
	}
	return nil
}

func (p filesPopup) press(h draw.Hit) (tea.Cmd, bool) {
	did := p.m.list.Press(h)
	return p.m.afterList(did, false), did == listpane.Scrolled
}

func (p filesPopup) scroll(n int) { p.m.list.Scroll(n) }

// place is a quarter down the diff, where a thumb reaches.
func (p filesPopup) place(rows int) area {
	const header = 2
	room := max(rows-header, 0)
	y := room / 4
	return area{0, header + y, p.m.width, min(p.m.list.Rows()+2, room-y)}
}

func (p filesPopup) arrange(w, h int) { p.m.list.SetSize(w, h, true) }

func (p filesPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	v := p.m.list.View()
	return p.m.list.Title(), v.Lines, v.Places
}

// keysPopup is the list of keys.
type keysPopup struct {
	m      *model
	help   *keyhelp.Popup
	from   keymap.Place
	narrow bool // as it was made
}

func (m *model) openKeys() {
	p := &keysPopup{m: m, from: keymap.InDiff, narrow: m.narrow()}
	if m.listFocused() {
		p.from = keymap.InList
	}
	p.help = keyhelp.New(m.theme, p.told())
	p.help.SetPen(m.pen)
	m.openPopup(p)
}

// told is what the list of keys is made from.
func (p *keysPopup) told() keyhelp.Keys {
	return keyhelp.Keys{Map: p.m.settings.Keys, Exists: p.m.exists, Problems: p.m.problems,
		From: p.from, Narrow: p.m.narrow(), Version: p.m.version}
}

func (p *keysPopup) keys() keymap.Place { return keymap.InKeyList }

func (p *keysPopup) hints() []hint {
	out := []hint{p.m.hint(keymap.Escape, p.keys(), text.Const("close"))}
	if p.m.narrow() {
		return out
	}
	if k := p.m.moveKeys(keymap.Up, keymap.Down, p.keys()); k != "" {
		out = slices.Insert(out, 0, hint{key: text.Clean(k).Line(), what: text.Const("scroll")},
			p.m.hint(keymap.FoldSection, p.keys(), text.Const("fold")))
	}
	return out
}

func (p *keysPopup) do(a keymap.Action) tea.Cmd {
	switch a {
	case keymap.Escape, keymap.Quit, keymap.KeyList:
		p.m.closePopup()
	case keymap.Down:
		p.help.Scroll(1)
	case keymap.Up:
		p.help.Scroll(-1)
	case keymap.PageDown, keymap.ScrollPage:
		p.help.Page(1)
	case keymap.PageUp:
		p.help.Page(-1)
	case keymap.HalfDown:
		p.help.HalfPage(1)
	case keymap.HalfUp:
		p.help.HalfPage(-1)
	case keymap.FoldSection, keymap.Enter:
		p.help.Fold()
	}
	return nil
}

func (p *keysPopup) press(h draw.Hit) (tea.Cmd, bool) {
	return nil, p.help.Press(h) == keyhelp.Scrolled
}

func (p *keysPopup) scroll(n int) { p.help.Scroll(n) }

func (p *keysPopup) place(rows int) area {
	if p.m.narrow() {
		return area{0, 1, p.m.width, max(rows-1, 0)}
	}
	w := min(keyhelp.Width, p.m.width)
	return area{(p.m.width - w) / 2, 1, w, max(rows-2, 0)}
}

func (p *keysPopup) arrange(w, h int) {
	if n := p.m.narrow(); n != p.narrow {
		p.narrow = n
		p.help.SetKeys(p.told())
	}
	p.help.SetSize(w, h)
}

func (p *keysPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	v := p.help.View()
	return p.help.Title(), v.Lines, v.Places
}
