package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/config"
)

const (
	// narrowWidth is where the form for a phone held upright ends. A pane beside
	// another on a laptop has some 74 columns, and is to have the form of a wide
	// screen. Much below that its header has no room for who gets the comments.
	narrowWidth = 72
	// fingerReach is how many blanks beside a button count as it there, for a
	// finger.
	fingerReach = 3

	autoPercent = 22 // of the width of the screen, for the list
	autoLeast   = 24 // columns, for the names of the files to be read
	autoMost    = 40
	minPercent  = 15
	maxPercent  = 60

	listRows    = 6 // of the list above or below the diff, with its frame
	minListRows = 3
	// minDiffRows is left to the screen besides the list, for the diff not to
	// be squeezed out by it.
	minDiffRows = 14
)

// area is a part of the screen.
type area struct{ x, y, w, h int }

func (a area) empty() bool { return a.w <= 0 || a.h <= 0 }

// layout is where everything is. The rows from the top are the header, the
// panes, the file bar, and the keys.
type layout struct {
	narrow  bool
	stacked bool // the list is above or below the diff
	header  int
	files   int // the file bar of a narrow screen, above the keys
	keys    int
	// diff and list are the panes with their frames, and gap is what is
	// between them. Without the list both are empty.
	diff, list, gap area
}

// layout works out where everything is. The narrow form has as many rows of
// keys as they need.
func (m *model) layout() layout {
	l := layout{narrow: m.narrow(), header: 1, keys: 1}
	if l.narrow {
		l.keys = len(m.keyRows())
		switch {
		case m.hasFileBar(): // that tells which file it is
			l.files = fileBarRows
		case !m.pr.open && !m.inStack():
			l.header = 2
		}
	}
	if m.earlierTurn() {
		l.header++
	}
	body := area{0, l.header, m.width, max(m.height-l.header-l.files-l.keys, 0)}
	l.diff = body
	if !m.hasList() {
		return l
	}
	w, h := m.size.width(m.width, m.settings.FileList.Width), m.size.height(m.height)
	side := *m.side()
	switch side {
	case config.PositionTop, config.PositionBottom:
		l.stacked = true
		h = max(min(h, body.h-1), 0)
		rest := max(body.h-h-1, 0)
		if side == config.PositionTop {
			l.list = area{0, body.y, body.w, h}
			l.gap = area{0, body.y + h, body.w, 1}
			l.diff = area{0, body.y + h + 1, body.w, rest}
		} else {
			l.diff = area{0, body.y, body.w, rest}
			l.gap = area{0, body.y + rest, body.w, 1}
			l.list = area{0, body.y + rest + 1, body.w, h}
		}
	case config.PositionLeft:
		l.list = area{0, body.y, w, body.h}
		l.gap = area{w, body.y, 1, body.h}
		l.diff = area{w + 1, body.y, body.w - w - 1, body.h}
	default:
		l.diff = area{0, body.y, body.w - w - 1, body.h}
		l.gap = area{body.w - w - 1, body.y, 1, body.h}
		l.list = area{body.w - w, body.y, w, body.h}
	}
	return l
}

// side is where the pane beside the large one is: the list, or in the PR tab the
// info pane.
func (m *model) side() *string {
	if m.pr.open {
		return &m.infoSide
	}
	return &m.listSide
}

// narrow reports whether the screen has the form for little room.
func (m *model) narrow() bool { return m.width < narrowWidth }

func (m *model) framed() bool { return m.settings.Panes.Frame != config.FrameNone }

// hasList reports whether the list has a pane on the screen, or in the PR tab what
// is there in its place.
func (m *model) hasList() bool { return !m.hidden && !m.narrow() }

// listFocused is also false while something is written below the diff, and in the
// PR tab, where only the text takes keys.
func (m *model) listFocused() bool {
	return m.inList && m.bar == nil && !m.pr.open && m.hasList()
}

// inside is the part of a pane within its frame, or below its title when it
// has none.
func (m *model) inside(a area, narrow bool) area {
	switch {
	case narrow:
		return a
	case m.framed():
		return area{a.x + 1, a.y + 1, max(a.w-2, 0), max(a.h-2, 0)}
	}
	return area{a.x, a.y + 1, a.w, max(a.h-1, 0)}
}

// inDiff is the part of the large pane within its frame. The files of the stack
// have each their own, and none is around them.
func (m *model) inDiff(l layout) area {
	a := l.diff
	switch {
	case !m.inStack():
		return m.inside(a, l.narrow)
	case m.framed() && !l.narrow:
		a.x, a.w = a.x+1, max(a.w-2, 0)
	}
	return a
}

// diffRows is where the lines of the diff are. The bar takes the last row.
func (m *model) diffRows(l layout) area {
	a := m.inDiff(l)
	if m.bar != nil {
		a.h = max(a.h-1, 0)
	}
	return a
}

// arrange gives the panes their sizes. It is done after every message, since
// much can change them, and costs nothing when they stay.
func (m *model) arrange() (cmd tea.Cmd) {
	m.barStays()
	l := m.layout()
	in := m.diffRows(l)
	if m.bar != nil {
		m.bar.arrange(in.w)
	}
	for _, s := range m.sheets() {
		s.diff.SetSize(in.w, in.h, l.narrow)
	}

	if m.inStack() {
		cmd = m.arrangeStack(in.h)
	}

	m.arrangePull(l)

	files := m.filesPopup()
	if l.narrow {
		// The first time gives the list its form, which is what its height
		// goes by.
		for range 2 {
			m.arrangeList(files)
		}
	} else {
		in = m.inside(l.list, false)
		m.list.SetSize(in.w, in.h, false)
		if m.over == popup(files) {
			m.closePopup() // the list has a pane again
		}
	}
	m.list.SetFocused(m.listFocused() || m.over == popup(files))
	if m.over != nil {
		at := m.framedPopup()
		m.over.arrange(at.w-2, at.h-2)
	}
	return cmd
}
