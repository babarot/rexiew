package field

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// stop is a place the cursor can be at: before a character as the reader sees
// it, or at the end of a line. What is between two stops of a line is drawn,
// deleted and gone over as one.
type stop struct {
	at    int // the byte of the whole text
	shown int // the byte of the line as it is shown
	cell  int // the cells before it in the line
}

// row is a row of the text on the screen.
type row struct {
	Row
	first, last int // its stops, without the last. The place where a line goes on is on the next row.
}

// Row is a row of a text that was broken to fit.
type Row struct {
	Text text.Line
	// Line is the line of the text it is of, from 0. A line can take several
	// rows.
	Line int
}

// layout is a text broken into rows of at most some cells.
type layout struct {
	stops []stop
	rows  []row
}

// clean is s with nothing in it but what one can write: no control characters
// besides tab and newline, nothing that turns the order of the text around,
// and one way to end a line. It is what a terminal or a web page put on the
// clipboard, or half of a character.
func clean(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n", "\u0085", "\n").Replace(s)
	return text.Clean(s).String()
}

// Wrap breaks a text into rows of at most cells, as a Field that has one cell
// more for its cursor shows it.
func Wrap(pen draw.Pen, s string, cells int) []Row {
	l := lay(pen, clean(s), max(cells, 1))
	out := make([]Row, len(l.rows))
	for i, r := range l.rows {
		out[i] = r.Row
	}
	return out
}

// lay breaks a clean text into rows. With cells 0 no line is broken.
func lay(pen draw.Pen, s string, cells int) layout {
	l := layout{stops: make([]stop, 0, len(s)+1)}
	at := 0
	for n := 0; ; n++ {
		src, _, more := strings.Cut(s[at:], "\n")
		first := len(l.stops)
		shown := text.Code(src)
		l.stops = addStops(l.stops, pen, src, shown, at)
		l.addRows(s, shown, n, first, cells)
		if !more {
			return l
		}
		at += len(src) + 1
	}
}

// addStops adds the places in a line of the text that starts at byte at.
func addStops(stops []stop, pen draw.Pen, src string, shown text.Line, at int) []stop {
	first := len(stops)
	stops = append(stops, stop{at: at})
	// A character of the text can be several on the screen, as a tab is, and
	// several can be one, as a letter and its accent are. A stop is where
	// both end.
	var end, char stop // of the characters of the text, and of those shown
	for end.at < len(src) {
		r, n := utf8.DecodeRuneInString(src[end.at:])
		if r >= ' ' && r <= '~' {
			end.shown++
		} else {
			end.shown += len(text.Code(src[end.at : end.at+n]).String())
		}
		end.at += n
		for char.shown < end.shown {
			size, cells := pen.Next(shown, char.shown)
			char.shown, char.cell = char.shown+size, char.cell+cells
		}
		if char.shown > end.shown {
			continue
		}
		s := stop{at + end.at, end.shown, char.cell}
		last := len(stops) - 1
		switch {
		case s.cell > stops[last].cell || last == first && end.at == len(src):
			stops = append(stops, s)
		case last > first: // it takes no room of its own, so it goes with what is before it
			stops[last] = s
		}
	}
	return stops
}

// addRows breaks the line whose stops are those from first on. It is broken
// after a space, or beside a character of two cells, since the scripts that
// have those put no spaces between words. Where there is neither, a word is
// broken. The spaces at a break stay in the row above, and are not shown where
// they do not fit.
func (l *layout) addRows(s string, shown text.Line, line, first, cells int) {
	stops := l.stops
	end := len(stops) - 1 // the end of the line
	width := func(i int) int { return stops[i+1].cell - stops[i].cell }
	space := func(i int) bool {
		at := stops[i].at
		return (s[at] == ' ' || s[at] == '\t') && stops[i+1].at == at+1
	}
	add := func(from, to, last int) {
		l.rows = append(l.rows, row{Row{shown.Slice(stops[from].shown, stops[to].shown), line}, from, last})
	}
	from, split, words := first, first, false
	for i := first; i < end; {
		if i > from && words && (space(i-1) && !space(i) || !space(i) && (width(i) > 1 || width(i-1) > 1)) {
			split = i
		}
		if cells > 0 && i > from && !space(i) && stops[i+1].cell-stops[from].cell > cells {
			if split > from {
				i = split
			}
			to := i
			for to > from && space(to-1) {
				to--
			}
			add(from, to, i)
			from, words = i, false
			continue
		}
		words = words || !space(i)
		i++
	}
	to := end
	for cells > 0 && to > from && space(to-1) && stops[to].cell-stops[from].cell > cells {
		to--
	}
	add(from, to, end+1)
}

// stopAt is the last stop that is not after byte at.
func (l *layout) stopAt(at int) int {
	return max(sort.Search(len(l.stops), func(i int) bool { return l.stops[i].at > at })-1, 0)
}

// rowAt is the row that a stop is in.
func (l *layout) rowAt(stop int) int {
	return sort.Search(len(l.rows), func(i int) bool { return l.rows[i].last > stop })
}

// column is the cells before a stop in its row.
func (l *layout) column(stop int) int {
	return l.stops[stop].cell - l.stops[l.rows[l.rowAt(stop)].first].cell
}

// near is the stop of a row that is at a column, or the last before it.
func (l *layout) near(row, column int) int {
	r := l.rows[row]
	start := l.stops[r.first].cell
	n := sort.Search(r.last-r.first, func(i int) bool { return l.stops[r.first+i].cell-start > column })
	return r.first + max(n-1, 0)
}

// kind is what a character is, to find the ends of words. Where a script puts
// no spaces between words, a word is a run of one script.
type kind uint8

const (
	apart kind = iota // spaces, and signs such as commas, between words
	letters
	hiragana
	katakana
	han
	symbols // emoji and the like
)

func kindOf(r rune) kind {
	switch {
	case unicode.Is(unicode.Hiragana, r):
		return hiragana
	case unicode.Is(unicode.Katakana, r), r == 'ー':
		return katakana
	case unicode.Is(unicode.Han, r):
		return han
	case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsMark(r), r == '_':
		return letters
	case unicode.Is(unicode.So, r):
		return symbols
	}
	return apart
}
