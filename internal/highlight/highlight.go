// Package highlight finds the syntax of source code: which parts of each
// line are a keyword, a comment and so on. It says what a part is and not
// what color it has, so what it found stays right when the theme changes, and
// the same parts can be drawn on any background.
//
// The lexers underneath are hundreds of tables of regular expressions, and
// some of them take minutes or fail on some texts. All of that stays
// in here: the worst that happens to a file is that it has no colors, or has
// them only down to some line.
package highlight

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v3"
)

// Kind is what a part of the code is. Only what is drawn in a color of its
// own has a kind: names, strings and operators have none.
type Kind uint8

const (
	Keyword  Kind = iota + 1 // the name of a tag or a key too
	Type                     // a type, a class or something built into the language
	Constant                 // a number, true, false, nil and the like
	Function                 // the name of a function
	Comment
)

// Span is a part of a line and its kind, by byte offsets in the line.
type Span struct {
	Start, End int
	Kind       Kind
}

// Lines are the spans of each line of a text: in order, apart from each
// other, and never empty. What is between them has no kind.
type Lines [][]Span

// At is the spans of line n, counted from 1 as in a diff. A line there is
// nothing known of has none, 0 and lines past the end among them.
func (l Lines) At(n int) []Span {
	if n < 1 || n > len(l) {
		return nil
	}
	return l[n-1]
}

// Why a text has no spans, or none after some line.
var (
	ErrTooLarge = errors.New("too large to highlight")
	ErrTooSlow  = errors.New("takes too long to highlight")
	// ErrLexer is a fault in the lexer of the language: it panicked, gave up
	// a match that took too long or lost its place in the text.
	ErrLexer = errors.New("the lexer failed")
)

const (
	// maxBytes is the largest text looked at. The common languages take up
	// to a second for this much. Texts made to be hard take memory too, a
	// few hundred times their size.
	maxBytes = 512 << 10
	// maxLine is the longest line looked at. Beyond it lines are data or
	// minified code, and some lexers take time that grows with the square
	// of a line's length.
	maxLine = 5_000
	// maxTime is how long a text may take. The colors come late on a screen
	// already drawn without them, and later than this they surprise more
	// than they help.
	maxTime = 3 * time.Second
	// maxRuns is how many texts are read at once: the two versions of a
	// file, and as many again whose readers were told to stop and have not.
	maxRuns = 4
)

// Highlighter finds the syntax of texts. It can be used by several
// goroutines at once.
type Highlighter struct {
	find func(name, src string) chroma.Lexer
	runs chan struct{} // holds one for each lexer running
}

// New makes a Highlighter. Make one and share it: it is what keeps the
// number of running lexers down.
func New() *Highlighter {
	return &Highlighter{
		find: find,
		runs: make(chan struct{}, maxRuns),
	}
}

// Lines finds the spans of every line of src, the whole text of the file
// called name. A line ends as in package diff: only at "\n", with a "\r"
// before it part of the ending. A file in no known language has no spans, and
// that is no error.
//
// It can take seconds, so call it where nothing waits for it, and draw the
// text without colors meanwhile. When ctx ends it returns at once. With an
// error of this package, the lines returned are those read before it, each of
// them whole.
//
// A lexer cannot be stopped in the middle of a match, which may take two
// seconds before it is given up. One that is still running when Lines returns
// goes on in the background until then, and counts against the number of
// lexers at once.
func (h *Highlighter) Lines(ctx context.Context, name, src string) (Lines, error) {
	if len(src) > maxBytes {
		return nil, ErrTooLarge
	}
	return h.read(ctx, h.find(name, src), src)
}

// read is Lines with a lexer, which is nil for a language that is not known.
func (h *Highlighter) read(ctx context.Context, lexer chroma.Lexer, src string) (Lines, error) {
	if lexer == nil {
		return nil, nil
	}
	if err := h.start(ctx); err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithTimeoutCause(ctx, maxTime, ErrTooSlow)
	defer cancel()

	var p progress
	done := make(chan error, 1)
	go func() {
		defer func() { <-h.runs }()
		done <- p.read(runCtx, lexer, src)
	}()
	var err error
	select {
	case err = <-done:
	case <-runCtx.Done():
		err = ErrTooSlow
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return p.whole(), err
}

// start waits for a place among the running lexers, but no longer than a
// lexer may run: all of them can be ones that have not stopped yet.
func (h *Highlighter) start(ctx context.Context) error {
	select {
	case h.runs <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(maxTime):
		return ErrTooSlow
	}
}

// progress is the lines a lexer has finished. Whoever waits for it takes
// what is there when time is up.
type progress struct {
	mu    sync.Mutex
	lines Lines
}

func (p *progress) finish(line []Span) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lines = append(p.lines, line)
}

func (p *progress) whole() Lines {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clip(p.lines)
}

// read runs the lexer over src, and tells why when it stops before the end.
func (p *progress) read(ctx context.Context, lexer chroma.Lexer, src string) (err error) {
	fault := func(format string, args ...any) error {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return fmt.Errorf("%w: %s: %w", ErrLexer, lexer.Config().Name, fmt.Errorf(format, args...))
	}
	defer func() {
		if r := recover(); r != nil {
			err = fault("panic: %v", r)
		}
	}()
	// The trace is called after every try to match a rule, in a lexer for a
	// part of the text too. A panic is the one way out of those that read
	// everything before they give the first token.
	stop := func(chroma.Trace) {
		if ctx.Err() != nil {
			panic("stopped")
		}
	}
	text := fit(src)
	// The endings are "\n" already: fit saw to it without moving anything.
	tokens, err := lexer.Tokenise(text, chroma.WithEnsureLF(false), chroma.WithTrace(stop))
	if err != nil {
		return fault("%w", err)
	}
	// In TOML the names are all keys or tables, and are not given as such.
	keys := lexer.Config().Name == "TOML"
	var line []Span
	at, start := 0, 0 // offsets in text: where the token and the line are
	for tok := range tokens {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		value := tok.Value
		if rest := text[at:]; !strings.HasPrefix(rest, value) {
			if value != rest+"\n" { // some lexers want one at the end, and add it
				return fault("lost its place")
			}
			value = rest
		}
		kind := kindOf(tok.Type)
		if keys && tok.Type == chroma.NameOther {
			kind = Keyword
		}
		for len(value) > 0 {
			part, _, more := strings.Cut(value, "\n")
			if kind != 0 && part != "" {
				line = add(line, Span{at - start, at - start + len(part), kind})
			}
			at, value = at+len(part), value[len(part):]
			if more {
				p.finish(line)
				at, value = at+1, value[1:]
				line, start = nil, at
			}
		}
	}
	if at < len(text) {
		return fault("stopped before the end")
	}
	p.finish(line)
	return nil
}

// add appends s, or lengthens the last span when s goes on with it: lexers
// give a comment or a number in several pieces.
func add(spans []Span, s Span) []Span {
	if n := len(spans); n > 0 && spans[n-1].End == s.Start && spans[n-1].Kind == s.Kind {
		spans[n-1].End = s.End
		return spans
	}
	return append(spans, s)
}

// fit is src as the lexers can take it. They count characters and end lines
// at "\r" too, so what would shift their count is replaced by as many bytes:
// everything stays at its line and its offset in the line. A line longer than
// maxLine is emptied, which leaves the lines after it their colors.
func fit(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	for line := range strings.Lines(src) {
		line, ended := strings.CutSuffix(line, "\n")
		if ended {
			line = strings.TrimSuffix(line, "\r")
		}
		if len(line) <= maxLine {
			writeFit(&b, line)
		}
		if ended {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func writeFit(b *strings.Builder, line string) {
	if utf8.ValidString(line) && !strings.Contains(line, "\r") {
		b.WriteString(line)
		return
	}
	for i := 0; i < len(line); {
		r, n := utf8.DecodeRuneInString(line[i:])
		switch {
		case r == '\r':
			b.WriteByte(' ')
		case r == utf8.RuneError && n == 1:
			// A letter in another encoding, most likely in a word.
			b.WriteByte('x')
		default:
			b.WriteString(line[i : i+n])
		}
		i += n
	}
}

// kindOf sorts the lexers' types of token into the kinds.
func kindOf(t chroma.TokenType) Kind {
	switch t {
	case chroma.KeywordConstant:
		return Constant
	case chroma.KeywordType, chroma.NameClass, chroma.NameException:
		return Type
	case chroma.NameTag, // without it, HTML, JSON and the like have next to no color
		chroma.NameKeyword, chroma.OperatorWord, chroma.OperatorReserved,
		chroma.CommentPreproc: // #include and #define, which are no comments
		return Keyword
	case chroma.CommentPreprocFile:
		return 0
	}
	switch {
	case t.InCategory(chroma.Keyword):
		return Keyword
	case t.InSubCategory(chroma.NameBuiltin):
		return Type
	case t.InSubCategory(chroma.NameFunction):
		return Function
	case t.InSubCategory(chroma.LiteralNumber):
		return Constant
	case t.InCategory(chroma.Comment):
		return Comment
	}
	return 0
}
