// Package markdown splits Markdown into blocks and lays them out for a
// terminal, and tells what changed in it between two versions.
//
// A block is what the cursor steps over: a heading, a paragraph, a code
// block, a table, an item of a list. It knows its lines in the source, so
// that a comment on a block is a comment on lines. The rows of a block are
// runs of text that say what they are, a heading or a link, and not what
// color they have.
//
// Some texts of a few kilobytes take a parser minutes. The limits here are
// looked at before the work they are there for, and what is over one is shown
// as it is written.
package markdown

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/util"

	"github.com/babarot/rexiew/internal/text"
)

// Why a text is not split into blocks. Its source is to be shown instead.
var (
	ErrTooLarge = errors.New("markdown too large to render")
	// ErrParser is a fault in the parser.
	ErrParser = errors.New("the markdown parser failed")
)

const (
	// maxBytes is the largest text looked at.
	maxBytes = 512 << 10
	// maxBlock is the largest block. The parser takes up to a tenth of a
	// second for a hard one, or two, and cannot be stopped in it.
	maxBlock = 64 << 10
	// maxDepth is how many quotes, items and footnotes can be in each other.
	maxDepth = 12
	// maxURL is the longest address shown whole. Of a longer one the start is
	// shown, which tells where it goes.
	maxURL   = 2 << 10
	startURL = 100
	// maxShown is how much text the links to definitions may add. One
	// definition can be used by thousands of links, each of which shows it.
	maxShown = 2 << 20
	// maxDefLines is how many lines a paragraph of link definitions may have.
	maxDefLines = 2_000
	// maxCells is how many cells a table may have. A block of maxBlock has no
	// more than this unless they are empty ones that are not written.
	maxCells = 40_000
	// maxMessage is how much of a message is shown.
	maxMessage = 16 << 10
	// maxFolds is how many <details> of a message can be folded.
	maxFolds = 64
)

// Doc is a Markdown text in blocks. It is not changed once it is made, and
// can be used by several goroutines at once.
type Doc struct {
	// Blocks are in the order of the source, and no line is in two of them.
	// Every line that is not blank is in one.
	Blocks []Block
	// Cut tells that a message was longer than what is shown of it.
	Cut bool

	src    string
	starts []int // the offsets its lines start at
	folds  []*fold
	unseen []unseen // in the order of the source
	uses   map[string]use
}

// Block is a part of the text that is shown, chosen and commented on as one.
type Block struct {
	// First and Last are its lines in the source, from 1.
	First, Last int
	// Gap tells that an empty row belongs between it and the block before.
	// The items of a list stand together when they do in the source.
	Gap bool
	// Code are the pieces of code in it, for the caller to color. A row of
	// one tells which part of it the row is.
	Code []Code

	pieces []*piece
	list   int // which list it is an item of, from 1
}

// Code is a piece of code in a block.
type Code struct {
	// Lang is what the source calls the language, "go" or "python", and
	// empty when it does not. It is as it was written, and not fit to draw.
	Lang string
	// Text is the code, without a newline at its end. It is not fit to draw
	// either: it is for finding the syntax.
	Text string
}

// Line is line n of the code, from 1, and empty when there is none.
func (c Code) Line(n int) string {
	rest := c.Text
	for ; n > 1; n-- {
		_, after, ok := strings.Cut(rest, "\n")
		if !ok {
			return ""
		}
		rest = after
	}
	line, _, _ := strings.Cut(rest, "\n")
	return line
}

// Empty reports whether there is nothing to see of the block, as with a
// comment or the definition of a link. Without open, that is so too when all
// of it is folded. Such a block has no rows, and gets none for its Gap.
func (b *Block) Empty(open bool) bool {
	return !slices.ContainsFunc(b.pieces, func(p *piece) bool { return open || p.inside == 0 })
}

// Empty reports whether there is nothing to see of the whole text, as when
// all of it is in one HTML comment that goes over many blocks.
func (d *Doc) Empty() bool {
	return !slices.ContainsFunc(d.Blocks, func(b Block) bool { return !b.Empty(true) })
}

// Folds reports whether the text has parts to fold and unfold.
func (d *Doc) Folds() bool {
	return slices.ContainsFunc(d.folds, func(f *fold) bool { return f.folds })
}

// Parse splits the text of a file into blocks. It can take a good part of a
// second for a text made to be hard, so call it where nothing waits for it.
// Between two blocks it stops when ctx ends.
//
// A line ends as in package diff, only at "\n". Nothing is folded in a file:
// what is reviewed is to be seen.
func Parse(ctx context.Context, src string) (*Doc, error) { return parse(ctx, src, false) }

// ParseMessage splits a text that was written on a forge into blocks: the
// description of a pull request, or a comment. It differs from a file as the
// forges show it: a newline ends the line, and what is in <details> can be
// folded. It has no settings at its top. Only the start of a long one is read.
func ParseMessage(ctx context.Context, msg text.Prose) (*Doc, error) {
	src, cut := msg.String(), false
	if len(src) > maxMessage {
		at := maxMessage
		for at > 0 && !utf8.RuneStart(src[at]) {
			at--
		}
		src, cut = src[:at], true
		if i := strings.LastIndexByte(src, '\n'); i > 0 {
			src = src[:i]
		}
	}
	d, err := parse(ctx, src, true)
	if err != nil {
		return nil, err
	}
	d.Cut = cut
	return d, nil
}

func parse(ctx context.Context, src string, message bool) (d *Doc, err error) {
	// What the parser made is still read from its text while it is laid out.
	defer recovered(&err, func() { d = nil })
	if len(src) > maxBytes {
		return nil, ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src = strings.ReplaceAll(strings.TrimPrefix(src, "\ufeff"), "\r\n", "\n")
	b := &builder{p: newParsers(), src: src, message: message, defs: map[string]parser.LinkDefinition{},
		doc: &Doc{src: src, starts: lineStarts(src), uses: map[string]use{}}}

	body := 1
	if !message {
		if lang, end := frontMatter(src); end > 0 {
			b.front(lang, end)
			body = end + 1
		}
	}
	pc := parser.NewContext()
	at := b.start(body)
	root, err := b.p.parse(b.p.blocks, pc, src[at:])
	if err != nil {
		return nil, err
	}
	chunks := b.chunks(root, at)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, def := range pc.LinkDefinitions() {
		// One of the parser's own points into the text it was found in. This one
		// is copied into every link that uses it.
		b.defs[util.ToLinkReference(def.Label())] = parser.NewLinkDefinition(def.Label(), []byte(shortURL(string(def.Destination()))), nil)
	}
	for _, c := range chunks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b.chunk(c)
		if b.shown > maxShown {
			return nil, ErrTooLarge
		}
	}
	b.finish()
	return b.doc, nil
}

// lineStarts are the offsets the lines of src start at.
func lineStarts(src string) []int {
	if src == "" {
		return nil
	}
	out := []int{0}
	for i := range len(src) - 1 {
		if src[i] == '\n' {
			out = append(out, i+1)
		}
	}
	return out
}

// frontMatter is the language and the last line of the settings that some
// tools keep at the top of a file, and 0 when there are none. What starts with
// a rule and has another one further down has none, so the first line in it
// has to look like a setting.
func frontMatter(src string) (lang string, end int) {
	first, rest, _ := strings.Cut(src, "\n")
	var assign string
	switch strings.TrimRight(first, " \t") {
	case "---":
		lang, assign = "yaml", ":"
	case "+++":
		lang, assign = "toml", "="
	default:
		return "", 0
	}
	n, setting := 1, false
	for line := range strings.Lines(rest) {
		n++
		line = strings.TrimRight(line, " \t\n")
		if line == strings.TrimRight(first, " \t") || lang == "yaml" && line == "..." {
			if setting {
				return lang, n
			}
			return "", 0
		}
		if !setting && !strings.HasPrefix(line, "#") {
			name, _, ok := strings.Cut(line, assign)
			table := lang == "toml" && strings.HasPrefix(line, "[")
			if name = strings.TrimSpace(name); !table && (!ok || name == "" || strings.ContainsAny(name, " \t")) {
				return "", 0
			}
			setting = true
		}
	}
	return "", 0
}

// chunk is a part of the source that is parsed by itself: a block at the top
// level, or an item of a list there.
type chunk struct {
	first, last int // lines
	list        int // which list it is an item of, from 1
	number      int // of an item in an ordered list, else -1
	why         text.Line
}

const (
	tooLargeNote = "block too large to render · source below"
	tooDeepNote  = "block nested too deeply to render · source below"
	failedNote   = "block cannot be rendered · source below"
)

// chunks are the parts of the source that was parsed as root and starts at
// offset base.
func (b *builder) chunks(root ast.Node, base int) []chunk {
	var out []chunk
	add := func(n ast.Node, list, number int) {
		// What starts on the line the part before it does belongs to it.
		if line := b.lineOf(base + startOf(n)); len(out) == 0 || line > out[len(out)-1].first {
			out = append(out, chunk{first: line, list: list, number: number})
		}
	}
	lists := 0
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		if list, ok := n.(*ast.List); ok {
			lists++
			number := -1
			if list.IsOrdered() {
				number = list.Start
			}
			for item := list.FirstChild(); item != nil; item = item.NextSibling() {
				add(item, lists, number)
				if number >= 0 {
					number++
				}
			}
			continue
		}
		if b.goesOn(n, base) {
			continue
		}
		add(n, 0, -1)
	}
	for i := range out {
		out[i].last = len(b.doc.starts)
		if i+1 < len(out) {
			out[i].last = out[i+1].first - 1
		}
		if len(b.lines(out[i].first, out[i].last)) > maxBlock {
			out[i].why = text.Const(tooLargeNote)
		}
	}
	mark := func(offsets []int, why text.Line) {
		for _, at := range offsets {
			line := b.lineOf(base + at)
			if i := sort.Search(len(out), func(i int) bool { return out[i].first > line }) - 1; i >= 0 && out[i].why.String() == "" {
				out[i].why = why
			}
		}
	}
	mark(b.p.large, text.Const(tooLargeNote))
	mark(b.p.deep, text.Const(tooDeepNote))
	return out
}

// goesOn reports whether a block of the parser is of one paragraph with the
// link definitions before it. base is where the text starts that was parsed.
func (b *builder) goesOn(n ast.Node, base int) bool {
	if _, ok := n.PreviousSibling().(*ast.LinkReferenceDefinition); !ok {
		return false
	}
	switch n := n.(type) {
	case *ast.LinkReferenceDefinition, *ast.Paragraph, *extast.Table:
	case *ast.Heading:
		if n.HeadingKind != ast.HeadingKindSetext {
			return false
		}
	default:
		return false
	}
	line := b.lineOf(base + startOf(n))
	return line > 1 && !isBlank(b.lines(line-1, line-1))
}

// startOf is where a block starts. That of a paragraph is still where the
// link definitions above it were.
func startOf(n ast.Node) int {
	if p, ok := n.(*ast.Paragraph); ok && len(p.Source()) > 0 {
		return p.Source()[0].Start
	}
	return max(n.Pos(), 0)
}
