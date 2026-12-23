package markdown

import (
	"cmp"
	"iter"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/util"

	"github.com/babarot/rexiew/internal/text"
)

// piece is a part of a block with rows of its own.
type piece struct {
	// lead stands before the first row and pad before the others: the marks
	// of the quotes and items the piece is in.
	lead, pad []Run
	gap       bool // an empty row belongs before it
	inside    int  // how many folds it is in
	body      body
}

// body lays a piece out in rows of at most width cells, at least 1.
type body interface {
	rows(width int, open bool, pen Pen) []Row
}

// fold is a <details> of a message.
type fold struct {
	folds    bool // false when it is never closed, or is one too many
	from, to int  // the bytes of the source it takes
	first    int  // the first piece in it
	last     int  // the piece after it
}

// builder makes a Doc of what the parser finds.
type builder struct {
	p       *parsers
	defs    map[string]parser.LinkDefinition // by label, as the parser compares it
	src     string
	message bool
	doc     *Doc
	pieces  []*piece
	shown   int // the bytes links to definitions added

	open   []*fold // the <details> that are not closed yet
	opened int

	// The chunk being read: its text, where it starts, and what is known of
	// the item it is.
	text []byte
	base int
	item chunk
}

// context is what the parser keeps while it reads src. Some of it is places in
// the text, so every chunk has its own. It knows only the definitions that a
// link in src can use, since each chunk would take the time for all of them.
func (b *builder) context(src string) parser.Context {
	pc := parser.NewContext()
	if len(b.defs) == 0 {
		return pc
	}
	for label := range labels(src) {
		if def, ok := b.defs[util.ToLinkReference([]byte(label))]; ok {
			pc.AddLinkDefinition(def)
		}
	}
	return pc
}

// labels are the parts of src that can be the label of a definition, and some
// that cannot. A label has no bracket in it but one after a backslash.
func labels(src string) iter.Seq[string] {
	return func(yield func(string) bool) {
		open := -1
		for i := 0; i < len(src); i++ {
			switch c := src[i]; c {
			case '\\':
				if i+1 < len(src) && util.IsPunct(src[i+1]) {
					i++
				}
			case '[':
				open = i + 1
			case ']':
				if open >= 0 && !yield(unquoted(src[open:i])) {
					return
				}
				open = -1
			}
		}
	}
}

// unquoted is a label without the marks of a quote before its lines.
func unquoted(label string) string {
	if !strings.Contains(label, "\n") {
		return label
	}
	lines := strings.Split(label, "\n")
	for i := range lines[1:] {
		lines[i+1] = strings.TrimLeft(lines[i+1], " \t>")
	}
	return strings.Join(lines, "\n")
}

// start is the offset that a line starts at.
func (b *builder) start(line int) int {
	if line > len(b.doc.starts) {
		return len(b.src)
	}
	return b.doc.starts[line-1]
}

// lineOf is the line of an offset.
func (d *Doc) lineOf(at int) int {
	return max(sort.Search(len(d.starts), func(i int) bool { return d.starts[i] > at }), 1)
}

func (b *builder) lineOf(at int) int { return b.doc.lineOf(at) }

// lineEnd is the end of the line that an offset of the chunk is in.
func (b *builder) lineEnd(at int) int {
	at += b.base
	if n := strings.IndexByte(b.src[at:], '\n'); n >= 0 {
		return at + n
	}
	return len(b.src)
}

func (b *builder) lines(first, last int) string {
	return strings.TrimRight(b.src[b.start(first):b.start(last+1)], "\n")
}

// newBlock starts a block on a line. Should the one before start there too,
// it is that one that goes on.
func (b *builder) newBlock(first int) *Block {
	if n := len(b.doc.Blocks); n > 0 && b.doc.Blocks[n-1].First >= first {
		return &b.doc.Blocks[n-1]
	}
	b.doc.Blocks = append(b.doc.Blocks, Block{First: first, list: b.item.list})
	return &b.doc.Blocks[len(b.doc.Blocks)-1]
}

func (b *builder) front(lang string, end int) {
	b.code(b.newBlock(1), &level{}, false, lang, b.lines(1, end))
}

// finish sets what is only known when all blocks are.
func (b *builder) finish() {
	// The last line up to each that is not blank.
	filled := make([]int, len(b.doc.starts)+1)
	for i := range b.doc.starts {
		filled[i+1] = filled[i]
		if !isBlank(b.lines(i+1, i+1)) {
			filled[i+1] = i + 1
		}
	}
	blocks := b.doc.Blocks
	for i := range blocks {
		k := &blocks[i]
		k.Last = len(b.doc.starts)
		if i+1 < len(blocks) {
			k.Last = blocks[i+1].First - 1
		}
		k.Last = max(filled[k.Last], k.First)
		k.Gap = i > 0 && (k.list == 0 || k.list != blocks[i-1].list || filled[k.First-1] < k.First-1)
	}

	b.doc.folds = dropOpen(b.doc.folds)
	inside := make([]int, len(b.pieces)+1)
	for _, f := range b.doc.folds {
		if f.folds {
			inside[f.first]++
			inside[f.last]--
		}
	}
	n := 0
	for i, p := range b.pieces {
		n += inside[i]
		p.inside = n
	}
	for url, u := range b.doc.uses {
		u.seen = slices.ContainsFunc(u.pieces, func(i int) bool { return i < len(b.pieces) && b.pieces[i].inside == 0 })
		b.doc.uses[url] = u
	}
	slices.SortStableFunc(b.doc.unseen, func(x, y unseen) int { return cmp.Compare(x.from, y.from) })
}

// isBlank reports whether a line has nothing that the parser reads.
func isBlank(line string) bool { return strings.Trim(line, " \t\r\v\f") == "" }

// dropOpen leaves out the folds that are never closed: folding them would
// hide all the rest of a message.
func dropOpen(folds []*fold) []*fold {
	var out []*fold
	for _, f := range folds {
		if f.to == 0 {
			f.folds = false
			continue
		}
		out = append(out, f)
	}
	return out
}

// chunk makes the blocks of a part of the source.
func (b *builder) chunk(c chunk) {
	b.item = c
	b.base = b.start(c.first)
	src := b.src[b.base:b.start(c.last+1)]
	if c.why.String() == "" {
		b.text = []byte(src)
		root, err := b.p.parse(b.p.whole, b.context(src), src)
		switch {
		case err != nil:
			c.why = text.Const(failedNote)
		case len(b.p.large) > 0:
			c.why = text.Const(tooLargeNote)
		case len(b.p.deep) > 0:
			c.why = text.Const(tooDeepNote)
		default:
			inOrder(root)
			b.blocks(root, &level{}, false)
			return
		}
	}
	k := b.newBlock(c.first)
	b.add(k, &level{}, false, source{c.why, strings.Split(strings.TrimRight(src, " \t\r\n"), "\n")})
}

// blankBefore reports whether a blank line stands before a block.
func blankBefore(n ast.Node) bool {
	b, ok := n.(ast.BlockNode)
	return ok && b.HasBlankPreviousLines()
}

// inOrder puts a heading before the table that follows its text. The parser
// has it after the table when the line under the table underlines it.
func inOrder(parent ast.Node) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		if t := n.PreviousSibling(); t != nil && t.Kind() == extast.KindTable && n.Kind() == ast.KindHeading && n.Pos() < t.Pos() {
			parent.InsertBefore(t, n)
			n = t
		}
		if _, ok := n.(ast.BlockNode); ok {
			inOrder(n)
		}
	}
}

// level is what a block is in: quotes, items of lists, footnotes.
type level struct {
	marks []*mark
	quote bool
}

// mark stands before the rows of what is in a quote or an item.
type mark struct {
	lead, pad Run
	used      bool // the lead has been shown
	at        int  // where the item starts
}

func (l *level) with(m *mark) *level {
	return &level{append(slices.Clip(l.marks), m), l.quote}
}

func (l *level) kind() Kind {
	if l.quote {
		return Quote
	}
	return Plain
}

func (b *builder) add(k *Block, l *level, gap bool, body body) {
	p := &piece{gap: gap && len(k.pieces) > 0, body: body}
	fresh := false
	for _, m := range l.marks {
		fresh = fresh || !m.used
		p.pad = append(p.pad, m.pad)
	}
	p.lead = p.pad
	if fresh {
		p.lead = nil
		for _, m := range l.marks {
			if m.used {
				p.lead = append(p.lead, m.pad)
			} else {
				p.lead = append(p.lead, m.lead)
			}
			m.used = true
		}
	}
	k.pieces = append(k.pieces, p)
	b.pieces = append(b.pieces, p)
}

// blocks makes blocks of what is in parent, the text itself or an item. In
// an item everything up to a list in it is one block.
func (b *builder) blocks(parent ast.Node, l *level, inItem bool) {
	var k *Block
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		if list, ok := n.(*ast.List); ok {
			k = nil
			b.items(list, func(item *ast.ListItem, m *mark) {
				in := l.with(m)
				b.blocks(item, in, true)
				if !m.used {
					b.add(b.newBlock(b.firstLine(m.at, in)), in, false, &para{})
				}
			})
			continue
		}
		if k == nil || !inItem && !b.goesOn(n, b.base) {
			k = b.newBlock(b.firstLine(startOf(n), l))
		}
		b.node(k, n, l, blankBefore(n))
	}
}

// firstLine is the line that a block starts on whose content starts at an
// offset of the chunk: that of the first mark shown with it.
func (b *builder) firstLine(at int, l *level) int {
	for _, m := range l.marks {
		if !m.used {
			at = min(at, m.at)
		}
	}
	return b.lineOf(b.base + at)
}

// items goes through a list, with the mark for each item.
func (b *builder) items(list *ast.List, do func(*ast.ListItem, *mark)) {
	number := list.Start
	if b.item.number >= 0 && list.Parent().Kind() == ast.KindDocument {
		number = b.item.number
	}
	for n := list.FirstChild(); n != nil; n = n.NextSibling() {
		item, ok := n.(*ast.ListItem)
		if !ok {
			continue
		}
		lead := "• "
		if list.IsOrdered() {
			lead = strconv.Itoa(number) + string(rune(list.Marker)) + " "
			number++
		}
		pad := text.Const(" ").Repeat(len([]rune(lead)))
		if status, ok := extension.TaskStatusOf(item); ok {
			box := "[ ] "
			if status == extension.TaskStatusCompleted {
				box = "[x] "
			}
			if !list.IsOrdered() {
				lead = ""
			}
			lead += box
		}
		do(item, &mark{at: max(item.Pos(), 0),
			lead: Run{text.Code(lead), Style{Kind: Mark}}, pad: Run{pad, Style{Kind: Mark}}})
	}
}

// inner adds what is in a container to its block.
func (b *builder) inner(k *Block, parent ast.Node, l *level) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		b.node(k, n, l, blankBefore(n))
	}
}

// node adds a block of the parser to one of the Doc.
func (b *builder) node(k *Block, n ast.Node, l *level, gap bool) {
	switch n := n.(type) {
	case *ast.Paragraph:
		f := b.inline(n, Style{Kind: l.kind()})
		if p := f.para(); p != nil {
			b.add(k, l, gap, p)
		}
		b.closeAt(f.closed, n)
	case *ast.Heading:
		f := b.inline(n, headingStyle(n.Level))
		b.heading(k, l, gap, n.Level, f)
		b.closeAt(f.closed, n)
	case *ast.LinkReferenceDefinition:
		b.definition(n)
	case *ast.CodeBlock:
		lang, _ := n.Language(b.text)
		b.info(n, lang)
		b.code(k, l, gap, lang, strings.TrimSuffix(n.Value.Str(b.text), "\n"))
	case *ast.ThematicBreak:
		b.add(k, l, gap, rule{})
	case *ast.HTMLBlock:
		b.html(k, l, gap, n)
	case *extast.Table:
		t, closed := b.table(n, l)
		b.add(k, l, gap, t)
		b.closeAt(closed, n)
	case *ast.List:
		first := true
		b.items(n, func(item *ast.ListItem, m *mark) {
			b.within(k, item, l.with(m), m, gap && first || !first && item.HasBlankPreviousLines())
			first = false
		})
	case *ast.Blockquote:
		bar := Run{text.Const("│ "), Style{Kind: Mark}}
		m := &mark{lead: bar, pad: bar}
		in := l.with(m)
		in.quote = true
		b.within(k, n, in, m, gap)
	case *extast.FootnoteDefinition:
		m := &mark{lead: Run{text.Code("[^" + n.Label.Str(b.text) + "]: "), Style{Kind: Link}},
			pad: Run{text.Const("  "), Style{Kind: Mark}}}
		b.within(k, n, l.with(m), m, gap)
	}
}

// within adds a container, whose mark is shown even when it is empty.
func (b *builder) within(k *Block, n ast.Node, l *level, m *mark, gap bool) {
	at := len(b.pieces)
	filled := len(k.pieces) > 0
	b.inner(k, n, l)
	if !m.used {
		b.add(k, l, gap, &para{})
	}
	if at < len(b.pieces) {
		b.pieces[at].gap = gap && filled
	}
}

func headingStyle(level int) Style {
	if level == 1 {
		return Style{Kind: Title, Bold: true}
	}
	return Style{Kind: Heading, Bold: true}
}

// heading adds a heading with what f holds. One that says nothing is still
// shown by its mark, unless it is a title.
func (b *builder) heading(k *Block, l *level, gap bool, level int, f *flow) {
	p := f.para()
	if level == 1 {
		if p != nil {
			b.add(k, l, gap, title{*p})
		}
		return
	}
	marks := &flow{b: b}
	marks.add(strings.Repeat("#", level)+" ", headingStyle(level))
	marks.spans = append(marks.spans, f.spans...)
	b.add(k, l, gap, marks.para())
}

func (b *builder) code(k *Block, l *level, gap bool, lang, src string) {
	src = strings.ReplaceAll(src, "\r", "")
	b.add(k, l, gap, code{len(k.Code), strings.Split(src, "\n")})
	k.Code = append(k.Code, Code{lang, src})
}

// table reads the cells of a table, and how many folds are closed in it.
func (b *builder) table(n *extast.Table, l *level) (*table, int) {
	t := &table{}
	closed := 0
	row := func(cells ast.Node, bold bool) {
		var out []para
		for c := cells.FirstChild(); c != nil; c = c.NextSibling() {
			f := b.inline(c, Style{Kind: l.kind(), Bold: bold})
			closed += f.closed
			p := f.para()
			if p == nil {
				p = &para{}
			}
			out = append(out, *p)
			if cell, ok := c.(*extast.TableCell); ok && bold {
				t.align = append(t.align, cell.Alignment)
			}
		}
		t.cells = append(t.cells, out)
		b.extraCells(cells)
	}
	for part := n.FirstChild(); part != nil; part = part.NextSibling() {
		if part.Kind() == extast.KindTableHeader {
			row(part, true)
			continue
		}
		for r := part.FirstChild(); r != nil; r = r.NextSibling() {
			row(r, false)
		}
	}
	return t, closed
}

func (b *builder) openFold(from int) *fold {
	f := &fold{from: from, first: len(b.pieces)}
	b.opened++
	f.folds = b.message && b.opened <= maxFolds
	b.open = append(b.open, f)
	b.doc.folds = append(b.doc.folds, f)
	return f
}

// closeFold closes the innermost fold, with the source up to an offset.
func (b *builder) closeFold(to int) {
	if len(b.open) == 0 {
		return
	}
	f := b.open[len(b.open)-1]
	b.open = b.open[:len(b.open)-1]
	f.last, f.to = len(b.pieces), to
}

// closeAt closes as many folds as end in the text of n. They end with all of
// it: what follows in the same paragraph is folded with them, as it cannot be
// drawn apart.
func (b *builder) closeAt(folds int, n ast.Node) {
	if folds == 0 {
		return
	}
	at := 0
	switch n := n.(type) {
	case *extast.Table:
		at = n.Pos()
		if part := n.LastChild(); part != nil {
			at = part.Pos()
			if row, ok := part.LastChild().(*extast.TableRow); ok {
				at = row.Pos()
			}
		}
	case ast.BlockNode:
		if lines := n.Source(); len(lines) > 0 {
			at = max(lines[len(lines)-1].Stop-1, 0)
		}
	}
	to := b.lineEnd(at)
	if h, ok := n.(*ast.Heading); ok && h.HeadingKind == ast.HeadingKindSetext && to < len(b.src) {
		to = b.lineEnd(to + 1 - b.base)
	}
	for range folds {
		b.closeFold(to)
	}
}
