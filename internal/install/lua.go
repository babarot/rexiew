package install

import (
	"fmt"
	"regexp"
	"strings"
)

// repository is rexiew as a plugin manager is told to load it, by the owner
// and the name on GitHub, whose owner can be that of a fork. A path, such as
// that of the program in a layout, is none.
var repository = regexp.MustCompile(`^[A-Za-z0-9-]+/rexiew$`)

// quote is s as a Lua string. Go's own quoting has escapes, such as \u200b,
// that the Lua of Rex does not know.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < ' ' || c == '\x7f':
			fmt.Fprintf(&b, `\%03d`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// source is Lua source, read as far as it takes to find where it loads rexiew.
type source struct {
	src    string
	tokens []token
	// loads are the tokens that name the module where it is loaded, as in
	// require("rexiew"), and names those that may, as in plugin("rexiew") or
	// the "owner/rexiew" of a plugin manager.
	loads, names []int
	// returns is set when the file ends with a return, after which Lua allows
	// nothing.
	returns bool
}

type span struct{ start, end int }

// token is a word, a string or one other character. The text of a string is
// what is between its quotes.
type token struct {
	kind tokenKind
	text string
	span
}

type tokenKind int

const (
	word tokenKind = iota
	str
	symbol
)

func readLua(src string) (source, error) {
	l := source{src: src}
	if err := l.scan(); err != nil {
		return l, err
	}
	depth := 0
	for i, t := range l.tokens {
		if t.kind == str && (t.text == "rexiew" || strings.HasSuffix(t.text, "/rexiew.lua") || repository.MatchString(t.text)) {
			if l.isLoad(i) {
				l.loads = append(l.loads, i)
			} else {
				l.names = append(l.names, i)
			}
		}
		if t.kind != word {
			continue
		}
		switch t.text {
		case "if", "do", "function", "repeat": // while and for have a do
			depth++
		case "end", "until":
			depth--
		case "return":
			l.returns = l.returns || depth == 0
		}
	}
	return l, nil
}

// isLoad reports whether the string at i goes to require or dofile, called by
// itself or through pcall.
func (l source) isLoad(i int) bool {
	for _, t := range l.tokens[max(i-2, 0):i] {
		if t.kind == word && (t.text == "require" || t.text == "dofile") {
			return true
		}
	}
	return false
}

func (l source) line(i int) int { return 1 + strings.Count(l.src[:l.tokens[i].start], "\n") }

// setupStatement is the lines of the statement that Install adds, whatever
// settings it has by now, given the token that names the module in it. It is
// false when it is written another way, or shares its lines with other code.
func (l source) setupStatement(name int) (span, bool) {
	first := name - 2
	if first < 0 || !l.at(first, "require", "(") || !l.at(name+1, ")", ".", "setup") {
		return span{}, false
	}
	last, ok := l.closing(name + 4)
	if !ok {
		return span{}, false
	}
	// It must be a statement, and not a part of one.
	if first > 0 {
		switch p := l.tokens[first-1]; {
		case p.kind == word && isOperator(p.text),
			p.kind == symbol && !strings.Contains(";)]}", p.text):
			return span{}, false
		}
	}
	next := last + 1
	if l.at(next, ";") {
		next++
	}
	if next < len(l.tokens) {
		if n := l.tokens[next]; n.kind != word || isOperator(n.text) && n.text != "return" {
			return span{}, false
		}
	}
	s := span{l.tokens[first].start, l.tokens[next-1].end}
	lineStart := strings.LastIndexByte(l.src[:s.start], '\n') + 1
	if strings.TrimSpace(l.src[lineStart:s.start]) != "" {
		return span{}, false
	}
	s.start = lineStart
	rest, _, newline := strings.Cut(l.src[s.end:], "\n")
	s.end += len(rest)
	if newline {
		s.end++
	}
	// A comment in brackets may go on after the line.
	if rest = strings.TrimSpace(rest); rest != "" && !strings.HasPrefix(rest, "--") || strings.HasPrefix(rest, "--[") {
		return span{}, false
	}
	if s.start > 0 {
		above := strings.LastIndexByte(l.src[:s.start-1], '\n') + 1
		if strings.HasPrefix(l.src[above:], addedMark) {
			s.start = above
		}
	}
	return s, true
}

// isOperator reports whether a word joins what is around it into one
// statement.
func isOperator(w string) bool {
	switch w {
	case "and", "or", "not", "return", "in":
		return true
	}
	return false
}

// at reports whether the tokens from i on are these words and characters.
func (l source) at(i int, texts ...string) bool {
	if i+len(texts) > len(l.tokens) {
		return false
	}
	for j, s := range texts {
		if t := l.tokens[i+j]; t.kind == str || t.text != s {
			return false
		}
	}
	return true
}

// closing is the bracket that closes the one at i.
func (l source) closing(i int) (int, bool) {
	if !l.at(i, "{") && !l.at(i, "(") {
		return 0, false
	}
	depth := 0
	for ; i < len(l.tokens); i++ {
		if l.tokens[i].kind != symbol {
			continue
		}
		switch l.tokens[i].text {
		case "{", "(", "[":
			depth++
		case "}", ")", "]":
			depth--
		}
		if depth == 0 {
			return i, true
		}
	}
	return 0, false
}

// scan splits the source into tokens, leaving out the comments.
func (l *source) scan() error {
	src := l.src
	add := func(kind tokenKind, text string, start, end int) {
		l.tokens = append(l.tokens, token{kind, text, span{start, end}})
	}
	unfinished := func(what string, at int) error {
		return fmt.Errorf("the %s on line %d has no end", what, 1+strings.Count(src[:at], "\n"))
	}
	for i := 0; i < len(src); {
		start := i
		switch c := src[i]; {
		case strings.HasPrefix(src[i:], "--"):
			i += 2
			if _, end, long := longBracket(src, i); long {
				if end < 0 {
					return unfinished("comment", start)
				}
				i = end
			} else if n := strings.IndexByte(src[i:], '\n'); n >= 0 {
				i += n
			} else {
				i = len(src)
			}
		case c == '"' || c == '\'':
			for i++; i < len(src) && src[i] != c && src[i] != '\n'; i++ {
				if src[i] == '\\' {
					i++
				}
			}
			if i >= len(src) || src[i] != c {
				return unfinished("string", start)
			}
			i++
			add(str, src[start+1:i-1], start, i)
		case isWordByte(c):
			for i < len(src) && isWordByte(src[i]) {
				i++
			}
			add(word, src[start:i], start, i)
		case strings.IndexByte(" \t\r\n\v\f", c) >= 0:
			i++
		default:
			if body, end, long := longBracket(src, i); long {
				if end < 0 {
					return unfinished("string", start)
				}
				add(str, body, start, end)
				i = end
				continue
			}
			i++
			add(symbol, src[start:i], start, i)
		}
	}
	return nil
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// longBracket reads [[ ]] or [==[ ]==] at i: what is in it and where it ends,
// below 0 when it does not. It is false when there is no such bracket at i.
func longBracket(src string, i int) (body string, end int, ok bool) {
	rest, ok := strings.CutPrefix(src[i:], "[")
	if !ok {
		return "", 0, false
	}
	level := len(rest) - len(strings.TrimLeft(rest, "="))
	if !strings.HasPrefix(rest[level:], "[") {
		return "", 0, false
	}
	start := i + level + 2
	n := strings.Index(src[start:], "]"+strings.Repeat("=", level)+"]")
	if n < 0 {
		return "", -1, true
	}
	return src[start : start+n], start + n + level + 2, true
}
