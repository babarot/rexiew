package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

const (
	// fileBarRows is how high the file bar is: a rule, the names, and what is
	// told of them.
	fileBarRows = 3
	// leastBarred is how high a screen is for the file bar. A lower one, as above
	// a keyboard on the screen, leaves the rows to the diff.
	leastBarred = 16
	// leastBarWidth is how wide a screen is for the file bar, and leastBeside
	// how wide the ways to the other files are for the names of those.
	leastBarWidth = 24
	leastBeside   = 10
	// barredKeys is how many rows the keys have at least below the file bar. The
	// hints take one or two, by the file and by what the cursor is on, and the
	// bar is to stay under the finger while one goes through the files.
	barredKeys = 2
)

// fileBarPlace is a part of the file bar.
type fileBarPlace struct{ does keymap.Action }

// wheel has a finger that comes down on the bar scroll the diff above it.
func (fileBarPlace) wheel(m *model) wheeled { return diffPlace{}.wheel(m) }

// hasFileBar reports whether the ways to the other files are above the keys, where
// a thumb reaches. While something is written the rows are left to that.
func (m *model) hasFileBar() bool {
	if !m.narrow() || m.pr.open || m.inStack() || m.writing() || m.bar != nil || m.height < leastBarred || m.width < leastBarWidth {
		return false
	}
	_, blank := m.note()
	return !blank
}

// besideWidth is how wide the way to the file before is, and that to the next. It
// goes by the screen only, so that both stay where they are in every file.
func (m *model) besideWidth() int { return m.width / 4 }

// fileBarJoins is where the lines between the parts of the file bar are.
func (m *model) fileBarJoins() []int {
	w := m.besideWidth()
	return []int{w, m.width - w - 1}
}

// rule is a line across the screen, with a joint at some columns of it.
func (m *model) rule(joint text.Line, at []int) draw.Line {
	line := text.Const("─")
	var out text.Line
	from := 0
	for _, x := range at {
		out = text.Concat(out, line.Repeat(max(x-from, 0)), joint)
		from = x + 1
	}
	out = text.Concat(out, line.Repeat(max(m.width-from, 0)))
	return m.pen.Line(draw.Run{Text: out, Style: draw.Style{Ink: m.theme.Border, Ground: m.theme.Plain.Ground}})
}

// fileBar is the file on the screen, which opens the list, between the ways to the
// one before and to the next.
func (m *model) fileBar() ([]draw.Line, draw.Places) {
	ink := m.theme.Plain
	side := m.besideWidth()
	middle := m.width - 2*side - 2
	at, n := m.list.At()

	centered := func(w int, labels ...draw.Label) draw.Line {
		l, _ := m.pen.Labels(labels...)
		return m.pen.Fit(draw.Join(draw.Blank(max((w-l.Width())/2, 0), ink.Ground), l), w, ink.Ground)
	}
	beside := func(arrow text.Line, path string) (head, name draw.Line) {
		color := ink.Frame
		if n < 2 { // there is no other
			color, path = ink.Faint, ""
		}
		var t text.Line
		if side >= leastBeside {
			t = m.cut(text.Name(path[strings.LastIndexByte(path, '/')+1:]), side-2)
		}
		return centered(side, m.label(arrow, color, true, "")), centered(side, m.label(t, ink.Faint, false, ""))
	}
	prev, next := m.list.Beside()
	back, backTo := beside(text.Const("‹"), prev.Path)
	on, onTo := beside(text.Const("›"), next.Path)

	mark := text.Const(" ▴")
	if m.overFiles() {
		mark = text.Const(" ▾")
	}
	name := centered(middle, m.label(m.pen.CutStart(text.Name(m.chosen.Path), middle-2-m.pen.Width(mark)), ink.Name, true, ""),
		m.label(mark, ink.Frame, true, ""))
	count := text.Concat(draw.Grouped(at), text.Const("/"), draw.Grouped(n))
	told := []draw.Label{m.label(count, ink.Faint, false, "")}
	if counts := m.fileCounts(); len(counts) > 0 {
		told = append(append(told, m.label(text.Const("  "), nil, false, "")), counts...)
	}

	between := m.pen.Line(draw.Run{Text: text.Const("│"), Style: draw.Style{Ink: m.theme.Border, Ground: ink.Ground}})
	lines := []draw.Line{
		m.rule(text.Const("┬"), m.fileBarJoins()),
		draw.Join(back, between, name, between, on),
		draw.Join(backTo, between, centered(middle, told...), between, onTo),
	}
	places := draw.Places{{X: side, W: middle + 2, H: fileBarRows, Target: fileBarPlace{keymap.ListHide}}}
	if n > 1 {
		places = append(places, draw.Place{W: side, H: fileBarRows, Target: fileBarPlace{keymap.PrevFile}},
			draw.Place{X: m.width - side, W: side, H: fileBarRows, Target: fileBarPlace{keymap.NextFile}})
	}
	return lines, places
}

// fileCounts are the comments on the file on the screen, and its lines added and
// deleted.
func (m *model) fileCounts() []draw.Label {
	ink, f := m.theme.Plain, m.chosen
	var out []draw.Label
	add := func(l draw.Label) {
		if len(out) > 0 {
			out = append(out, m.label(text.Const(" "), nil, false, ""))
		}
		out = append(out, l)
	}
	if n := m.set.Count(m.seen())[f.Path]; n > 0 {
		add(m.label(text.Concat(text.Const("●"), text.Int(n)), ink.Comment, true, ""))
	}
	if m.tab == changesTab && why(f) == hasLines {
		add(m.label(text.Concat(text.Const("+"), text.Int(f.Added)), ink.Added, false, ""))
		add(m.label(text.Concat(text.Const("-"), text.Int(f.Deleted)), ink.Deleted, false, ""))
	}
	return out
}

// overFiles reports whether the list of the files is open as a popup.
func (m *model) overFiles() bool { return isFiles(m.over) }

func isFiles(p popup) bool {
	l, ok := p.(listPopup)
	if !ok {
		return false
	}
	_, ok = l.sideList.(filesList)
	return ok
}

// steadyKeys has the rows of the keys below the file bar be no fewer than without a
// popup, and never less than barredKeys.
func (m *model) steadyKeys(rows [][]draw.Label, room int) [][]draw.Label {
	n := barredKeys
	if m.over != nil {
		n = max(n, len(m.breakHints(append(m.marks(), m.hints()...), room)))
	}
	return append(rows, slices.Repeat([][]draw.Label{nil}, max(n-len(rows), 0))...)
}

// toFile is what the ways to the other files do while the list is open over them.
func (p listPopup) toFile(a keymap.Action) tea.Cmd {
	p.m.closePopup()
	return p.m.do(a)
}
