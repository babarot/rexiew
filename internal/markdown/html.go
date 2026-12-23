package markdown

import (
	"html"
	"iter"
	"strings"

	"github.com/yuin/goldmark/v2/ast"

	"github.com/babarot/rexiew/internal/text"
)

// commentName is the name of the token of a comment and of the like, which are
// not drawn: <!doctype>, <?xml?>.
const commentName = "!"

// token is a tag of HTML, or the text between two when it has no name.
type token struct {
	name       string // in lower case
	closes     bool
	raw        string
	start, end int // its bytes
}

// tokens goes through HTML. What only looks like a tag is text.
func tokens(s string) iter.Seq[token] {
	return func(yield func(token) bool) {
		at := 0 // where the text before the next tag starts
		flush := func(to int) bool {
			return at >= to || yield(token{raw: s[at:to], start: at, end: to})
		}
		for i := 0; i < len(s); {
			n := strings.IndexByte(s[i:], '<')
			if n < 0 {
				break
			}
			i += n
			if n := commentLen(s[i:]); n > 0 {
				if !flush(i) || !yield(token{name: commentName, raw: s[i : i+n], start: i, end: i + n}) {
					return
				}
				i += n
				at = i
				continue
			}
			t, ok := scanTag(s, i)
			if !ok {
				i++
				continue
			}
			if !flush(i) || !yield(t) {
				return
			}
			i, at = t.end, t.end
		}
		flush(len(s))
	}
}

// commentLen is how long the comment is that s starts with, or what a browser
// takes for one, and 0 when there is none. Only a real comment can have a ">"
// in it. One that is never closed takes the rest.
func commentLen(s string) int {
	if !strings.HasPrefix(s, "<!--") {
		if strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?") {
			if n := strings.IndexByte(s, '>'); n >= 0 {
				return n + 1
			}
			return len(s)
		}
		return 0
	}
	for i := 2; ; {
		n := strings.Index(s[i:], "--")
		if n < 0 {
			return len(s)
		}
		i += n
		switch rest := s[i+2:]; {
		case strings.HasPrefix(rest, ">"):
			return i + 3
		case strings.HasPrefix(rest, "!>") && i >= 4:
			return i + 4
		}
		i++
	}
}

// scanTag reads the tag at a "<". It looks no further than the next "<"
// outside of quotes, so that a text of nothing but openings is gone through
// once.
func scanTag(s string, start int) (token, bool) {
	t := token{start: start}
	i := start + 1
	if i < len(s) && s[i] == '/' {
		t.closes = true
		i++
	}
	name := i
	for i < len(s) && (isLetter(s[i]) || i > name && (s[i] >= '0' && s[i] <= '9' || s[i] == '-')) {
		i++
	}
	if i == name {
		return t, false
	}
	t.name = strings.ToLower(s[name:i])
	value := false // after a "="
	for ; i < len(s); i++ {
		switch c := s[i]; c {
		case '>':
			t.end = i + 1
			t.raw = s[start:t.end]
			return t, true
		case '<':
			return t, false
		case '"', '\'':
			if value {
				n := strings.IndexByte(s[i+1:], c)
				if n < 0 {
					return t, false
				}
				i += n + 1
			}
			value = false
		case '=':
			value = true
		case ' ', '\t', '\n':
		default:
			value = false
		}
	}
	return t, false
}

func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// attribute is one of a tag, and its bytes in the tag.
type attribute struct {
	name, value string // the value as it is written
	start, end  int
}

func (t token) attrs() iter.Seq[attribute] {
	return func(yield func(attribute) bool) {
		s := strings.TrimSuffix(strings.TrimSuffix(t.raw, ">"), "/")
		skip := func(i int, set string) int {
			for i < len(s) && strings.IndexByte(set, s[i]) >= 0 {
				i++
			}
			return i
		}
		until := func(i int, set string) int {
			if n := strings.IndexAny(s[i:], set); n >= 0 {
				return i + n
			}
			return len(s)
		}
		// The name of the tag ends before anything that is not of a name.
		i := strings.Index(s, "/") + 1
		if !t.closes {
			i = 1
		}
		for i += len(t.name); ; {
			i = skip(i, " \t\n/")
			if i >= len(s) {
				return
			}
			a := attribute{start: i}
			i = until(i+1, " \t\n=/") // a "=" at the start is of the name
			a.name, a.end = s[a.start:i], i
			if at := skip(i, " \t\n"); at < len(s) && s[at] == '=' {
				i = skip(at+1, " \t\n")
				from := i
				switch {
				case i < len(s) && (s[i] == '"' || s[i] == '\''):
					quote := s[i : i+1]
					from++
					i = until(from, quote)
					a.value = s[from:i]
					i = min(i+1, len(s))
				default:
					i = until(i, " \t\n")
					a.value = s[from:i]
				}
				a.end = i
			}
			if !yield(a) {
				return
			}
		}
	}
}

// attr is the value of an attribute, and empty when there is none.
func (t token) attr(name string) string {
	for a := range t.attrs() {
		if strings.EqualFold(a.name, name) {
			return html.UnescapeString(a.value)
		}
	}
	return ""
}

// The tags that put what is in them on a line of its own.
const blockTags = " address article aside blockquote body center dd details div dl dt fieldset figcaption figure footer form " +
	"header hr html li main nav ol p picture section summary table tbody tfoot thead tr ul "

// otherTags are those that html has a use for besides.
const otherTags = " script style pre hr h1 h2 h3 h4 h5 h6 td th "

// html adds the text of an HTML block. The forges leave out scripts and
// styles too, and drop what a page would do with the tags.
func (b *builder) html(k *Block, l *level, gap bool, n *ast.HTMLBlock) {
	src := n.Value.Str(b.text)
	base := Style{Kind: l.kind()}
	f := &flow{b: b, style: base}
	heading := 0 // the level of the one it is in
	hidden := "" // the tag whose content is left out
	from := 0    // where that content starts
	at := b.placesOf(n.Value)
	pre := -1         // where the text of a <pre> starts
	var sum *summary  // the <summary> it is in
	var last *summary // of the <details> last opened, until it has one
	put := func(body body) {
		b.add(k, l, gap, body)
		gap = false
	}
	flush := func() {
		f.closeAnchors()
		switch {
		case sum != nil:
			if p := f.para(); p != nil {
				sum.text.lines = append(sum.text.lines, p.lines...)
			}
		case heading > 0:
			if f.para() != nil {
				b.heading(k, l, gap, heading, f)
				gap = false
			}
		default:
			if p := f.para(); p != nil {
				put(p)
			}
		}
		f = &flow{b: b, style: f.style, bold: f.bold, italic: f.italic, code: f.code}
	}
	for t := range tokens(src) {
		if hidden != "" {
			if t.closes && t.name == hidden {
				b.leaveIn(at, from, t.start, false)
				hidden = ""
			}
			continue
		}
		if pre >= 0 {
			if t.closes && t.name == "pre" {
				b.pre(k, l, gap, src[pre:t.start], at, pre)
				gap = false
				pre = -1
			}
			continue
		}
		if t.name == "" {
			f.words(html.UnescapeString(t.raw))
			continue
		}
		if t.name == commentName {
			b.leaveTag(at, 0, t)
			continue
		}
		f.leaveTag(at, 0, t)
		if strings.Contains(blockTags, " "+t.name+" ") {
			flush()
		}
		switch t.name {
		case "script", "style":
			if !t.closes {
				hidden, from = t.name, t.end
			}
		case "pre":
			flush()
			if !t.closes {
				pre = t.end
			}
		case "h1", "h2", "h3", "h4", "h5", "h6":
			flush()
			if sum != nil {
				continue // it is all of one style
			}
			heading, f.style = 0, base
			if !t.closes {
				heading = int(t.name[1] - '0')
				f.style = headingStyle(heading)
			}
		case "hr":
			put(rule{})
		case "li":
			if !t.closes {
				f.add("• ", Style{Kind: Mark})
			}
		case "td", "th":
			if !t.closes && len(f.spans) > 0 {
				f.add(" │ ", Style{Kind: Mark})
			}
		case "details":
			if t.closes {
				b.closeFold(at.end(t.end))
				last = nil
				continue
			}
			last = &summary{}
			put(last)
			last.fold = b.openFold(at.of(t.start))
		case "summary":
			sum, f.style = nil, base
			if !t.closes {
				sum, last = last, nil
				f.style = Style{Kind: Summary, Bold: true}
			}
		default:
			f.tag(t)
		}
	}
	if pre >= 0 {
		b.pre(k, l, gap, src[pre:], at, pre)
	}
	if hidden != "" {
		b.leaveIn(at, from, len(src), false)
	}
	flush()
}

// pre adds the text of a <pre>, which can have tags for its colors. It starts
// at byte at of the string of p.
func (b *builder) pre(k *Block, l *level, gap bool, src string, p places, at int) {
	var s strings.Builder
	for t := range tokens(src) {
		if t.name == "" {
			s.WriteString(html.UnescapeString(t.raw))
		} else {
			b.leaveTag(p, at, t)
		}
	}
	if code := strings.Trim(s.String(), "\n"); code != "" {
		b.code(k, l, gap, "", code)
	}
}

// summary is the row that stands for a <details>.
type summary struct {
	fold *fold
	text para
}

func (s *summary) rows(width int, open bool, pen Pen) []Row {
	style := Style{Kind: Summary, Bold: true}
	p := s.text
	if len(p.lines) == 0 {
		// What a browser calls one without a name.
		p.lines = []styled{{text.Const("Details"), []styleRun{{len("Details"), style}}}}
	}
	if !s.fold.folds {
		return p.rows(width, open, pen)
	}
	arrow := text.Const("▸ ")
	if open {
		arrow = text.Const("▾ ")
	}
	lead := []Run{{arrow, style}}
	pad := []Run{{text.Const("  "), style}}
	return marked(p, lead, pad, width, open, pen)
}
