package markdown

import (
	"bytes"
	"fmt"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	mdtext "github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

// parsers read Markdown for one Doc. The text is gone through twice: first
// for the blocks alone, which takes time in line with the size, and then
// each block by itself with what is in its lines, once it is known to be
// small enough.
type parsers struct {
	blocks, whole parser.Parser
	// notes are the labels of the footnotes that are defined.
	notes map[string]bool
	// deep and large are where, by bytes of the text being parsed, something
	// was left as it is written for being nested too deeply or for taking
	// too long.
	deep, large []int
}

func newParsers() *parsers {
	p := &parsers{notes: map[string]bool{}}
	blocks := parser.WithBlockParsers(
		util.Prioritized(parser.NewSetextHeadingParser(), 100),
		util.Prioritized(parser.NewThematicBreakParser(), 200),
		util.Prioritized(p.shallow(parser.NewListParser()), 300),
		util.Prioritized(parser.NewListItemParser(), 400),
		util.Prioritized(parser.NewCodeBlockParser(), 500),
		util.Prioritized(parser.NewATXHeadingParser(), 600),
		util.Prioritized(parser.NewFencedCodeBlockParser(), 700),
		util.Prioritized(p.shallow(parser.NewBlockquoteParser()), 800),
		util.Prioritized(parser.NewHTMLBlockParser(), 900),
		util.Prioritized(p.shallow(footnoteParser{p}), 950),
		util.Prioritized(parser.NewParagraphParser(), 1000),
	)
	links := p.small(parser.LinkReferenceParagraphTransformer, linkDefsTakeLong)
	p.blocks = parser.New(parser.WithDefaultParsers(false), blocks,
		parser.WithParagraphTransformers(util.Prioritized(links, 100)))

	// The table parser is one of the paragraph transformers of an extension,
	// which has no other way to them than its options.
	p.whole = parser.New(parser.WithDefaultParsers(false), blocks,
		parser.WithParagraphTransformers(
			util.Prioritized[parser.ParagraphTransformer](knownLinks{links}, 100),
			util.Prioritized(p.small(noTransform{}, tableTakesLong), 150)),
		parser.WithInlineParsers(
			util.Prioritized(parser.NewCodeSpanParser(), 100),
			util.Prioritized[parser.InlineParser](noteRefParser{p}, 150),
			util.Prioritized(parser.NewLinkParser(), 200),
			util.Prioritized(parser.NewAutoLinkParser(), 300),
			util.Prioritized(parser.NewRawHTMLParser(), 400),
			util.Prioritized(parser.NewEmphasisParser(), 500),
		),
		parser.WithExtensions(extension.NewTableParser(), extension.NewStrikethroughParser(),
			extension.NewTaskListItemParser(), extension.NewLinkifyParser()),
	)
	return p
}

// recovered makes an error of a panic, for a deferred call. A fault in the
// library must not take the screen down with it.
func recovered(err *error, drop func()) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("%w: %v", ErrParser, r)
		drop()
	}
}

// parse reads src with one of the parsers.
func (p *parsers) parse(with parser.Parser, pc parser.Context, src string) (root ast.Node, err error) {
	p.deep, p.large = nil, nil
	defer recovered(&err, func() { root = nil })
	return with.Parse([]byte(src), parser.WithContext(pc)), nil
}

// shallow is a parser of a container that opens none deeper than maxDepth.
// What is deeper stays text, so the time a line takes has a bound. The
// place is noted, for the block to be shown as it is written.
func (p *parsers) shallow(b parser.BlockParser) parser.BlockParser {
	return shallowParser{b, p}
}

type shallowParser struct {
	parser.BlockParser
	p *parsers
}

func (s shallowParser) Open(parent ast.Node, r mdtext.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, at := r.Position()
	node, state := s.BlockParser.Open(parent, r, pc)
	if node == nil {
		return nil, state
	}
	depth := 0
	for n := parent; n != nil; n = n.Parent() {
		switch n.(type) {
		case *ast.ListItem, *ast.Blockquote, *extast.FootnoteDefinition:
			depth++
		}
	}
	if depth < maxDepth {
		return node, state
	}
	s.p.deep = append(s.p.deep, at.Start)
	r.SetPosition(line, at)
	return nil, parser.NoChildren
}

// small is a paragraph transformer that leaves out the paragraphs that would
// take it long. They stay text, and their place is noted.
func (p *parsers) small(t parser.ParagraphTransformer, takesLong func(lines []mdtext.Segment, src []byte) bool) parser.ParagraphTransformer {
	return &smallTransformer{t, takesLong, p}
}

type smallTransformer struct {
	parser.ParagraphTransformer
	takesLong func([]mdtext.Segment, []byte) bool
	p         *parsers
}

func (s *smallTransformer) Transform(n *ast.Paragraph, r mdtext.Reader, pc parser.Context) {
	lines := n.Source()
	if len(lines) == 0 {
		return
	}
	if s.takesLong(lines, r.Source()) {
		s.p.large = append(s.p.large, lines[0].Start)
		// Taken out of the reach of the transformers after this one.
		n.SetSource(lines[:1])
		return
	}
	s.ParagraphTransformer.Transform(n, r, pc)
}

// knownLinks reads link definitions, and keeps none: all are known from the
// first time through. One that is kept points into the text of its block, and
// would show something else in the blocks after it.
type knownLinks struct{ parser.ParagraphTransformer }

func (k knownLinks) Transform(n *ast.Paragraph, r mdtext.Reader, pc parser.Context) {
	k.ParagraphTransformer.Transform(n, r, keepsNone{pc})
}

type keepsNone struct{ parser.Context }

func (keepsNone) AddLinkDefinition(parser.LinkDefinition) {}

type noTransform struct{}

func (noTransform) Transform(*ast.Paragraph, mdtext.Reader, parser.Context) {}

// linkDefsTakeLong tells whether a paragraph can hold too many link
// definitions. For each one, all lines after it are copied.
func linkDefsTakeLong(lines []mdtext.Segment, src []byte) bool {
	return len(lines) > maxDefLines && bytes.HasPrefix(bytes.TrimLeft(lines[0].Bytes(src), " "), []byte("["))
}

// tableTakesLong tells whether a paragraph can be a table of too many cells.
// Every row is filled up to the number of columns, so a few bytes a row can
// make thousands of cells.
func tableTakesLong(lines []mdtext.Segment, src []byte) bool {
	columns := 0
	for _, l := range lines[1:] {
		b := l.Bytes(src)
		if len(bytes.Trim(b, "|:- \t\r\n")) == 0 {
			columns = max(columns, bytes.Count(b, []byte("|"))+1)
		}
	}
	return columns*len(lines) > maxCells
}

// footnoteParser reads the definition of a footnote: its label, and blocks
// indented by four. The library has one that lets footnotes be in each other
// without end, and that cannot be had alone to be held to a depth.
type footnoteParser struct{ p *parsers }

func (footnoteParser) Trigger() []byte { return []byte{'['} }

func (f footnoteParser) Open(_ ast.Node, r mdtext.Reader, _ parser.Context) (ast.Node, parser.State) {
	line, at := r.PeekLine()
	start := len(line) - len(bytes.TrimLeft(line, " "))
	label, end := noteLabel(line[start:])
	end += start
	if label == "" || end >= len(line) || line[end] != ':' {
		return nil, parser.NoChildren
	}
	open := at.Start - at.Padding + start + 2
	n := extast.NewFootnoteDefinition(mdtext.NewSingleLineValueFromIndex(
		mdtext.NewIndex(open, open+len(label)), r.Decoder()))
	f.p.notes[label] = true
	if util.IsBlank(line[end+1:]) {
		r.AdvanceToEOL()
		return n, parser.NoChildren
	}
	r.Advance(end + 1)
	return n, parser.HasChildren
}

func (footnoteParser) Continue(_ ast.Node, r mdtext.Reader, _ parser.Context) parser.State {
	line, _ := r.PeekLine()
	if util.IsBlank(line) {
		return parser.Continue | parser.HasChildren
	}
	at, padding := util.IndentPosition(line, r.LineOffset(), 4)
	if at < 0 {
		return parser.Close
	}
	r.AdvanceAndSetPadding(at, padding)
	return parser.Continue | parser.HasChildren
}

func (footnoteParser) Close(ast.Node, mdtext.Reader, parser.Context) {}
func (footnoteParser) CanInterruptParagraph() bool                   { return true }
func (footnoteParser) CanAcceptIndentedLine() bool                   { return false }

// noteRefParser reads [^label] in a line, when there is a footnote so
// called. Else it is text.
type noteRefParser struct{ p *parsers }

func (noteRefParser) Trigger() []byte { return []byte{'['} }

func (f noteRefParser) Parse(_ ast.Node, r mdtext.Reader, _ parser.Context) ast.Node {
	line, at := r.PeekLine()
	label, end := noteLabel(line)
	if !f.p.notes[label] {
		return nil
	}
	r.Advance(end)
	return extast.NewFootnoteReference(mdtext.NewSingleLineValueFromIndex(
		mdtext.NewIndex(at.Start+2, at.Start+2+len(label)), r.Decoder()))
}

// noteLabel is the label of the [^label] that line starts with, and where
// what follows it starts. It is empty when there is none.
func noteLabel(line []byte) (label string, end int) {
	if !bytes.HasPrefix(line, []byte("[^")) {
		return "", 0
	}
	// Looking no further keeps a line of nothing but openings quick.
	const maxLabel = 200
	n := bytes.IndexAny(line[2:min(len(line), maxLabel)], "[] \t\n")
	if n < 1 || line[2+n] != ']' {
		return "", 0
	}
	return string(line[2 : 2+n]), 3 + n
}
