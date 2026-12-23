package markdown

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	mdtext "github.com/yuin/goldmark/v2/text"

	"github.com/babarot/rexiew/internal/text"
)

// flow gathers the text of a paragraph: words in their styles, and where a
// line ends.
type flow struct {
	b     *builder
	style Style // of text with nothing special to it
	spans []span
	space bool // the text so far ends with a space

	link, code, bold, italic int // how many of each the text is in
	anchors                  []anchor
	closed                   int // how many </details> it had
}

type span struct {
	text  text.Line
	style Style
	end   lineEnd
}

// lineEnd is a newline of the source, in a span without text.
type lineEnd uint8

const (
	softEnd lineEnd = iota + 1 // goes on as one line
	hardEnd
)

// anchor is an <a> that is not closed yet.
type anchor struct {
	href string
	from int // the span it starts with
}

// inline reads what is in a block of the parser.
func (b *builder) inline(n ast.Node, style Style) *flow {
	f := &flow{b: b, style: style}
	f.nodes(n)
	f.closeAnchors()
	return f
}

func (f *flow) nodes(parent ast.Node) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		f.node(n)
	}
}

func (f *flow) node(n ast.Node) {
	src := f.b.text
	switch n := n.(type) {
	case *ast.Text:
		f.words(n.Value.Value(src))
		switch {
		case n.HardLineBreak(), n.SoftLineBreak() && f.b.message:
			f.end(hardEnd)
		case n.SoftLineBreak():
			f.end(softEnd)
		}
	case *ast.CodeSpan:
		f.code++
		f.add(strings.ReplaceAll(n.Value.Value(src), "\n", " "), f.now())
		f.code--
	case *ast.Emphasis:
		f.italic++
		f.nodes(n)
		f.italic--
	case *ast.Strong:
		f.bold++
		f.nodes(n)
		f.bold--
	case *extast.Strikethrough:
		// Not every terminal can strike a word through, and one that is not
		// struck says the opposite.
		f.add("~~", Style{Kind: Faint})
		f.nodes(n)
		f.add("~~", Style{Kind: Faint})
	case *ast.Link:
		from := len(f.spans)
		f.link++
		f.nodes(n)
		f.link--
		f.leaveLink(n.Destination, n.Title, n.Reference != nil)
		f.address(n.Destination.Value(src), from, n.Reference != nil)
	case *ast.AutoLink:
		from := len(f.spans)
		f.link++
		f.words(n.Label.Value(src))
		f.link--
		dest := n.Destination.Value(src)
		if label := n.Label.Value(src); dest != "mailto:"+label && dest != "http://"+label {
			f.address(dest, from, false)
		} else {
			f.goes(from, dest)
		}
	case *ast.Image:
		f.leaveLink(n.Destination, n.Title, n.Reference != nil)
		f.image(f.plain(n), n.Destination.Value(src), n.Reference != nil)
	case *extast.FootnoteReference:
		f.link++
		f.add("[^"+n.Label.Str(src)+"]", f.now())
		f.link--
	case *ast.RawHTML:
		at := f.b.placesIn(n.Value.Indices())
		for t := range tokens(n.Value.Str(src)) {
			switch t.name {
			case "":
				// The parser ends a <?...?> later than a browser does.
				f.words(html.UnescapeString(t.raw))
			case "details":
				// It starts in the middle of a line, and has no row of its
				// own to fold it by.
				if t.closes {
					f.closed++
				} else {
					f.b.openFold(0).folds = false
				}
				f.b.leaveTag(at, 0, t)
			default:
				f.leaveTag(at, 0, t)
				f.tag(t)
			}
		}
	default:
		f.nodes(n)
	}
}

// plain is the text in n without its styles, for the words an image has in
// its place.
func (f *flow) plain(n ast.Node) string {
	var b strings.Builder
	var walk func(ast.Node)
	walk = func(parent ast.Node) {
		for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
			switch n := n.(type) {
			case *ast.Text:
				b.WriteString(n.Value.Value(f.b.text))
				if n.SoftLineBreak() || n.HardLineBreak() {
					b.WriteByte(' ')
				}
			case *ast.CodeSpan:
				b.WriteString(n.Value.Value(f.b.text))
			case *ast.AutoLink:
				b.WriteString(n.Label.Value(f.b.text))
			case *ast.RawHTML:
				f.b.leaveValue(n.Value, false)
			case *ast.Link:
				f.b.leaveValue(n.Destination, true)
				f.b.leaveValue(n.Title, false)
				walk(n)
			case *ast.Image:
				f.b.leaveValue(n.Destination, true)
				f.b.leaveValue(n.Title, false)
				walk(n)
			default:
				walk(n)
			}
		}
	}
	walk(n)
	return b.String()
}

// leaveLink notes what is not shown of where a link or an image goes.
func (f *flow) leaveLink(dest mdtext.SingleLineValue, title mdtext.MultiLineValue, defined bool) {
	url := dest.Value(f.b.text)
	if defined {
		f.b.usesURL(dest.Str(f.b.text))
		return
	}
	if !isShown(url) {
		f.b.leaveValue(dest, true)
	}
	f.b.leaveValue(title, false)
}

// now is the style of text at this place.
func (f *flow) now() Style {
	s := f.style
	switch {
	case f.code > 0:
		s.Kind = CodeSpan
	case f.link > 0 || len(f.anchors) > 0:
		s.Kind = Link
	}
	s.Bold = s.Bold || f.bold > 0
	s.Italic = s.Italic || f.italic > 0
	return s
}

// words adds text in which any white space is one space.
func (f *flow) words(raw string) { f.add(squeeze(raw), f.now()) }

func (f *flow) add(raw string, style Style) {
	if f.space && style.Kind != CodeSpan {
		raw = strings.TrimPrefix(raw, " ")
	}
	if raw == "" {
		return
	}
	f.spans = append(f.spans, span{text: text.Code(raw), style: style})
	f.space = strings.HasSuffix(raw, " ")
}

func (f *flow) end(e lineEnd) {
	f.spans = append(f.spans, span{end: e})
	f.space = true
}

// address shows where a link goes, after its text, which are the spans from
// from on. It is left out when the text says it, and for a place in the same
// document. The text of others can say one place and go to another, so it is
// never enough by itself.
func (f *flow) address(dest string, from int, defined bool) {
	dest = squeeze(dest)
	if dest == "" || isFragment(dest) {
		return
	}
	to := dest
	if dest = shortURL(dest); dest != to {
		to = "" // what is not seen is not to be gone to
	}
	f.goes(from, to)
	if from < len(f.spans) {
		if from == len(f.spans)-1 && f.spans[from].text.String() == text.Code(dest).String() {
			return
		}
		f.add(" ", f.style)
	}
	if defined {
		f.b.shown += len(dest)
	}
	f.add("("+dest+")", Style{Kind: URL, Dest: to})
}

// goes notes where the spans from from on go. The address of an image in a link
// is its own.
func (f *flow) goes(from int, dest string) {
	for i := range f.spans[from:] {
		if s := &f.spans[from+i].style; s.Kind != URL {
			s.Dest = dest
		}
	}
}

// shortURL is an address as it is shown.
func shortURL(url string) string {
	if len(url) <= maxURL {
		return url
	}
	at := startURL
	for at > 0 && !utf8.RuneStart(url[at]) {
		at--
	}
	return url[:at] + "…"
}

func (f *flow) image(alt, src string, defined bool) {
	f.add("image ", Style{Kind: Faint})
	from := len(f.spans)
	if alt = strings.TrimSpace(squeeze(alt)); alt != "" {
		f.link++
		f.add(alt, f.now())
		f.link--
	}
	f.address(src, from, defined)
}

// inlineTags are the tags that tag makes something of.
const inlineTags = " br img a b strong i em code kbd samp tt del s strike "

// leaveTag notes what tag is not going to draw of t.
func (f *flow) leaveTag(p places, at int, t token) {
	switch {
	case t.name == "a" && !t.closes && len(f.anchors) == 0:
		f.b.leaveTag(p, at, t, "href")
	case t.name == "img":
		f.b.leaveTag(p, at, t, "src", "alt")
	default:
		f.b.leaveTag(p, at, t)
	}
}

// tag is an HTML tag among text.
func (f *flow) tag(t token) {
	step := 1
	if t.closes {
		step = -1
	}
	count := func(n *int) { *n = max(*n+step, 0) }
	switch t.name {
	case "br":
		f.end(hardEnd)
	case "img":
		f.image(t.attr("alt"), t.attr("src"), false)
	case "a":
		if t.closes {
			f.closeAnchor()
		} else if len(f.anchors) == 0 { // they cannot be in each other
			f.anchors = append(f.anchors, anchor{t.attr("href"), len(f.spans)})
		}
	case "b", "strong":
		count(&f.bold)
	case "i", "em":
		count(&f.italic)
	case "code", "kbd", "samp", "tt":
		count(&f.code)
	case "del", "s", "strike":
		f.add("~~", Style{Kind: Faint})
	}
}

func (f *flow) closeAnchor() {
	if n := len(f.anchors); n > 0 {
		a := f.anchors[n-1]
		f.anchors = f.anchors[:n-1]
		f.address(a.href, a.from, false)
	}
}

func (f *flow) closeAnchors() {
	for len(f.anchors) > 0 {
		f.closeAnchor()
	}
}

// para is the text so far, and nil when there is nothing to see.
func (f *flow) para() *para {
	p := &para{}
	var parts []text.Line
	line := styled{}
	size := 0
	put := func(t text.Line, s Style) {
		parts = append(parts, t)
		size += len(t.String())
		if n := len(line.runs); n > 0 && line.runs[n-1].style == s {
			line.runs[n-1].end = size
			return
		}
		line.runs = append(line.runs, styleRun{size, s})
	}
	finish := func() {
		line.text = text.Concat(parts...)
		p.lines = append(p.lines, line.trimmed())
		parts, line, size = nil, styled{}, 0
	}
	soft := false
	for _, s := range f.spans {
		switch s.end {
		case hardEnd:
			finish()
			soft = false
			continue
		case softEnd:
			soft = true
			continue
		}
		if soft && size > 0 && !joins(parts[len(parts)-1].String(), s.text.String()) {
			put(text.Const(" "), f.style)
		}
		soft = false
		put(s.text, s.style)
	}
	finish()
	// Empty lines at the end come from a <br> before the end, and those at
	// the start from one after it.
	for len(p.lines) > 0 && p.lines[len(p.lines)-1].text.String() == "" {
		p.lines = p.lines[:len(p.lines)-1]
	}
	for len(p.lines) > 0 && p.lines[0].text.String() == "" {
		p.lines = p.lines[1:]
	}
	if len(p.lines) == 0 {
		return nil
	}
	return p
}

// joins reports whether two lines go on without a space between them, as
// they do in the scripts that write none.
func joins(before, after string) bool {
	a, _ := utf8.DecodeLastRuneInString(before)
	b, _ := utf8.DecodeRuneInString(after)
	return a == ' ' || unspaced(a) && unspaced(b)
}

// unspaced reports whether r is of a script written without spaces, in which
// a row can end after any character.
func unspaced(r rune) bool {
	return r >= 0x2e80 && (unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
		r >= 0x3000 && r <= 0x303f || r == 'ー' || r >= 0xff01 && r <= 0xff60)
}

// squeeze makes one space of every run of white space.
func squeeze(s string) string {
	var b strings.Builder
	space := false
	for i := range len(s) {
		switch c := s[i]; c {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			if !space {
				b.WriteByte(' ')
			}
			space = true
		default:
			b.WriteByte(c)
			space = false
		}
	}
	return b.String()
}
