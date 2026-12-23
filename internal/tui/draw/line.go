package draw

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/text"
)

// Style is how text looks. A nil color is the terminal's own.
type Style struct {
	Ink, Ground  color.Color
	Bold, Italic bool
	// Inverted has the text in the color of the ground, and the other way round.
	Inverted bool
}

// Run is text in one style.
type Run struct {
	Text text.Line
	Style
}

// Line is one row of the screen, or a part of one, and its width in cells.
// The zero value is empty.
type Line struct {
	runs  []Run
	width int
}

// Line makes a line of runs.
func (p Pen) Line(runs ...Run) Line {
	l := Line{runs: make([]Run, 0, len(runs))}
	for _, r := range runs {
		l = l.with(r, p.Width(r.Text))
	}
	return l
}

func (l Line) with(r Run, width int) Line {
	if r.Text.String() == "" {
		return l
	}
	l.runs = append(l.runs, r)
	l.width += width
	return l
}

// Blank is w empty cells.
func Blank(w int, ground color.Color) Line {
	w = max(w, 0)
	return Line{}.with(Run{text.Const(" ").Repeat(w), Style{Ground: ground}}, w)
}

// Join puts lines one after another in one row.
func Join(lines ...Line) Line {
	n := 0
	for _, l := range lines {
		n += len(l.runs)
	}
	out := Line{runs: make([]Run, 0, n)}
	for _, l := range lines {
		out.runs = append(out.runs, l.runs...)
		out.width += l.width
	}
	return out
}

// Fit makes l exactly w cells wide: with blank cells on ground after it, or
// cut, with "…" where it was.
func (p Pen) Fit(l Line, w int, ground color.Color) Line {
	switch {
	case w <= 0:
		return Line{}
	case l.width == w:
		return l
	case l.width < w:
		return Join(l, Blank(w-l.width, ground))
	}
	out := Line{runs: make([]Run, 0, len(l.runs)+1)}
	style := Style{Ground: ground}
	for _, r := range l.runs {
		style = r.Style
		part := p.Part(r.Text, 0, w-1-out.width)
		out = out.with(Run{r.Text.Slice(part.Start, part.End), r.Style}, part.Width)
		if part.End < len(r.Text.String()) {
			break
		}
	}
	more := text.Const("…")
	out = out.with(Run{more, Style{Ink: style.Ink, Ground: style.Ground}}, p.Width(more))
	return Join(out, Blank(w-out.width, ground))
}

// Width is how many cells l takes.
func (l Line) Width() int { return l.width }

// Runs are the parts of l, which are not to be changed.
func (l Line) Runs() []Run { return l.runs }

// Plain is the text without its style, for comparing screens.
func (l Line) Plain() string {
	var b strings.Builder
	for _, r := range l.runs {
		b.WriteString(r.Text.String())
	}
	return b.String()
}

// String is l as the terminal takes it. Each run ends its own style, so lines
// can be put side by side.
func (l Line) String() string {
	var b strings.Builder
	apart := true // whether an escape sequence stands before the next run
	for _, r := range l.runs {
		if r.Style == (Style{}) {
			// Without anything between them the accent a run starts with
			// would join the run before, and the two be narrower together.
			if !apart {
				b.WriteString(ansi.ResetStyle)
			}
			b.WriteString(r.Text.String())
			apart = false
			continue
		}
		b.WriteString(r.sgr())
		b.WriteString(r.Text.String())
		b.WriteString(ansi.ResetStyle)
		apart = true
	}
	return b.String()
}

func (s Style) sgr() string {
	st := make(ansi.Style, 0, 5)
	if s.Bold {
		st = st.Bold()
	}
	if s.Italic {
		st = st.Italic(true)
	}
	if s.Ink != nil {
		st = st.ForegroundColor(s.Ink)
	}
	if s.Ground != nil {
		st = st.BackgroundColor(s.Ground)
	}
	if s.Inverted {
		st = st.Reverse(true)
	}
	return st.String()
}

// Grouped is a count with commas: 20,431.
func Grouped(n int) text.Line {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return text.Code(s)
}
