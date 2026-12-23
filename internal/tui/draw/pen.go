// Package draw is the parts every pane is drawn with: text cut and padded to
// a width in cells, lines of text with their colors, frames, the scrollbar,
// and the places of the screen that can be pressed.
//
// The text others wrote comes in as the types of package text only, so
// nothing here can put a raw string from a file or from Git on the screen.
package draw

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/text"
)

// Pen measures text and makes lines of it.
//
// How many cells an emoji made of several takes depends on the terminal, so
// everything that measures goes through a Pen. The zero value measures as
// Bubble Tea does until the terminal has told that it draws such a character
// as one (mode 2027); from then on Widths is to be ansi.GraphemeWidth, as it
// is in Bubble Tea.
type Pen struct{ Widths ansi.Method }

// next is the first character of s as the reader sees it, with its accents:
// how many bytes and how many cells it has.
func (p Pen) next(s string) (size, cells int) {
	// Nothing joins two ASCII characters.
	if s[0] < 0x80 && (len(s) == 1 || s[1] < 0x80) {
		return 1, 1
	}
	c, w := ansi.FirstGraphemeCluster(s, p.Widths)
	return len(c), w
}

// Next is the character of l that starts at byte from, as the reader sees it:
// how many bytes and how many cells it has. There must be one.
func (p Pen) Next(l text.Line, from int) (size, cells int) { return p.next(l.String()[from:]) }

// Width is how many cells l takes.
func (p Pen) Width(l text.Line) int { return p.width(l.String()) }

func (p Pen) width(s string) int {
	w := 0
	for i := 0; i < len(s); {
		n, cells := p.next(s[i:])
		i, w = i+n, w+cells
	}
	return w
}

// Part is what a range of cells holds of a text.
type Part struct {
	// Start and End are the bytes of the text.
	Start, End int
	// Lead is how many cells to leave blank before it, where the range
	// starts inside a wide character. Such a character is not in the part,
	// nor is one that the range ends in.
	Lead int
	// Width is the cells of the text, without Lead.
	Width int
}

// Part is the part of l from one cell up to another. The time it takes grows
// with to and not with the length of l.
func (p Pen) Part(l text.Line, from, to int) Part {
	s := l.String()
	i, at := 0, 0
	for i < len(s) && at < from {
		n, cells := p.next(s[i:])
		i, at = i+n, at+cells
	}
	if at < from { // l ends before
		return Part{Start: i, End: i}
	}
	out := Part{Start: i, End: i, Lead: min(at, max(to, from)) - max(from, 0)}
	for i < len(s) {
		n, cells := p.next(s[i:])
		if at+cells > to {
			break
		}
		i, at = i+n, at+cells
		out.End, out.Width = i, out.Width+cells
	}
	return out
}

// Boundary is the first place at or after byte at of l where a character
// starts, looking from byte from, which must be such a place. Colors change
// only there: an accent goes with its letter.
func (p Pen) Boundary(l text.Line, from, at int) int {
	s := l.String()
	if at >= len(s) {
		return len(s)
	}
	if at > 0 && s[at] < 0x80 && s[at-1] < 0x80 {
		return at
	}
	for from < at {
		n, _ := p.next(s[from:])
		from += n
	}
	return from
}

// Wrap tells where each row starts, in bytes, when code is broken into rows
// of at most w cells. The first is 0. A row ends after a space, a comma or an
// opening bracket when there is one near its end, else in the middle of a
// word. Nothing is left out, so the rows together are l. A character wider
// than w has a row to itself.
func (p Pen) Wrap(l text.Line, w int) []int {
	s := l.String()
	starts := []int{0}
	row, used, stop := 0, 0, 0
	for i := 0; i < len(s); {
		n, cells := p.next(s[i:])
		if used+cells > w && i > row {
			if stop > row {
				i = stop
			}
			starts = append(starts, i)
			row, used = i, 0
			continue
		}
		i, used = i+n, used+cells
		if used > w*6/10 && strings.IndexByte(" ,([", s[i-1]) >= 0 {
			stop = i
		}
	}
	return starts
}

// WrapWords breaks a sentence into rows of at most w cells, between words
// where it can. The spaces at a break are left out.
func (p Pen) WrapWords(l text.Line, w int) []text.Line {
	s := l.String()
	var rows []text.Line
	row, used := 0, 0 // where the row starts, and its cells
	stop := 0         // the end of its last whole word
	for i := 0; i < len(s); {
		n, cells := p.next(s[i:])
		space := s[i] == ' ' && n == 1
		switch {
		case space && i == row && len(rows) > 0:
			row = i + n
			i = row
			continue
		case space && (i == 0 || s[i-1] != ' '):
			stop = i
		}
		if used+cells > w && i > row {
			if stop > row {
				i = stop
			}
			rows = append(rows, l.Slice(row, i))
			row, used = i, 0
			continue
		}
		i, used = i+n, used+cells
	}
	if row < len(s) || len(rows) == 0 {
		rows = append(rows, l.Slice(row, len(s)))
	}
	return rows
}
