package tui

import (
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// bar is the line to write in at the bottom of the diff: words to find in the
// file, or the number of a line to go to. The lines above it stay in sight, and
// the mouse works in them.
type bar struct {
	m *model
	entry
	line  bool // for the number of a line
	width int
	// at is where the text starts, and room how many cells it has.
	at, room int
}

const (
	maxWords   = 1 << 10 // of what one searches for, in bytes
	maxNumeral = 18      // digits
)

// barPlace is the bar, in which the mouse puts the cursor.
type barPlace struct{}

// seeking is what one looks for in a file.
type seeking struct {
	bar *bar // nil while there is none
	// words are what was looked for last in a file, to begin with the next
	// time.
	words string
}

// openBar opens the bar. Without lines it says so and is there all the same:
// what is typed next is meant for it, and would be keys elsewhere.
func (m *model) openBar(line bool) tea.Cmd {
	m.inList = false
	b := &bar{m: m, line: line}
	if line {
		b.entry = newEntry(maxNumeral, "", m.pen)
	} else {
		b.entry = newEntry(maxWords, m.words, m.pen)
		m.diff.StartFind()
		m.diff.Mark(b.text())
	}
	m.bar = b
	return nil
}

func (m *model) closeBar() {
	if m.bar != nil {
		m.bar = nil
		m.diff.EndFind()
	}
}

// barStays closes the bar once a comment is written. Nothing else that happens
// takes it away, as what is typed would be keys then.
func (m *model) barStays() {
	if m.bar != nil && m.writing() {
		m.closeBar()
	}
}

func (b *bar) do(a keymap.Action) tea.Cmd {
	switch a {
	case keymap.Escape:
		b.m.closeBar()
	case keymap.Enter:
		if !b.line {
			b.next(1)
			break
		}
		if b.m.coming() {
			return b.m.say(text.Const("the file is still loading: press it again after that"))
		}
		b.m.closeBar()
		if n, ok := b.number(); ok {
			b.m.diff.ToLine(n)
		}
	case keymap.Down:
		b.next(1)
	case keymap.Up:
		b.next(-1)
	}
	return nil
}

// next goes to the next line with the words, or to the one before.
func (b *bar) next(by int) {
	if !b.line {
		b.selected = false
		b.m.diff.NextFound(by)
	}
}

// number is the line that was written.
func (b *bar) number() (int, bool) {
	switch s := b.text(); s {
	case "":
		return 0, false
	case "$":
		return b.m.diff.LastLine(), true
	default:
		n, err := strconv.Atoi(s)
		return n, err == nil
	}
}

// insert writes what is typed or pasted.
func (b *bar) insert(s string) tea.Cmd {
	if b.line {
		s = lineNumber(s)
		if s == "" {
			return nil
		}
		if s == "$" || b.text() == "$" {
			b.field.SetText("")
		}
	}
	b.written(b.entry.insert(s))
	return nil
}

func (b *bar) key(name string) tea.Cmd {
	b.written(b.entry.key(name))
	return nil
}

func (b *bar) written(anew bool) {
	if !anew || b.line {
		return
	}
	if b.text() != "" {
		b.m.words = b.text()
	}
	b.m.diff.Find(b.text())
}

// lineNumber is the number in what was typed or pasted, such as 31, :31 or L31
// with the wide digits of an input method as well, or $ for the last line, and
// empty when it is something else.
func lineNumber(s string) string {
	s = strings.Map(func(r rune) rune {
		if '！' <= r && r <= '～' {
			return r - '！' + '!'
		}
		return r
	}, strings.TrimSpace(s))
	if s == "$" {
		return s
	}
	s = strings.TrimFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(s) > 1 {
		s = strings.TrimLeft(s, "lL")
	}
	if s == "" || strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' }) {
		return ""
	}
	return s
}

// status is what is told at the right: which of the lines found it is, or which
// numbers there are.
func (b *bar) status() (t text.Line, bad bool) {
	if _, lines := b.m.diff.Cursor(); !lines {
		if b.m.loading() || b.m.coming() {
			return text.Const("loading…"), false
		}
		return text.Const("no lines here"), false
	}
	if b.line {
		last := b.m.diff.LastLine()
		if n, ok := b.number(); ok && n > last {
			return text.Concat(text.Const("the last line is "), text.Int(last)), false
		}
		return text.Concat(text.Const("1-"), text.Int(last)), false
	}
	at, n := b.m.diff.Found()
	switch {
	case b.text() == "":
		return text.Line{}, false
	case n == 0:
		return text.Const("no matches"), true
	case at == 0:
		return text.Int(n), false
	}
	return text.Concat(text.Int(at), text.Const("/"), text.Int(n)), false
}

func (b *bar) name() text.Line {
	if b.line {
		return text.Const(" line  ")
	}
	return text.Const(" find  ")
}

// arrange gives it its width.
func (b *bar) arrange(w int) {
	t, _ := b.status()
	b.width = w
	b.at = b.m.pen.Width(b.name())
	b.room = max(w-b.at-b.m.pen.Width(t)-2, 1)
	b.field.SetSize(b.room, 1)
}

func (b *bar) cursor() draw.Point {
	return draw.Point{X: min(b.at+b.entry.cursor(), max(b.width-1, 0))}
}

func (b *bar) view() (draw.Line, draw.Places) {
	m, on := b.m, b.m.theme.Bar
	help := text.Const("a number, or $ for the last")
	switch path := m.shown.Path; {
	case b.line:
	case path == "":
		help = text.Const("words to find")
	default:
		help = text.Concat(text.Const("in "), text.Name(path[strings.LastIndexByte(path, '/')+1:]))
	}
	t, bad := b.status()
	ink := on.Faint
	if bad {
		ink = on.Deleted
	}
	l := draw.Join(
		m.pen.Line(draw.Run{Text: b.name(), Style: draw.Style{Ink: on.Frame, Ground: on.Ground, Bold: true}}),
		b.entry.view(m.pen, on, m.theme.Chosen, b.room, help),
		m.pen.Line(draw.Run{Text: text.Concat(text.Const(" "), t, text.Const(" ")), Style: draw.Style{Ink: ink, Ground: on.Ground}}))
	return m.pen.Fit(l, b.width, on.Ground), draw.Places{{W: b.width, H: 1, Target: barPlace{}}}
}

func (b *bar) hints() []hint {
	h := func(a keymap.Action, what text.Line) hint { return b.m.hint(a, keymap.InFilter, what) }
	var out []hint
	_, n := b.m.diff.Found()
	switch {
	case b.line && b.text() != "":
		out = append(out, h(keymap.Enter, text.Const("go")))
	case !b.line && b.text() != "" && n > 0:
		out = append(out, h(keymap.Enter, text.Const("next")),
			hint{key: text.Const("↑"), what: text.Const("previous"), target: keymap.Up})
	}
	return append(out, h(keymap.Escape, text.Const("close")))
}

// goPlace goes to a line of a file as it is now, or for line 0 to where one was
// in that file. It is what every way to a place in another file ends in: the tab
// stays the one it is, but what Changes cannot show opens in Files. From the PR
// tab it is Changes when that has the file.
func (m *model) goPlace(at spot) tea.Cmd {
	pull := m.pr.open
	m.leavePull()
	m.closePopup()
	m.inList = false
	m.heading, m.target = false, target{}
	shows := m.shows(at.path)
	newer, gone := false, false
	if pull && m.tab == filesTab { // which is only below: one was not in Files
		if newer, gone = m.newer(at.path); shows && !newer {
			return m.switchTab(changesTab, at)
		}
	}
	var said tea.Cmd
	if newer || (pull || m.tab == changesTab) && !shows {
		why := text.Const("opened in Files: it has no changes")
		switch {
		case gone:
		case newer: // Changes would show its lines as they were, and at is one of now
			why = text.Const("opened in Files: its changes are still being read")
		case m.isChanged(at.path):
			why = text.Const("opened in Files: the lines of commits can be others")
		case m.state == nil && !m.noTurn() || m.state != nil && m.state.TooMany > 0:
			why = text.Const("opened in Files: its changes are not known")
		}
		if m.tab == changesTab {
			return tea.Batch(m.switchTab(filesTab, at), m.say(why))
		}
		said = m.say(why)
	}
	m.landing = at
	said = tea.Batch(said, m.land())
	next := m.follow()
	if next == nil && m.current() {
		m.goLand()
	}
	return tea.Batch(said, next)
}

// shows reports whether Changes has the lines that a file has now. Those of
// commits are the lines of then.
func (m *model) shows(path string) bool {
	return m.isChanged(path) && m.view.Scope != comment.Commits
}

// isChanged reports whether a file is among the changes, whichever tab is on the
// screen.
func (m *model) isChanged(path string) bool {
	_, ok := m.byPath[path]
	return ok
}

// newer reports whether what was read of the changes since Files is on the screen
// has other lines of a file, and whether the file is gone from them.
func (m *model) newer(path string) (differs, gone bool) {
	if m.pending == nil || m.pending.State == nil {
		return false, false
	}
	was, had := m.byPath[path]
	for _, f := range m.pending.State.Files {
		if f.Path == path {
			return !had || f.New.Text != was.New.Text, false
		}
	}
	return had, had
}
