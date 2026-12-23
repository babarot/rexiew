package draw

import (
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// Bar is a scrollbar, a column of its own at the right of what it scrolls.
type Bar struct {
	Top   int // the first row in sight
	Room  int // the rows in sight, and the height of the bar
	Total int
}

// Shown reports whether there is anything to scroll. When not, the column is
// left blank, so that nothing moves sideways when rows are added.
func (b Bar) Shown() bool { return b.Total > b.Room && b.Room >= 3 }

// last is the largest Top.
func (b Bar) last() int { return b.Total - b.Room }

// thumb is where the thumb is on the track between the two arrows. It touches
// an end of the track only when the text is at that end.
func (b Bar) thumb() (from, size int) {
	track, last := b.Room-2, b.last()
	top := min(max(b.Top, 0), last)
	size = min(max((track*b.Room+b.Total/2)/b.Total, 1), track)
	span := track - size
	from = (top*span + last/2) / last
	if span > 1 {
		if top > 0 {
			from = max(from, 1)
		}
		if top < last {
			from = min(from, span-1)
		}
	}
	return from, size
}

// Cell is the bar at row y, one cell wide.
func (b Bar) Cell(y int, t *theme.Theme) Line {
	ground := t.Plain.Ground
	if !b.Shown() {
		return Blank(1, ground)
	}
	from, size := b.thumb()
	glyph, ink := text.Const("│"), t.Track
	switch {
	case y == 0:
		glyph, ink = text.Const("↑"), t.Arrow
		if b.Top <= 0 {
			ink = t.Plain.Faint
		}
	case y == b.Room-1:
		glyph, ink = text.Const("↓"), t.Arrow
		if b.Top >= b.last() {
			ink = t.Plain.Faint
		}
	case y-1 >= from && y-1 < from+size:
		glyph, ink = text.Const("█"), t.Thumb
	}
	return Line{}.with(Run{glyph, Style{Ink: ink, Ground: ground}}, 1)
}

// To is the Top nearest to top that there can be.
func (b Bar) To(top int) int { return min(max(top, 0), max(b.Total-max(b.Room, 1), 0)) }

// Reach is the Top that has a row in sight after as little scrolling as can be.
func (b Bar) Reach(row int) int {
	top := b.To(b.Top)
	return b.To(max(min(top, row), row-b.Room+1))
}

// Press is the Top that a press at row y asks for: a row up or down on an
// arrow, and on the track the one that brings the middle of the thumb there.
func (b Bar) Press(y int) int {
	if !b.Shown() {
		return b.Top
	}
	top := b.Top
	switch {
	case y <= 0:
		top--
	case y >= b.Room-1:
		top++
	default:
		_, size := b.thumb()
		if span := b.Room - 2 - size; span > 0 {
			from := min(max(y-1-size/2, 0), span)
			top = (from*b.last() + span/2) / span
		}
	}
	return b.To(top)
}
