package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keyhelp"
	"github.com/babarot/rexiew/internal/tui/keymap"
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
	// wheel is what the wheel turns with the mouse at one of its places.
	wheel(target any) wheeled
	// widest is how many columns it takes, with its frame, where the screen has
	// them, and need how many rows there are to show in w columns inside of the
	// frame. Where it is follows from them, see framedPopup, and arrange gives it
	// the size that it got there.
	widest() int
	need(w int) int
	arrange(w, h int)
	view() (title []draw.Run, lines []draw.Line, places draw.Places)
}

// everyRow is the need of a popup that is as high as it may be, whatever it shows.
const everyRow = 1 << 20

// placer is a popup that is not where the others are, on a screen that has rows
// above the keys, or not on every screen: it is there only when ok. Nothing keeps it
// from the edges of the screen then, so on a wide screen only those that
// TestPopupsLeaveRoom names may do so.
type placer interface {
	place(rows int) (at area, ok bool)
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
	if m.asking.what == askOpen { // the link was in it
		m.asking = question{}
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

// popupRows are the rows a popup can take: all above the keys, but for the list of
// the files, which has the file bar below it.
func (m *model) popupRows(p popup) int {
	l := m.layout()
	rows := m.height - l.keys
	if isFiles(p) {
		rows -= l.files
	}
	return max(rows, 0)
}

// framedPopup is the frame of the popup that is open: in the middle, and no higher
// than centered lets it be, unless it is a placer.
func (m *model) framedPopup() area {
	rows := m.popupRows(m.over)
	if p, ok := m.over.(placer); ok {
		if at, ok := p.place(rows); ok {
			return at
		}
	}
	w := m.over.widest()
	return m.centered(rows, w, m.over.need(max(m.centered(rows, w, 1).w-2, 0)))
}

// lay puts the popup over the screen, down to the keys: those are the keys of
// the popup, and can be pressed, as can the file bar below the list of the files. The rest is drawn faint, so that only the
// popup has colors, but for that of the settings, which are tried to see what they
// do. Nothing in it can be pressed.
func (m *model) lay(under picture) picture {
	rows := min(m.popupRows(m.over), len(under.lines))
	at := m.framedPopup()
	ink := m.theme.Plain
	_, clear := m.over.(*settingsPopup)
	title, inside, places := m.over.view()
	box, _ := m.pen.Frame(draw.Frame{Shape: m.shape(), Edge: draw.Style{Ink: ink.Frame, Ground: ink.Ground}, Title: title}, at.w, at.h, inside)
	for i, l := range under.lines[:rows] {
		if !clear {
			runs := slices.Clone(l.Runs())
			for j := range runs {
				runs[j].Style = draw.Style{Ink: ink.Faint, Ground: ink.Ground, Italic: runs[j].Italic}
			}
			l = m.pen.Line(runs...)
		}
		if y := i - at.y; y >= 0 && y < len(box) {
			l = m.pen.Fit(draw.Join(m.clip(l, 0, at.x), box[y], m.clip(l, at.x+at.w, m.width)), m.width, ink.Ground)
		}
		under.lines[i] = l
	}
	if m.hasFileBar() && !m.overFiles() && at.y+at.h >= rows && rows < len(under.lines) {
		under.lines[rows] = m.rule(text.Const("─"), nil) // the box is over what it would join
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

// sideList is the list beside the text, of the files or of the PR tab, for its
// popup.
type sideList interface {
	move(a keymap.Action)
	enter() tea.Cmd
	press(h draw.Hit) (cmd tea.Cmd, bar bool)
	wheel(target any) wheeled
	rows() int
	arrange(w, h int)
	view() (title []draw.Run, lines []draw.Line, places draw.Places)
}

// listPopup is that list on a narrow screen. It is the same list as the pane of a
// wide one.
type listPopup struct {
	m *model
	sideList
}

func (p listPopup) keys() keymap.Place { return keymap.InList }

func (p listPopup) hints() []hint {
	return []hint{p.m.hint(keymap.Escape, p.keys(), text.Const("close"))}
}

func (p listPopup) do(a keymap.Action) tea.Cmd {
	switch a {
	case keymap.Escape, keymap.Quit, keymap.ListHide:
		p.m.closePopup()
	case keymap.Enter:
		return p.enter()
	case keymap.Search, keymap.Find, keymap.GotoLine, keymap.BasePick, keymap.Comment: // what is typed next is for those
		p.m.closePopup()
		return p.m.do(a)
	case keymap.NextFile, keymap.PrevFile:
		if isFiles(p) {
			return p.toFile(a)
		}
	default:
		p.move(a)
	}
	return nil
}

func (p listPopup) widest() int { return p.m.width }

func (p listPopup) need(int) int { return p.rows() }

// place is right above the file bar, and without one a quarter down the text, where
// a thumb reaches.
func (p listPopup) place(rows int) (area, bool) {
	if isFiles(p) && p.m.hasFileBar() {
		h := min(p.rows()+2, max(rows-1, 0))
		return area{0, rows - h, p.m.width, h}, true
	}
	const header = 2
	room := max(rows-header, 0)
	y := room / 4
	return area{0, header + y, p.m.width, min(p.rows()+2, room-y)}, true
}

// arrangeList gives a list its size on a narrow screen.
func (m *model) arrangeList(p listPopup) {
	at, _ := p.place(m.popupRows(p))
	p.arrange(at.w-2, at.h-2)
}

// keysPopup is the list of keys.
type keysPopup struct {
	m      *model
	help   *keyhelp.Popup
	from   keymap.Place
	narrow bool // as it was made
}

func (m *model) openKeys() tea.Cmd {
	p := &keysPopup{m: m, from: keymap.InDiff, narrow: m.narrow()}
	if m.listFocused() {
		p.from = keymap.InList
	}
	p.help = keyhelp.New(m.theme, p.told())
	p.help.SetPen(m.pen)
	m.openPopup(p)
	return m.readReleases()
}

// refresh has the list be as one that was made now, but for what is folded and
// where it is scrolled to.
func (p *keysPopup) refresh() {
	p.narrow = p.m.narrow()
	p.help.SetTheme(p.m.theme)
	p.help.SetPen(p.m.pen)
	p.help.SetKeys(p.told())
}

// told is what the list of keys is made from.
func (p *keysPopup) told() keyhelp.Keys {
	k := keyhelp.Keys{Map: p.m.settings.Keys, Exists: p.m.exists, Problems: p.m.settings.problems,
		From: p.from, Narrow: p.m.narrow(), Pull: p.m.pr.open, Version: p.m.version}
	k.News, k.How = p.m.newerWords()
	return k
}

func (p *keysPopup) keys() keymap.Place { return keymap.InKeyList }

func (p *keysPopup) hints() []hint {
	out := []hint{p.m.hint(keymap.Escape, p.keys(), text.Const("close"))}
	if p.m.narrow() {
		return out
	}
	if k := p.m.moveKeys(keymap.Up, keymap.Down, p.keys()); k != "" {
		out = slices.Insert(out, 0, hint{key: text.Clean(k).Line(), what: text.Const("scroll")},
			p.m.hint(keymap.FoldSection, p.keys(), text.Const("fold")),
			p.m.hint(keymap.WhatsNew, p.keys(), text.Const("what's new")))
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
	case keymap.WhatsNew:
		return p.openNotes()
	}
	return nil
}

func (p *keysPopup) press(h draw.Hit) (tea.Cmd, bool) {
	did := p.help.Press(h)
	if did == keyhelp.Asked {
		return p.openNotes(), false
	}
	return nil, did == keyhelp.Scrolled
}

func (p *keysPopup) wheel(any) wheeled { return scrolling(p.help.Scroll) }

func (p *keysPopup) widest() int { return keyhelp.Width }

// need is all there is, so that the box stays where it is when a section is folded
// or the release notes come.
func (p *keysPopup) need(int) int { return everyRow }

// place is all of a narrow screen.
func (p *keysPopup) place(rows int) (area, bool) {
	return area{0, 1, p.m.width, max(rows-1, 0)}, p.m.narrow()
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
