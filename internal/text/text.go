// Parts adapted from rexdiff (MIT), Copyright (c) 2026 Redowan Delowar.

// Package text makes text that others wrote fit to draw or to send: the
// contents and names of files, what Git and gh print, pull requests, the
// names of agents. An escape sequence in a file must not reach the terminal,
// nor a character that reorders the line hide what the code does.
//
// Text that is fit has types of its own, Line and Prose, which only this
// package can make, so the compiler finds the place that forgot. The drawing
// code takes a Line where it would take a string, measures and styles what
// its String gives, and adds escape sequences of its own only after that.
package text

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Line is text for one row of the screen, or a part of one. It is valid
// UTF-8 with no control character, newline and tab included, and nothing
// that changes the order of the characters. The zero value is empty.
type Line struct{ s string }

// String is the text, for measuring it and for writing it out.
func (l Line) String() string { return l.s }

// Prose is text of several lines, for a pull request's description or a
// message to an agent. Its only control characters are tabs and newlines. A
// Line cannot be had from it by mistake, since a newline would break the
// screen. The zero value is empty.
//
// The field is not named as Line's is: were the two structs the same, Go
// would convert one to the other.
type Prose struct{ prose string }

// String is the text, for sending it or for a Markdown renderer.
func (p Prose) String() string { return p.prose }

const tab = "    "

// Code is a line of source code, or a part of one, with what cannot be seen
// made visible: control characters as their symbols, other invisible
// characters by number as <U+202E>, a byte that is not UTF-8 as U+FFFD. A
// tab is always four spaces, wherever it stands.
//
// Each character is shown by itself, so the parts of a line can be made one
// by one, for a style each, and the length of Code(src[:i]) is where byte i
// of src is shown. SourceAt goes the other way.
func Code(src string) Line {
	if isPrintableASCII(src) {
		return Line{src}
	}
	var b strings.Builder
	b.Grow(len(src))
	for i := 0; i < len(src); {
		r, n := utf8.DecodeRuneInString(src[i:])
		if s, ok := visible(r, n); ok {
			b.WriteString(s)
		} else {
			b.WriteString(src[i : i+n])
		}
		i += n
	}
	return Line{b.String()}
}

// SourceAt tells which character of src is shown at byte at of Code(src), as
// the range of its bytes in src. Any of the four spaces of a tab gives the
// tab, so a selection from the start of its first character to the end of
// its last copies the source and not what stands for it. Past the end, both
// are the length of src.
func SourceAt(src string, at int) (start, end int) {
	shown := 0
	for i := 0; i < len(src); {
		r, n := utf8.DecodeRuneInString(src[i:])
		if s, ok := visible(r, n); ok {
			shown += len(s)
		} else {
			shown += n
		}
		if at < shown {
			return i, i + n
		}
		i += n
	}
	return len(src), len(src)
}

// Name is the name of a file, quoted as in Go when it has an invisible
// character or is not UTF-8, so that a name cannot pass for another by what
// is not seen, and a newline in one does not make two lines.
func Name(name string) Line {
	if !strings.ContainsFunc(name, isInvisible) && utf8.ValidString(name) {
		return Line{name}
	}
	q := strconv.Quote(name)
	if !strings.ContainsFunc(q, isInvisible) {
		return Line{q}
	}
	// strconv.Quote leaves the characters that Unicode counts as letters but
	// that show nothing, such as U+3164. All are below U+10000.
	var b strings.Builder
	for _, r := range q {
		if isInvisible(r) {
			b.WriteString(`\u` + hex(r))
		} else {
			b.WriteRune(r)
		}
	}
	return Line{b.String()}
}

// Clean is text people read as sentences: control characters other than tab
// and newline are removed, and so are those that change the order of the
// text. The characters that join emoji stay.
func Clean(s string) Prose {
	return Prose{strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || !unicode.IsControl(r) && !unicode.Is(unicode.Bidi_Control, r) {
			return r
		}
		return -1
	}, s)}
}

// Lines are the lines of p for the screen, with tabs as four spaces. A
// newline at the end makes no empty line after it.
func (p Prose) Lines() []Line {
	var out []Line
	for l := range strings.Lines(p.prose) {
		out = append(out, Line{strings.ReplaceAll(strings.TrimSuffix(l, "\n"), "\t", tab)})
	}
	return out
}

// Line is all of p in one row, for what is meant to be short: a title, the
// name of an agent or a branch, an error. Every run of white space is one
// space.
func (p Prose) Line() Line { return Line{strings.Join(strings.Fields(p.prose), " ")} }

// constant is a type no other package can name, so that only a constant
// written in the source converts to it.
type constant string

// Const is text written in rexiew's own source. It takes no string variable:
//
//	text.Const("no changes") // compiles
//	text.Const(branch)       // does not
func Const(s constant) Line { return Code(string(s)) }

// Int is a number, such as a line's or a count.
func Int(n int) Line { return Line{strconv.Itoa(n)} }

// Concat joins the parts.
func Concat(parts ...Line) Line {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.s)
	}
	return Line{b.String()}
}

// Repeat is l n times, and nothing when n is not positive, as when there is
// no room to fill.
func (l Line) Repeat(n int) Line { return Line{strings.Repeat(l.s, max(n, 0))} }

// Slice is the part from byte i up to byte j of l.String(), for cutting at a
// width the drawing code measured. An offset inside a character moves to its
// start and one outside l to its nearest end: half a character is bytes some
// terminals take as control characters.
func (l Line) Slice(i, j int) Line {
	i, j = l.boundary(i), l.boundary(j)
	return Line{l.s[i:max(i, j)]}
}

func (l Line) boundary(i int) int {
	i = min(max(i, 0), len(l.s))
	for i > 0 && i < len(l.s) && !utf8.RuneStart(l.s[i]) {
		i--
	}
	return i
}

func isPrintableASCII(s string) bool {
	for i := range len(s) {
		if s[i] < ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}

// visible is what stands for r, decoded from n bytes, in a line of code, and
// false when r is shown as it is.
func visible(r rune, n int) (string, bool) {
	switch {
	case r == '\t':
		return tab, true
	case r < ' ':
		return string('\u2400' + r), true
	case r == '\x7f':
		return "\u2421", true
	case r == utf8.RuneError && n == 1:
		return "\ufffd", true
	case r == '\u200c' || r == '\u200d':
		// The joiners shape emoji and several scripts, and are not seen
		// there on purpose.
		return "", false
	case isInvisible(r):
		return "<U+" + strings.ToUpper(hex(r)) + ">", true
	}
	return "", false
}

// hex is r in at least four digits.
func hex(r rune) string {
	h := strconv.FormatInt(int64(r), 16)
	return strings.Repeat("0", max(4-len(h), 0)) + h
}

// isInvisible reports whether a terminal shows r with no mark of its own.
func isInvisible(r rune) bool {
	if r < utf8.RuneSelf {
		return r < ' ' || r == '\x7f'
	}
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp,
		unicode.Other_Default_Ignorable_Code_Point)
}
