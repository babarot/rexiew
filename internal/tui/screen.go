package tui

import (
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// picture is the screen, or a part of it from the top: its rows, and what can
// be pressed in them.
type picture struct {
	lines  []draw.Line
	places draw.Places
	cursor *draw.Point // of the terminal, or nil
}

// add adds the places of a part that starts at column x and row y, each target
// as what of makes of it. Nil leaves them as they are.
func (p *picture) add(places draw.Places, x, y int, of func(any) any) {
	for _, at := range places.Move(x, y) {
		if of != nil {
			at.Target = of(at.Target)
		}
		p.places = append(p.places, at)
	}
}

// row adds a row with its places.
func (p *picture) row(l draw.Line, places draw.Places) {
	p.add(places, 0, len(p.lines), nil)
	p.lines = append(p.lines, l)
}

func (p picture) String() string {
	rows := make([]string, len(p.lines))
	for i, l := range p.lines {
		rows[i] = l.String()
	}
	return strings.Join(rows, "\n")
}

// screen draws everything: as many rows as the terminal has, each as wide as
// it is. It changes nothing.
func (m *model) screen() picture {
	l := m.layout()
	var p picture
	if l.narrow {
		m.narrowHeader(&p)
	} else {
		p.row(m.header())
	}
	if m.earlierTurn() {
		p.row(m.earlierRow(), nil)
	}
	m.panes(&p, l)
	if l.files > 0 {
		lines, places := m.fileBar()
		p.add(places, 0, len(p.lines), nil)
		p.lines = append(p.lines, lines...)
	}
	if l.narrow {
		for _, r := range m.keyRows() {
			p.row(r.line, r.places)
		}
	} else {
		p.row(m.keyLine())
	}
	// A terminal of one or two rows has no room for all of them.
	p.lines = p.lines[:min(len(p.lines), m.height)]
	for len(p.lines) < m.height {
		p.lines = append(p.lines, draw.Blank(m.width, m.theme.Plain.Ground))
	}
	if m.over != nil {
		p = m.lay(p)
		p.cursor = nil
		if w, ok := m.over.(writer); ok {
			at, c := m.framedPopup(), w.cursor()
			p.cursor = &draw.Point{X: min(at.x+1+c.X, max(m.width-1, 0)), Y: at.y + 1 + c.Y}
		}
	}
	if p.cursor != nil && p.cursor.Y >= m.height {
		p.cursor = nil
	}
	if l.narrow {
		p.places = m.pen.Reach(p.lines, p.places, fingerReach)
	}
	return p
}

// part is what a pane has inside of its frame.
type part struct {
	title  []draw.Run
	lines  []draw.Line
	places draw.Places
	cursor *draw.Point
	of     func(any) panePlace // makes the target of a place in it one of the screen
}

// parts are the large pane and the list of the tab on the screen.
func (m *model) parts() (main, side part) {
	if m.pr.open {
		return m.pullParts()
	}
	rows := m.list.View()
	if m.inStack() {
		in := m.stackRows(m.layout().diff.w)
		return part{nil, in.lines, in.places, in.cursor, func(t any) panePlace {
				if t, ok := t.(panePlace); ok {
					return t
				}
				return diffPlace{target: t}
			}},
			part{m.list.Title(), rows.Lines, rows.Places, nil, func(t any) panePlace { return listPlace{t} }}
	}
	v := m.diff.View()
	return part{m.diff.Title(), v.Lines, v.Places, v.Cursor, func(t any) panePlace { return diffPlace{target: t} }},
		part{m.list.Title(), rows.Lines, rows.Places, nil, func(t any) panePlace { return listPlace{t} }}
}

// panes draws the panes and what is between them.
func (m *model) panes(p *picture, l layout) {
	main, side := m.parts()
	at := m.inside(l.diff, l.narrow)
	if m.inStack() { // its files have their frames
		at = l.diff
	}
	if m.bar != nil && at.h > 0 {
		row, places := m.bar.view()
		main.lines = append(slices.Clip(main.lines), row)
		main.places = append(slices.Clip(main.places), places.Move(0, len(main.lines)-1)...)
		main.cursor = &draw.Point{X: m.bar.cursor().X, Y: len(main.lines) - 1}
	}
	var diff []draw.Line
	if m.inStack() {
		for y := range l.diff.h {
			var row draw.Line
			if y < len(main.lines) {
				row = main.lines[y]
			}
			diff = append(diff, m.pen.Fit(row, l.diff.w, m.theme.Plain.Ground))
		}
	} else {
		diff = m.pane(l.diff, l.narrow, main.title, main.lines, !m.listFocused())
	}
	p.places = append(p.places, draw.Place{X: l.diff.x, Y: l.diff.y, W: l.diff.w, H: l.diff.h, Target: main.of(nil)})
	p.add(main.places, at.x, at.y, func(t any) any { return main.of(t) })
	if main.cursor != nil {
		p.cursor = &draw.Point{X: at.x + main.cursor.X, Y: at.y + main.cursor.Y}
	}
	if l.list.empty() {
		p.lines = append(p.lines, diff...)
		return
	}

	list := m.pane(l.list, false, side.title, side.lines, m.listFocused())
	at = m.inside(l.list, false)
	p.places = append(p.places, draw.Place{X: l.list.x, Y: l.list.y, W: l.list.w, H: l.list.h, Target: side.of(nil)})
	p.add(side.places, at.x, at.y, func(t any) any { return side.of(t) })
	p.places = append(p.places, draw.Place{X: l.gap.x, Y: l.gap.y, W: l.gap.w, H: l.gap.h, Target: gapPlace{}})

	gap := m.gap(l)
	first, second := diff, list
	if side := *m.side(); side == config.PositionLeft || side == config.PositionTop {
		first, second = list, diff
	}
	if m.holdsGap() && m.framed() {
		m.light(first, l.stacked, true)
		m.light(second, l.stacked, false)
	}
	if l.stacked {
		p.lines = slices.Concat(p.lines, first, gap, second)
		return
	}
	for y := range gap {
		p.lines = append(p.lines, draw.Join(first[y], gap[y], second[y]))
	}
}

// shape is that of the frames. A popup has one also when the panes have none.
func (m *model) shape() draw.Shape {
	if m.settings.Panes.Frame == config.FrameSquare {
		return draw.Square
	}
	return draw.Rounded
}

// pane draws a pane around what is inside of it: in a frame, or below its
// title, or alone on a narrow screen. The rows are as many as the pane has.
func (m *model) pane(a area, narrow bool, title []draw.Run, inside []draw.Line, focused bool) []draw.Line {
	ground := m.theme.Plain.Ground
	edge := m.theme.Plain.Frame
	if !focused {
		edge = m.theme.Border
		title = draw.Quiet(title, m.theme.Plain.Faint)
	}
	if m.framed() && !narrow {
		out, _ := m.pen.Frame(draw.Frame{Shape: m.shape(), Edge: draw.Style{Ink: edge, Ground: ground}, Title: title}, a.w, a.h, inside)
		return out
	}
	var out []draw.Line
	if !narrow {
		out = append(out, draw.Join(draw.Blank(1, ground), m.pen.Line(title...)))
	}
	out = append(out, inside...)
	for len(out) < a.h {
		out = append(out, draw.Line{})
	}
	out = out[:max(a.h, 0)]
	for i, l := range out {
		out[i] = m.pen.Fit(l, a.w, ground)
	}
	return out
}

// gap is what is between the panes, which the mouse can take hold of. Between
// frames it is blank, with a mark to tell that.
func (m *model) gap(l layout) []draw.Line {
	plain := m.theme.Plain
	run := func(t text.Line, ink color.Color) draw.Run {
		return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: plain.Ground}}
	}
	mark := plain.Faint
	if m.holdsGap() {
		mark = plain.Frame
	}
	if l.stacked {
		if !m.framed() {
			return []draw.Line{m.pen.Line(run(text.Const("─").Repeat(l.gap.w), m.theme.Border))}
		}
		row := draw.Join(draw.Blank((l.gap.w-1)/2, plain.Ground), m.pen.Line(run(text.Const("⋯"), mark)))
		return []draw.Line{m.pen.Fit(row, l.gap.w, plain.Ground)}
	}
	out := make([]draw.Line, l.gap.h)
	for y := range out {
		switch {
		case !m.framed():
			out[y] = m.pen.Line(run(text.Const("│"), m.theme.Border))
		case y == l.gap.h/2:
			out[y] = m.pen.Line(run(text.Const("⋮"), mark))
		default:
			out[y] = draw.Blank(1, plain.Ground)
		}
	}
	return out
}

// light draws the side of a framed pane that faces the gap in the color of the
// focus, while the gap is dragged. before tells that the pane is at the left
// of the gap, or above it.
func (m *model) light(pane []draw.Line, stacked, before bool) {
	lit := func(l draw.Line, is func(i int) bool) draw.Line {
		runs := slices.Clone(l.Runs())
		for i := range runs {
			if is(i) {
				runs[i].Ink = m.theme.Plain.Frame
			}
		}
		return m.pen.Line(runs...)
	}
	if len(pane) < 2 {
		return
	}
	if stacked {
		y := 0
		if before {
			y = len(pane) - 1
		}
		runs := pane[y].Runs()
		edge := runs[0].Style
		pane[y] = lit(pane[y], func(i int) bool { return runs[i].Style == edge })
		return
	}
	for y := 1; y < len(pane)-1; y++ {
		side := 0
		if before {
			side = len(pane[y].Runs()) - 1
		}
		pane[y] = lit(pane[y], func(i int) bool { return i == side })
	}
}

// status is what the terminal is told of the program. Rex finds the pane of
// rexiew by its name.
func (m *model) status() *tea.ProgramStatus {
	s := &tea.ProgramStatus{State: tea.ProgramStateIdle, App: "rexiew", Title: "rexiew"}
	if c := m.set.Len(); m.loaded && c > 0 {
		s.Message = plural(c, text.Const(" unsent comment"), text.Const(" unsent comments")).String()
		return s
	}
	if m.state == nil {
		return s
	}
	n := max(len(m.state.Files), m.state.TooMany)
	files := " files"
	if n == 1 {
		files = " file"
	}
	s.Message = "reviewing " + draw.Grouped(n).String() + files
	return s
}
