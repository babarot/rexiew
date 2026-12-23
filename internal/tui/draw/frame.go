package draw

import (
	"image/color"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// Label is a run that can be pressed, or a note when Target is nil.
type Label struct {
	Run
	Target any
}

// Button is a label with a ground of its own, for where no frame sets it
// apart: + comment in the diff, save in a popup.
func Button(name text.Line, f theme.Fill, target any) Label {
	pad := text.Const(" ")
	return Label{Run{text.Concat(pad, name, pad), Style{Ink: f.Text, Ground: f.Ground, Bold: true}}, target}
}

// Labels puts labels one after another in a line, and tells their places in
// it.
func (p Pen) Labels(labels ...Label) (Line, Places) {
	var l Line
	var at Places
	for _, b := range labels {
		x := l.width
		l = l.with(b.Run, p.Width(b.Text))
		if b.Target != nil && l.width > x {
			at = append(at, Place{X: x, W: l.width - x, H: 1, Target: b.Target, Small: true})
		}
	}
	return l, at
}

// Shape is how the corners of a frame look.
type Shape uint8

const (
	Rounded Shape = iota
	Square
)

func (s Shape) corners() (topLeft, topRight, bottomLeft, bottomRight text.Line) {
	if s == Square {
		return text.Const("┌"), text.Const("┐"), text.Const("└"), text.Const("┘")
	}
	return text.Const("╭"), text.Const("╮"), text.Const("╰"), text.Const("╯")
}

// Frame is a frame around a pane or a box.
type Frame struct {
	Shape Shape
	Edge  Style // of its lines
	// Title stands at the left of the top edge.
	Title []Run
	// Right stands at the right of it: what can be done with the box, or
	// where one is in it. The title is cut before these are, and they are
	// left out when there is no room for them at all.
	Right []Label
}

// Quiet is a title of a pane without the focus.
func Quiet(title []Run, faint color.Color) []Run {
	out := make([]Run, len(title))
	for i, r := range title {
		out[i] = Run{r.Text, Style{Ink: faint, Ground: r.Ground}}
	}
	return out
}

// Frame draws f, w cells wide and h rows high, around the lines, which are
// cut or padded to what is inside.
func (p Pen) Frame(f Frame, w, h int, inside []Line) ([]Line, Places) {
	if w <= 0 || h <= 0 {
		return nil, nil
	}
	edge := func(t text.Line) Line { return p.Line(Run{t, f.Edge}) }
	rule := func(n int) Line { return edge(text.Const("─").Repeat(n)) }
	tl, tr, bl, br := f.Shape.corners()

	var right Line
	var places Places
	if len(f.Right) > 0 {
		labels, at := p.Labels(f.Right...)
		// The corner, a cell for the title, and the corner.
		if labels.width+3 <= w-3 {
			right = Join(edge(text.Const(" ")), labels, edge(text.Const(" ─")))
			places = at.Move(w-right.width, 0)
		}
	}
	head := edge(tl)
	if title := p.Line(f.Title...); title.width > 0 {
		head = Join(edge(text.Concat(tl, text.Const(" "))), title, edge(text.Const(" ")))
	}
	if room := w - 2 - right.width; head.width > room {
		head = p.Fit(head, room, f.Edge.Ground)
	}
	out := make([]Line, 0, h)
	add := func(l Line) { out = append(out, p.Fit(l, w, f.Edge.Ground)) }
	add(Join(head, rule(w-1-head.width-right.width), right, edge(tr)))
	side := edge(text.Const("│"))
	for y := range h - 2 {
		var l Line
		if y < len(inside) {
			l = inside[y]
		}
		add(Join(side, p.Fit(l, w-2, f.Edge.Ground), side))
	}
	if h > 1 {
		add(Join(edge(bl), rule(w-2), edge(br)))
	}
	return out, places
}
