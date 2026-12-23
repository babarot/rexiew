package diffpane

import (
	"slices"
	"sort"
	"strings"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/mdrow"
)

// itemKind is what an item is.
type itemKind uint8

const (
	lineItem  itemKind = iota // a is the row
	pairItem                  // a is the old row and b the new, or -1
	foldItem                  // the rows from a up to b
	boxItem                   // the box of a comment, a in boxes
	offerItem                 // the buttons below a line that was pressed
	blockItem                 // a block of Markdown, a its first row and b in Rendered.Items
)

// item is what the cursor steps over: a line, two side by side, a fold, a block
// or the box of a comment. Only on the buttons it cannot be.
type item struct {
	kind itemKind
	a, b int32
}

// fold is a run of unchanged rows, hidden unless it was opened.
type fold struct {
	start, end int
	open       bool
	next       *diff.Hunk // the hunk after it, or nil at the end of the file
}

// layout is what is known of the whole file at one width. First come the
// lines, which take long to measure, and then what is put between them, which
// changes with every row that is written.
type layout struct {
	lines  []item  // without the boxes
	high   []int32 // the rows of the screen each of them takes
	lineOf []int32 // the one of them each row of the diff is in
	boxes  []box   // in the order they are drawn

	items  []item
	itemOf []int32 // the item each row of the diff is in
	// tops is the row of the screen each item starts at, and at the end how
	// many there are.
	tops  []int
	folds []fold
	split bool
	// code are the cells for the code, of the old and the new side. They
	// differ by one at most, and only side by side.
	code [2]int
	// widest is the widest line, when lines do not wrap.
	widest int
	// long are the lines too long to be broken into rows for each frame.
	long map[longKey]*shaped
	// blocks are the rows of the blocks, and nil when lines are shown.
	blocks *mdrow.Rows
}

type longKey struct {
	row, width int
}

// shaped is a line as it is shown, and where each of its rows starts.
type shaped struct {
	text text.Line
	// code is where the code ends in text. After it stands how the line ends.
	code   int
	starts []int
	spans  *spans // nil until it is drawn
	// marked are the words that are looked for, and markedFor which those are.
	marked    []diff.Span
	markedFor string
}

// longLine is the length from which a line is kept as it was broken.
const longLine = 2_000

// minCode is the narrowest the code is laid out. In a pane with less room
// than that the rows are cut.
const minCode = 8

// digitsOf is how wide the line numbers are.
func digitsOf(d *diff.Diff) int {
	last := 0
	for _, r := range d.Rows {
		last = max(last, r.Old, r.New)
	}
	return max(len(text.Int(last).String()), 3)
}

// build lays the file out: its items, and how high each is.
func (p *Pane) build() {
	defer p.checkPick()
	p.layout = layout{long: map[longKey]*shaped{}}
	if !p.hasLines() {
		return
	}
	room := p.width - 1 // the scrollbar's column
	if r := p.content.Rendered; r != nil && len(r.Items) > 0 {
		p.code[0] = max(room-blockLead, minBlock)
		p.code[1] = p.code[0]
		p.blocks = mdrow.Layout(r.Doc, p.code[0], true, p.pen)
		p.placeBlocks()
		p.finish()
		return
	}
	p.split = p.settings.View == config.ViewSplit && !p.narrow && !p.content.Whole && room >= MinSplitWidth
	switch {
	case p.split:
		half := (room - 3) / 2
		p.code = [2]int{half - p.gutter(), room - 3 - half - p.gutter()}
	default:
		p.code[0] = max(room-p.gutter(), minCode)
		p.code[1] = p.code[0]
	}
	p.placeLines()
	p.finish()
	p.across = min(p.across, p.maxAcross())
}

// finish measures the lines or the blocks, and puts the boxes between them.
func (p *Pane) finish() {
	p.high = make([]int32, len(p.lines))
	for i, it := range p.lines {
		p.high[i] = int32(p.measure(it))
	}
	p.makeBoxes()
	p.place()
}

// place puts the boxes and the buttons between the lines. It goes over all
// lines, but measures none.
func (p *Pane) place() {
	offer := -1
	if n, ok := p.offerBelow(); ok {
		offer = n
	}
	size := len(p.lines) + len(p.boxes)
	if offer >= 0 {
		size++
	}
	p.tops = make([]int, size+1)
	if size == len(p.lines) {
		p.items, p.itemOf = p.lines, p.lineOf
		for i, h := range p.high {
			p.tops[i+1] = p.tops[i] + int(h)
		}
		return
	}
	p.items = make([]item, 0, size)
	add := func(it item, height int) {
		n := len(p.items)
		p.items = append(p.items, it)
		p.tops[n+1] = p.tops[n] + height
	}
	at := make([]int32, len(p.lines)) // the item of each line
	next := 0
	for i, it := range p.lines {
		at[i] = int32(len(p.items))
		add(it, int(p.high[i]))
		if i == offer {
			add(item{kind: offerItem, a: int32(i)}, 1)
		}
		for ; next < len(p.boxes) && p.boxes[next].below == i; next++ {
			p.boxes[next].item = len(p.items)
			add(item{kind: boxItem, a: int32(next)}, p.boxHeight(&p.boxes[next]))
		}
	}
	p.itemOf = make([]int32, len(p.lineOf))
	for r, i := range p.lineOf {
		p.itemOf[r] = at[i]
	}
	for i := range p.boxes {
		b := &p.boxes[i]
		b.first, b.last = int(at[b.above]), int(at[b.below])
	}
}

// gutter is how many cells stand before the code: of a side alone when side
// by side, else of the whole row.
func (p *Pane) gutter() int {
	switch {
	case p.split: // number, space, sign, space
		return p.digits + 3
	case p.content.Whole: // cursor, range, number, two spaces
		return p.digits + 4
	case p.narrow: // cursor, range, number, space, sign, space
		return p.digits + 5
	}
	return 2*p.digits + 6
}

// sideAt is the cell of the pane that the old side starts at, 0, or the new one, 1.
// The first has the two cells before every line.
func (p *Pane) sideAt(n int) int {
	if n == 0 {
		return 0
	}
	return p.codeAt(0) + p.code[0] + 1
}

// codeAt is the cell of the pane that the code of a side starts at.
func (p *Pane) codeAt(n int) int {
	switch {
	case !p.split:
		return p.gutter()
	case n == 0:
		return 2 + p.gutter()
	}
	return p.sideAt(1) + p.gutter()
}

func (p *Pane) placeLines() {
	d := p.content.Diff
	p.lineOf = make([]int32, len(d.Rows))
	p.lines = make([]item, 0, len(d.Rows))
	add := func(it item) {
		n := int32(len(p.lines))
		p.lines = append(p.lines, it)
		switch it.kind {
		case lineItem:
			p.lineOf[it.a] = n
		case pairItem:
			for _, r := range [2]int32{it.a, it.b} {
				if r >= 0 {
					p.lineOf[r] = n
				}
			}
		case foldItem:
			for r := it.a; r < it.b; r++ {
				p.lineOf[r] = n
			}
		}
	}
	addRows := func(start, end int) {
		if p.split {
			for _, pr := range d.Pairs(start, end) {
				add(item{pairItem, int32(pr.Old), int32(pr.New)})
			}
			return
		}
		for i := start; i < end; i++ {
			add(item{lineItem, int32(i), -1})
		}
	}
	addSame := func(start, end int, next *diff.Hunk) {
		if end-start < 2 { // a fold would take as much room
			addRows(start, end)
			return
		}
		f := fold{start: start, end: end, next: next, open: p.isOpened(start, end)}
		if !f.open && p.endsIn(start, end) {
			// A comment is always in sight. The lines stay open when it is
			// gone, so that nothing moves then.
			f.open = true
			p.opened = append(p.opened, lines{d.Rows[start].Old, d.Rows[end-1].Old})
		}
		p.folds = append(p.folds, f)
		if f.open {
			addRows(start, end)
		} else {
			add(item{foldItem, int32(start), int32(end)})
		}
	}
	at := 0
	for i := range p.content.Hunks {
		h := &p.content.Hunks[i]
		addSame(at, h.Start, h)
		addRows(h.Start, h.End)
		at = h.End
	}
	addSame(at, len(d.Rows), nil)
}

// isOpened reports whether the unchanged rows from start up to end were
// opened, or a part of them: what is open stays so when a change in the middle
// makes two folds of one, or when one that went makes one of two.
func (p *Pane) isOpened(start, end int) bool {
	if len(p.opened) == 0 {
		return false
	}
	rows := p.content.Diff.Rows
	from, to := rows[start].Old, rows[end-1].Old
	return slices.ContainsFunc(p.opened, func(l lines) bool { return l.from <= to && l.to >= from })
}

// hidden is the fold that row is folded away in, or nil.
func (p *Pane) hidden(row int) *fold {
	if f := p.foldAt(row); f != nil && !f.open {
		return f
	}
	return nil
}

// foldAt is the fold that row is in, open or not, or nil.
func (p *Pane) foldAt(row int) *fold {
	i := sort.Search(len(p.folds), func(i int) bool { return p.folds[i].end > row })
	if i < len(p.folds) && p.folds[i].start <= row {
		return &p.folds[i]
	}
	return nil
}

// measure is how many rows of the screen an item takes.
func (p *Pane) measure(it item) int {
	switch it.kind {
	case lineItem:
		return p.rowsOf(int(it.a), p.code[0])
	case pairItem:
		n := 1
		if it.a >= 0 {
			n = p.rowsOf(int(it.a), p.code[0])
		}
		if it.b >= 0 && (it.b != it.a || p.code[1] != p.code[0]) {
			n = max(n, p.rowsOf(int(it.b), p.code[1]))
		}
		return n
	case blockItem:
		return p.measureBlock(it)
	}
	return 1
}

// rowsOf is how many rows the line at row takes when the code has width
// cells.
func (p *Pane) rowsOf(row, width int) int {
	src := p.content.Diff.Rows[row].Text
	end := 0
	if e := p.ending(row); e.String() != "" {
		end = 1 + p.pen.Width(e)
	}
	if cells, ok := p.plainWidth(src, width-end); ok {
		if !p.settings.Wrap {
			p.widest = max(p.widest, cells+end)
		}
		return 1
	}
	s := p.newShape(row, width)
	if !p.settings.Wrap {
		p.widest = max(p.widest, p.pen.Width(s.text))
	}
	if len(src) >= longLine {
		p.long[longKey{row, width}] = s
	}
	return len(s.starts)
}

// plainWidth is how wide src is, when it is ASCII and fits in width: what most
// lines are, found without making anything.
func (p *Pane) plainWidth(src string, width int) (cells int, ok bool) {
	if len(src) > width {
		return 0, false
	}
	cells = len(src)
	for i := range len(src) {
		switch c := src[i]; {
		case c == '\t':
			cells += p.tabWidth() - 1
		case c < ' ' || c > '~':
			return 0, false
		}
	}
	return cells, cells <= width
}

// shape is the line at row as it is drawn in width cells.
func (p *Pane) shape(row, width int) *shaped {
	if s, ok := p.long[longKey{row, width}]; ok {
		return s
	}
	return p.newShape(row, width)
}

func (p *Pane) newShape(row, width int) *shaped {
	s := &shaped{text: p.shown(p.content.Diff.Rows[row].Text), starts: []int{0}}
	s.code = len(s.text.String())
	if e := p.ending(row); e.String() != "" {
		s.text = text.Concat(s.text, text.Const(" "), e)
	}
	if p.settings.Wrap {
		s.starts = p.pen.Wrap(s.text, width)
	}
	return s
}

// ending says how the line at row ends when that is what changed, since the
// text alone would be the same twice or would not tell. It is empty for a line
// that ends as lines do. A "\r\n" is told only where nothing else differs: a
// file can have it in every line.
func (p *Pane) ending(row int) text.Line {
	rows := p.content.Diff.Rows
	r := rows[row]
	if r.Kind == diff.Same || r.End == "\n" {
		return text.Line{}
	}
	alone := false
	if p.content.Pair != nil {
		if other := p.content.Pair(row); other >= 0 {
			if rows[other].End == r.End {
				return text.Line{}
			}
			alone = rows[other].Text == r.Text
		}
	}
	switch {
	case r.End == "":
		return text.Const("no newline at end")
	case alone:
		return text.Const("␍")
	}
	return text.Line{}
}

const narrowTab = 2

func (p *Pane) tabWidth() int {
	if p.narrow {
		return narrowTab
	}
	return p.pen.Width(text.Code("\t"))
}

// shown is a line of the file, or a part of one, as it is drawn.
func (p *Pane) shown(src string) text.Line {
	if !p.narrow || !strings.Contains(src, "\t") {
		return text.Code(src)
	}
	parts := make([]text.Line, 0, 8)
	for part := range strings.SplitSeq(src, "\t") {
		if len(parts) > 0 {
			parts = append(parts, text.Const(" ").Repeat(narrowTab))
		}
		parts = append(parts, text.Code(part))
	}
	return text.Concat(parts...)
}

// itemAt is the item that the row of the screen is of.
func (p *Pane) itemAt(row int) int {
	i := sort.Search(len(p.items), func(i int) bool { return p.tops[i+1] > row })
	return min(i, len(p.items)-1)
}

// total is how many rows of the screen the file takes.
func (p *Pane) total() int {
	if len(p.tops) == 0 {
		return 0
	}
	return p.tops[len(p.tops)-1]
}

// drawnOn is the first and the last line that the rows from from to to are on.
// Side by side the rows of a change are not in the order of the lines: those
// deleted come first, and the first added is beside the first of them.
func (p *Pane) drawnOn(from, to int) (first, last int) {
	first, last = int(p.lineOf[from]), int(p.lineOf[to])
	if last < first {
		first, last = last, first
	}
	if !p.split {
		return first, last
	}
	rows := p.content.Diff.Rows
	see := func(r int) bool {
		n := int(p.lineOf[r])
		first, last = min(first, n), max(last, n)
		return rows[r].Kind != diff.Same
	}
	// Only the changes the range starts and ends in can reach further.
	for r := from; r <= to && see(r); r++ {
	}
	for r := to; r >= from && see(r); r-- {
	}
	return first, last
}

func (p *Pane) heightOf(i int) int { return p.tops[i+1] - p.tops[i] }

// maxAcross is how far there is anything to scroll to at the right.
func (p *Pane) maxAcross() int {
	if p.settings.Wrap {
		return 0
	}
	over := max(p.widest-p.code[0], 0)
	return (over + sideways - 1) / sideways * sideways
}
