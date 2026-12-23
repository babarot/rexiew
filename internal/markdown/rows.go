package markdown

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	extast "github.com/yuin/goldmark/v2/extension/ast"

	"github.com/babarot/rexiew/internal/text"
)

// Kind is what a part of the text is.
type Kind uint8

const (
	Plain    Kind = iota
	Title         // the first level of heading
	Heading       // the others
	Quote         // text in a quote
	CodeSpan      // code among text
	CodeText      // a row of a piece of code
	Link          // the text of a link, or of the mark of a footnote
	URL           // where a link goes, in brackets after its text
	Summary       // what stands for a part that can be folded
	Mark          // what is drawn and not written: bullets, bars, the lines of a table
	Faint         // what matters less, and notes on what cannot be shown
)

// Style is what a run is, and how it is said.
type Style struct {
	Kind         Kind
	Bold, Italic bool
	// Dest is where the link goes that the run is of, as it is written. It is
	// empty where that is not told in full beside it, and for a place in the same
	// document.
	Dest string
}

// Run is text in one style.
type Run struct {
	Text text.Line
	Style
}

// Glue is how a row goes on from the one before it, for copying text over
// several rows.
type Glue uint8

const (
	NewLine Glue = iota // it does not
	Space               // the row before ended at a space, which is not shown
	Joined              // the row before ended in the middle of a word
)

// Row is one row of the screen. An empty one has no runs.
type Row struct {
	Runs []Run
	// Lead is how many of the runs are marks before the text. In a row that
	// is glued to the one before it they are not part of what goes on.
	Lead int
	Glue Glue
	// Code tells which part of a piece of code the row is, and is nil for
	// any other row. That part is the one run after the lead.
	Code *CodeRow
}

// CodeRow is a part of a line of code.
type CodeRow struct {
	// Index is the piece of code in Block.Code, and Line the line in it, from
	// 1.
	Index, Line int
	// From is where the row starts, in bytes of the line as text.Code shows
	// it.
	From int
}

// Pen measures text. It is the one the rest of the screen is drawn with: how
// wide some characters are is up to the terminal.
type Pen interface {
	// Next is the character of l that starts at byte from, as the reader
	// sees it: how many bytes and how many cells it has.
	Next(l text.Line, from int) (size, cells int)
}

// minText is how many cells are kept for the text, at the cost of the marks
// before it, as long as there are as many.
const minText = 12

// Rows lays the block out in rows of at most width cells. Without open, what
// is folded is left out, and a block can have no rows. The time it takes is in
// line with the size of the block.
func (b *Block) Rows(width int, open bool, pen Pen) []Row {
	if width < 1 {
		return nil
	}
	var out []Row
	for _, p := range b.pieces {
		if p.inside > 0 && !open {
			continue
		}
		if p.gap && len(out) > 0 {
			pad := fitRuns(p.pad, width, pen)
			out = append(out, Row{Runs: pad, Lead: len(pad)})
		}
		out = append(out, marked(p.body, p.lead, p.pad, width, open, pen)...)
	}
	return out
}

// marked lays a body out with marks before its rows.
func marked(body body, lead, pad []Run, width int, open bool, pen Pen) []Row {
	room := max(width-runsWidth(lead, pen), min(width, minText))
	lead, pad = fitRuns(lead, width-room, pen), fitRuns(pad, width-room, pen)
	rows := body.rows(room, open, pen)
	if len(lead) == 0 && len(pad) == 0 {
		return rows
	}
	for i := range rows {
		marks := pad
		if i == 0 {
			marks = lead
		}
		rows[i].Runs = append(slices.Clone(marks), rows[i].Runs...)
		rows[i].Lead += len(marks)
	}
	return rows
}

func runsWidth(runs []Run, pen Pen) int {
	w := 0
	for _, r := range runs {
		w += textWidth(r.Text, pen)
	}
	return w
}

// fitRuns cuts runs at a width.
func fitRuns(runs []Run, width int, pen Pen) []Run {
	var out []Run
	for _, r := range runs {
		end := cut(r.Text, 0, width, pen)
		if end > 0 {
			out = append(out, Run{r.Text.Slice(0, end), r.Style})
		}
		if end < len(r.Text.String()) {
			break
		}
		width -= textWidth(r.Text, pen)
	}
	return out
}

func textWidth(l text.Line, pen Pen) int {
	w := 0
	for i := 0; i < len(l.String()); {
		n, cells := pen.Next(l, i)
		i, w = i+n, w+cells
	}
	return w
}

// cut is where to end a row that starts at byte from.
func cut(l text.Line, from, width int, pen Pen) int {
	i, w := from, 0
	for i < len(l.String()) {
		n, cells := pen.Next(l, i)
		if w+cells > width {
			break
		}
		i, w = i+n, w+cells
	}
	return i
}

// styled is a line of text and its styles.
type styled struct {
	text text.Line
	runs []styleRun
}

// styleRun is a style, and the byte it ends before.
type styleRun struct {
	end   int
	style Style
}

// trimmed is s without the spaces at its ends.
func (s styled) trimmed() styled {
	all := s.text.String()
	start := len(all) - len(strings.TrimLeft(all, " "))
	return s.part(start, max(len(strings.TrimRight(all, " ")), start))
}

func (s styled) part(from, to int) styled {
	if from == 0 && to == len(s.text.String()) {
		return s
	}
	out := styled{text: s.text.Slice(from, to)}
	for _, r := range s.runs {
		if r.end > from && from < to {
			out.runs = append(out.runs, styleRun{min(r.end, to) - from, r.style})
		}
		if r.end >= to {
			break
		}
	}
	return out
}

// between are the runs of the bytes from up to to.
func (s styled) between(from, to int) []Run {
	var out []Run
	for i := sort.Search(len(s.runs), func(i int) bool { return s.runs[i].end > from }); from < to; i++ {
		// A run is empty when fit gave all of it to the one before.
		if end := min(s.runs[i].end, to); end > from {
			out = append(out, Run{s.text.Slice(from, end), s.runs[i].style})
			from = end
		}
	}
	return out
}

// fit makes s ready to be cut into rows: a character wider than a row gives
// way to "…", and one that is in two styles, as an accent after a word in
// bold is, takes the first of them.
func (s styled) fit(width int, pen Pen) styled {
	all := s.text.String()
	if isASCII(all) {
		return s
	}
	out := styled{runs: slices.Clone(s.runs)}
	var parts []text.Line
	from, moved, k := 0, 0, 0
	for i := 0; i < len(all); {
		n, cells := pen.Next(s.text, i)
		end := i + n
		for k < len(s.runs) && s.runs[k].end < end {
			if s.runs[k].end > i {
				out.runs[k].end = end + moved
			} else {
				out.runs[k].end = s.runs[k].end + moved
			}
			k++
		}
		if cells > width {
			parts = append(parts, s.text.Slice(from, i), text.Const("…"))
			// The styles that end with it end after what stands for it.
			moved += len("…") - n
			for j := k - 1; j >= 0 && s.runs[j].end > i; j-- {
				out.runs[j].end = end + moved
			}
			from = end
		}
		i = end
	}
	for ; k < len(s.runs); k++ {
		out.runs[k].end = s.runs[k].end + moved
	}
	out.text = text.Concat(append(parts, s.text.Slice(from, len(all)))...)
	return out
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// part of a line that is a row.
type rowPart struct {
	from, to int
	glue     Glue
}

// wrap breaks s, which is fit for the width, into rows: at a space, between
// two characters of a script without spaces, or where there is neither, in the
// middle of a word.
func (s styled) wrap(width int, pen Pen) []rowPart {
	all := s.text.String()
	var out []rowPart
	row, used, glue := 0, 0, NewLine
	stop, next, after := -1, 0, NewLine // the last place to break at
	emit := func(to, start int, with Glue) {
		out = append(out, rowPart{row, to, glue})
		row, used, glue, stop = start, 0, with, -1
	}
	for i := 0; i < len(all); {
		n, cells := pen.Next(s.text, i)
		if all[i] == ' ' && n == 1 {
			if i == row && i > 0 {
				i++
				row = i
				continue
			}
			if stop < 0 || all[i-1] != ' ' {
				stop = i
			}
			next, after = i+1, Space
			if used+cells > width {
				emit(stop, i+1, Space)
			} else {
				used += cells
			}
			i++
			continue
		}
		if used+cells > width && i > row {
			if stop >= 0 {
				i = next
				emit(stop, next, after)
			} else {
				emit(i, i, Joined)
			}
			continue
		}
		i, used = i+n, used+cells
		if i < len(all) && breaksAt(all, i) {
			stop, next, after = i, i, Joined
		}
	}
	if row < len(all) || len(out) == 0 {
		out = append(out, rowPart{row, len(all), glue})
	}
	return out
}

const (
	notFirst = "、。，．・：；？！ー々…‥）」』】〕〉》｝］ぁぃぅぇぉっゃゅょゎァィゥェォッャュョヮ゛゜"
	notLast  = "（「『【〔〈《｛［"
)

// breaksAt reports whether a row can end before byte i, between characters of
// a script without spaces. A closing mark does not start a row there, nor an
// opening one end it.
func breaksAt(s string, i int) bool {
	b, _ := utf8.DecodeRuneInString(s[i:])
	if b == ' ' {
		return false
	}
	a, _ := utf8.DecodeLastRuneInString(s[:i])
	return (unspaced(a) || unspaced(b)) && !strings.ContainsRune(notFirst, b) && !strings.ContainsRune(notLast, a)
}

// para is text that is broken into rows, in one line for each that the
// source ends by itself.
type para struct{ lines []styled }

func (p para) rows(width int, _ bool, pen Pen) []Row {
	if len(p.lines) == 0 {
		return []Row{{}}
	}
	var out []Row
	for _, l := range p.lines {
		l = l.fit(width, pen)
		for _, r := range l.wrap(width, pen) {
			out = append(out, Row{Runs: l.between(r.from, r.to), Glue: r.glue})
		}
	}
	return out
}

// title is the first heading, with a cell on each side for its ground.
type title struct{ para }

func (t title) rows(width int, open bool, pen Pen) []Row {
	if width < 3 {
		return t.para.rows(width, open, pen)
	}
	rows := t.para.rows(width-2, open, pen)
	side := Run{text.Const(" "), headingStyle(1)}
	for i := range rows {
		rows[i].Runs = slices.Concat([]Run{side}, rows[i].Runs, []Run{side})
		rows[i].Lead = 1
	}
	return rows
}

type rule struct{}

func (rule) rows(width int, _ bool, _ Pen) []Row {
	return []Row{{Runs: []Run{{text.Const("─").Repeat(width), Style{Kind: Mark}}}}}
}

// code is a piece of code, which no line of is left out or joined.
type code struct {
	index int
	lines []string
}

const codeIndent = "  "

func (c code) rows(width int, _ bool, pen Pen) []Row {
	indent := []Run{{text.Const(codeIndent), Style{Kind: Mark}}}
	if width <= len(codeIndent) {
		indent = nil
	}
	room := width - len(codeIndent)*len(indent)
	var out []Row
	for n, src := range c.lines {
		for _, r := range written(src, room, Style{Kind: CodeText}, pen) {
			if r.Code != nil {
				r.Code.Index, r.Code.Line = c.index, n+1
			}
			r.Runs, r.Lead = append(slices.Clip(indent), r.Runs...), len(indent)
			out = append(out, r)
		}
	}
	return out
}

// written is a line of the source as it is, cut where a row is full.
func written(src string, width int, style Style, pen Pen) []Row {
	l := text.Code(src)
	all := l.String()
	if all == "" {
		return []Row{{}}
	}
	var out []Row
	for i := 0; i < len(all); {
		row := Row{Code: &CodeRow{From: i}}
		if i > 0 {
			row.Glue = Joined
		}
		end := cut(l, i, width, pen)
		part := l.Slice(i, end)
		if end == i { // a character wider than the row
			n, _ := pen.Next(l, i)
			end, part, row.Code = i+n, text.Const("…"), nil
		}
		row.Runs = []Run{{part, style}}
		out = append(out, row)
		i = end
	}
	return out
}

// source is a block that is not rendered, as it is written.
type source struct {
	why   text.Line
	lines []string
}

func (s source) rows(width int, open bool, pen Pen) []Row {
	why := styled{s.why, []styleRun{{len(s.why.String()), Style{Kind: Faint}}}}
	out := para{[]styled{why}}.rows(width, open, pen)
	for _, src := range s.lines {
		for _, r := range written(src, width, Style{}, pen) {
			r.Code = nil
			out = append(out, r)
		}
	}
	return out
}

type table struct {
	align []extast.Alignment
	cells [][]para // by row, the head first
}

const (
	between = " │ "
	// minColumn is how narrow a column can get before the table is given up.
	minColumn = 4
)

func (t *table) rows(width int, open bool, pen Pen) []Row {
	mark := Style{Kind: Mark}
	widths, ok := t.widths(width, pen)
	if !ok {
		return t.loose(width, open, pen)
	}
	var out []Row
	for y, cells := range t.cells {
		height := 1
		parts := make([][]Row, len(cells))
		for x, c := range cells {
			if x < len(widths) {
				parts[x] = c.rows(widths[x], open, pen)
				height = max(height, len(parts[x]))
			}
		}
		for n := range height {
			row := Row{}
			owed := 0 // blank cells, put when something comes after them
			for x := range widths {
				var runs []Run
				if x < len(parts) && n < len(parts[x]) {
					runs = parts[x][n].Runs
				}
				if x > 0 {
					row.Runs = append(row.Runs, blank(owed)...)
					row.Runs = append(row.Runs, Run{text.Const(between), mark})
				}
				left, right := 0, widths[x]-runsWidth(runs, pen)
				switch t.align[x] {
				case extast.AlignRight:
					left, right = right, 0
				case extast.AlignCenter:
					left, right = right/2, right-right/2
				}
				row.Runs = append(append(row.Runs, blank(left)...), runs...)
				owed = right
			}
			out = append(out, row)
		}
		if y == 0 {
			line := make([]text.Line, 0, 2*len(widths))
			for x, w := range widths {
				if x > 0 {
					line = append(line, text.Const("─┼─"))
				}
				line = append(line, text.Const("─").Repeat(w))
			}
			out = append(out, Row{Runs: []Run{{text.Concat(line...), mark}}})
		}
	}
	return out
}

func blank(n int) []Run {
	if n <= 0 {
		return nil
	}
	return []Run{{text.Const(" ").Repeat(n), Style{Kind: Mark}}}
}

// widths are the columns: as wide as they are when there is room, else the
// widest ones give way until all fit.
func (t *table) widths(width int, pen Pen) ([]int, bool) {
	n := len(t.align)
	room := width - (n-1)*3
	if n == 0 || room < n {
		return nil, false
	}
	widths := make([]int, n)
	for i := range widths {
		widths[i] = 1
	}
	for _, row := range t.cells {
		for x, c := range row[:min(len(row), n)] {
			for _, l := range c.lines {
				widths[x] = max(widths[x], textWidth(l.text, pen))
			}
		}
	}
	sorted := slices.Sorted(slices.Values(widths))
	for i, w := range sorted {
		if most := room / (n - i); w > most {
			// This one and all that are wider get the same share.
			if most < minColumn {
				return nil, false
			}
			for x := range widths {
				widths[x] = min(widths[x], most)
			}
			break
		}
		room -= w
	}
	return widths, true
}

// loose is a table that has more columns than there is room for: the cells of
// a row one after the other.
func (t *table) loose(width int, open bool, pen Pen) []Row {
	var out []Row
	for y, cells := range t.cells {
		var f flow
		for x, c := range cells {
			if x > 0 {
				f.spans = append(f.spans, span{text: text.Const(between), style: Style{Kind: Mark}})
			}
			for i, l := range c.lines {
				if i > 0 {
					f.spans = append(f.spans, span{end: softEnd})
				}
				from := 0
				for _, r := range l.runs {
					f.spans = append(f.spans, span{text: l.text.Slice(from, r.end), style: r.style})
					from = r.end
				}
			}
		}
		if p := f.para(); p != nil {
			out = append(out, p.rows(width, open, pen)...)
		}
		if y == 0 {
			out = append(out, rule{}.rows(width, open, pen)...)
		}
	}
	return out
}

// looksAs reports whether two blocks are drawn the same, but for the numbers of
// a list.
func (b *Block) looksAs(o *Block) bool {
	return slices.EqualFunc(b.pieces, o.pieces, func(p, q *piece) bool {
		return p.gap == q.gap && sameMarks(p.lead, q.lead) && sameMarks(p.pad, q.pad) && sameBody(p.body, q.body)
	}) && slices.Equal(b.Code, o.Code)
}

func sameMarks(a, b []Run) bool {
	return slices.EqualFunc(a, b, func(a, b Run) bool {
		const number = "0123456789 "
		return a.Style == b.Style && strings.Trim(a.Text.String(), number) == strings.Trim(b.Text.String(), number)
	})
}

func sameBody(a, b body) bool {
	switch a := a.(type) {
	case *para:
		b, ok := b.(*para)
		return ok && a.same(*b)
	case title:
		b, ok := b.(title)
		return ok && a.same(b.para)
	case rule:
		_, ok := b.(rule)
		return ok
	case code:
		b, ok := b.(code)
		return ok && slices.Equal(a.lines, b.lines)
	case source:
		b, ok := b.(source)
		return ok && a.why.String() == b.why.String() && slices.Equal(a.lines, b.lines)
	case *table:
		b, ok := b.(*table)
		return ok && slices.Equal(a.align, b.align) && slices.EqualFunc(a.cells, b.cells, func(a, b []para) bool {
			return slices.EqualFunc(a, b, para.same)
		})
	case *summary:
		b, ok := b.(*summary)
		return ok && a.text.same(b.text) && a.fold.folds == b.fold.folds
	}
	return false
}

func (p para) same(o para) bool {
	return slices.EqualFunc(p.lines, o.lines, func(a, b styled) bool {
		return a.text.String() == b.text.String() && slices.Equal(a.runs, b.runs)
	})
}
