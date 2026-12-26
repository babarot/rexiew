package diffpane

import (
	"slices"
	"sort"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/match"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// maxMarks is how many times words are marked in one line. A file can be one
// line of a million letters.
const maxMarks = 2_000

// finding is the words that are looked for in the file.
type finding struct {
	on    bool
	words string
	// diff is what rows are of: those that have the words, each once.
	diff *diff.Diff
	rows []int
	// from is the row that the search started at, where it goes back to when
	// nothing is found.
	from int
}

// StartFind begins to look for words, from the cursor on, and shows none yet.
func (p *Pane) StartFind() { p.find = finding{on: true, diff: p.content.Diff, from: p.cursor} }

// EndFind takes the marks away. The cursor stays where it is.
func (p *Pane) EndFind() { p.find = finding{} }

// Find marks words in every line that has them, those of the old version too,
// and puts the cursor on the first line at or after where the search started,
// else on the first of all. What is folded away is counted and passed over, so
// that nothing opens with each letter that is typed. When there is nothing to
// go to, the cursor goes back to where the search started.
func (p *Pane) Find(words string) {
	p.Mark(words)
	if !p.ready() {
		return
	}
	seen := func(r int) bool { return p.hidden(r) == nil }
	i := slices.IndexFunc(p.find.rows, func(r int) bool { return r >= p.find.from && seen(r) })
	if i < 0 {
		i = slices.IndexFunc(p.find.rows, seen)
	}
	if i < 0 {
		p.land(p.find.from)
		return
	}
	p.land(p.find.rows[i])
}

// Mark is Find without going anywhere.
func (p *Pane) Mark(words string) {
	p.find.on, p.find.words, p.find.diff = true, words, nil
	p.look()
}

// look finds the rows with the words, when the file is another one by now.
func (p *Pane) look() {
	f := &p.find
	if !f.on || f.diff == p.content.Diff {
		return
	}
	f.diff, f.rows = p.content.Diff, nil
	if !p.hasLines() || f.words == "" {
		return
	}
	for i, r := range f.diff.Rows {
		if match.Index(r.Text, f.words) >= 0 {
			f.rows = append(f.rows, i)
		}
	}
}

// Found is how many lines have the words, and which of them, counted from 1,
// the cursor is on: 0 when it is on none.
func (p *Pane) Found() (at, n int) {
	n = len(p.find.rows)
	if i, ok := slices.BinarySearch(p.find.rows, p.cursor); ok && p.on == "" && p.hidden(p.cursor) == nil {
		at = i + 1
	}
	return at, n
}

// NextFound puts the cursor on the next line with the words, or on the one
// before when by is below 0, and opens the fold it is in. After the last comes
// the first. The search goes on from there.
func (p *Pane) NextFound(by int) {
	rows := p.find.rows
	if len(rows) == 0 || !p.ready() {
		return
	}
	at, _ := p.Found()
	i := sort.SearchInts(rows, p.cursor) // the first at or after the cursor
	switch {
	case by < 0 && p.on != "": // the box is after its line
		i = sort.SearchInts(rows, p.cursor+1) - 1
	case by < 0:
		i--
	case at > 0 || p.on != "":
		i = sort.SearchInts(rows, p.cursor+1)
	}
	row := rows[(i+len(rows))%len(rows)]
	p.unfold(row)
	p.land(row)
	p.find.from = row
}

// LastLine is the number of the last line that ToLine can go to, and 0 when
// there is none.
func (p *Pane) LastLine() int {
	if !p.hasLines() {
		return 0
	}
	last := 0
	for _, r := range p.content.Diff.Rows {
		last = max(last, p.number(r))
	}
	return last
}

// number is the number a line is asked for by: that of the new version, and of
// the old one only when there is no new one.
func (p *Pane) number(r diff.Row) int {
	if p.content.Deleted {
		return r.Old
	}
	return r.New
}

// ToLine puts the cursor on the line with a number, opens the fold it is in,
// and reports whether there is one. Before the first line and after the last it
// is that one.
func (p *Pane) ToLine(n int) bool {
	last := p.LastLine()
	if last == 0 || !p.ready() {
		return false
	}
	n = min(max(n, 1), last)
	row := slices.IndexFunc(p.content.Diff.Rows, func(r diff.Row) bool { return p.number(r) == n })
	p.unfold(row)
	p.land(row)
	return true
}

// LineNow is the line that the cursor is on in the file as it is now, to open
// it elsewhere: of a deleted line it is the one after it, of a fold the first in
// it and of a block its first. It is 0 when the file has no lines now.
func (p *Pane) LineNow() int {
	c, ok := p.Cursor()
	if !ok {
		return 0
	}
	rows, at := p.content.Diff.Rows, c.Row
	if c.Comment != "" { // the row is that of the comment, also in a block
		at = p.cursor
	}
	for _, r := range rows[at:] {
		if r.New != 0 {
			return r.New
		}
	}
	return p.lineAt(at)
}

// land puts the cursor on a row that is not folded away. Where that was out of
// sight, it comes to a third of the height, so that what is around it shows.
func (p *Pane) land(row int) {
	if f := p.hidden(row); f != nil { // it is folded since the search started
		row = f.start
	}
	p.ClearChoice()
	p.cursor, p.within, p.on = row, 0, ""
	if p.height <= 0 {
		return
	}
	i := p.at()
	y, last := p.tops[i], p.tops[i+1]-1
	if p.heightOf(i) > p.sight() || p.blocks != nil {
		y = p.heightAt(row) + p.wrappedAt(row)
		last = y
		if p.heightOf(i) > p.sight() {
			p.within = min(y-p.tops[i], p.heightOf(i)-1)
		}
	}
	if y < p.seen() || last >= p.top+p.height {
		p.scrollTo(y - p.height/3)
	}
	p.showAcross(row)
	p.follow(p.settings.ScrollOff)
}

// column is the byte of the line at row, as it is shown, that has the words
// first, and where they end.
func (p *Pane) column(row int) (start, end int, ok bool) {
	src := p.content.Diff.Rows[row].Text
	if !p.find.on {
		return 0, 0, false
	}
	at := match.Index(src, p.find.words)
	if at < 0 {
		return 0, 0, false
	}
	return len(p.shown(src[:at]).String()), len(p.shown(src[:at+len(p.find.words)]).String()), true
}

func (p *Pane) side(row int) int {
	if p.split && p.content.Diff.Rows[row].Kind != diff.Deleted {
		return 1
	}
	return 0
}

// wrappedAt is the row of the screen, of those a line takes, that has the words.
func (p *Pane) wrappedAt(row int) int {
	start, _, ok := p.column(row)
	if !ok || p.blocks != nil {
		return 0
	}
	starts := p.shape(row, p.code[p.side(row)]).starts
	return max(sort.SearchInts(starts, start+1)-1, 0)
}

// showAcross scrolls sideways when the words are out of sight at a side.
func (p *Pane) showAcross(row int) {
	if p.settings.Wrap || p.blocks != nil {
		return
	}
	start, end, ok := p.column(row)
	if !ok {
		return
	}
	line, room := p.shown(p.content.Diff.Rows[row].Text), p.code[p.side(row)]
	from := p.pen.Width(line.Slice(0, start))
	to := from + p.pen.Width(line.Slice(start, end))
	// The last cell can be taken by the mark of a line that goes on.
	if from < p.across || to > p.across+room-1 {
		p.across = min(max(from-room/3, 0), p.maxAcross())
	}
}

// marks are the places of the words in the line at row, by the bytes of what is
// shown of it. Those of a long line are kept with its shape.
func (p *Pane) marks(row int, s *shaped) []diff.Span {
	if !p.find.on || p.find.words == "" {
		return nil
	}
	if s.markedFor == p.find.words {
		return s.marked
	}
	src := p.content.Diff.Rows[row].Text
	found := match.All(src, p.find.words, maxMarks)
	out := make([]diff.Span, len(found))
	shown := highlight.Offsets(src, func(part string) int { return len(p.shown(part).String()) })
	for i, at := range found {
		start := shown(at)
		out[i] = diff.Span{Start: start, End: shown(at + len(p.find.words))}
	}
	s.markedFor, s.marked = p.find.words, out
	return out
}

// foundFill is the ground of the words, which is stronger on the line of the
// cursor.
func (p *Pane) foundFill(cursor bool) theme.Fill {
	if cursor {
		return p.theme.MatchCursor
	}
	return p.theme.Match
}

// markDrawn marks the words in a row that is drawn already, as in rendered
// Markdown, where what is shown is not the text of the lines. Words that go on
// in the next row are not marked.
func (p *Pane) markDrawn(l draw.Line, cursor bool) draw.Line {
	if !p.find.on || p.find.words == "" {
		return l
	}
	return MarkWords(p.pen, l, p.find.words, p.foundFill(cursor), cursor)
}

// MarkWords is l with words marked wherever they are in it.
func MarkWords(pen draw.Pen, l draw.Line, words string, fill theme.Fill, strong bool) draw.Line {
	found := match.All(l.Plain(), words, maxMarks)
	if len(found) == 0 {
		return l
	}
	var out []draw.Run
	at := 0 // of the run in the line
	for _, r := range l.Runs() {
		size := len(r.Text.String())
		for from := 0; from < size; {
			for len(found) > 0 && found[0]+len(words) <= at+from {
				found = found[1:]
			}
			to, style := size, r.Style
			if len(found) > 0 {
				if start := found[0] - at; start > from {
					to = min(to, start)
				} else {
					to = min(to, start+len(words))
					style.Ink, style.Ground, style.Bold = fill.Text, fill.Ground, r.Bold || strong
				}
			}
			to = pen.Boundary(r.Text, from, to)
			out = append(out, draw.Run{Text: r.Text.Slice(from, to), Style: style})
			from = to
		}
		at += size
	}
	return pen.Line(out...)
}
