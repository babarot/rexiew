package highlight

import (
	"context"
	"errors"
	"iter"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/text"
)

var kindNames = map[Kind]string{Keyword: "keyword", Type: "type", Constant: "constant", Function: "function", Comment: "comment"}

// found is what lines say of src, each line as "keyword:func function:main".
func found(src string, lines Lines) []string {
	var out []string
	for i, l := range strings.Split(src, "\n") {
		var parts []string
		for _, s := range lines.At(i + 1) {
			parts = append(parts, kindNames[s.Kind]+":"+l[s.Start:s.End])
		}
		out = append(out, strings.Join(parts, " "))
	}
	return out
}

func TestLines(t *testing.T) {
	h := New()
	tests := []struct {
		name, file, src string
		want            []string
	}{
		{"kinds", "a.go", "func add(n int) int {\n\treturn len(s) + 12 // sum\n}\nvar ok = nil",
			[]string{"keyword:func function:add type:int type:int", "keyword:return type:len constant:12 comment:// sum", "", "keyword:var constant:nil"}},
		{"a comment over lines", "a.go", "/* func\n\nif */ x := 1",
			[]string{"comment:/* func", "", "comment:if */ constant:1"}},
		{"a string over lines", "a.go", "s := `if\nfunc`; if x {}",
			[]string{"", "keyword:if"}},
		{"CRLF", "a.sh", "cat <<EOF\r\nif\r\nEOF\r\nif true; then\r\n",
			[]string{"", "", "", "keyword:if keyword:then", ""}},
		{"a lone CR ends no line", "a.go", "x\ry := 1 // é\rz\nfunc",
			[]string{"constant:1 comment:// é\rz", "keyword:func"}},
		{"bytes that are not UTF-8", "a.go", "/* caf\xe9 \xff */ if 1\nfunc \xe9() {}",
			[]string{"comment:/* caf\xe9 \xff */ keyword:if constant:1", "keyword:func function:\xe9"}},
		{"wide characters", "a.py", "x = '日本' # 語\nif x: pass",
			[]string{"comment:# 語", "keyword:if keyword:pass"}},
		{"a preprocessor line is no comment", "a.c", "#define A\n", []string{"keyword:#define A", ""}},
		{"no newline at the end", "a.yaml", "a: true", []string{"keyword:a constant:true"}},
		{"keys of JSON", "a.json", `{"a": "b", "c": [1, null]}`, []string{`keyword:"a" keyword:"c" constant:1 constant:null`}},
		{"keys of TOML", "a.toml", "[a.b]\nc = \"d\"\ne = true", []string{"keyword:a keyword:b", "keyword:c", "keyword:e constant:true"}},
		{"tags", "a.html", `<a href="b">c</a>`, []string{"keyword:a keyword:a"}},
		{"names are no keys elsewhere", "a.js", "a = b", []string{""}},
		{"empty", "a.go", "", []string{""}},
		{"no known language", "a.unknown", "if func", []string{""}},
		{"a script by its first line", "bin/run", "#!/usr/bin/env python3\nif x: pass",
			[]string{"comment:#!/usr/bin/env python3", "keyword:if keyword:pass"}},
		{"a code block in Markdown", "a.md", "# if\n```go\nif x\n```\n", []string{"", "", "keyword:if", "", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines, err := h.Lines(t.Context(), tt.file, tt.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := found(tt.src, lines); !slices.Equal(got, tt.want) {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestAtOutside(t *testing.T) {
	l := Lines{{{0, 1, Keyword}}}
	if l.At(1) == nil || l.At(0) != nil || l.At(2) != nil || l.At(-1) != nil || Lines(nil).At(1) != nil {
		t.Error("At gives spans for a line that is not there, or none for one that is")
	}
}

func TestTooLarge(t *testing.T) {
	h := New()
	if l, err := h.Lines(t.Context(), "a.go", strings.Repeat("x", maxBytes+1)); l != nil || !errors.Is(err, ErrTooLarge) {
		t.Errorf("got %d lines, %v", len(l), err)
	}
}

// TestLongLine checks that a long line costs only its own colors.
func TestLongLine(t *testing.T) {
	src := "if a {\nx := \"" + strings.Repeat("A", maxLine) + "\"\nif b {"
	lines, err := New().Lines(t.Context(), "a.go", src)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"keyword:if", "", "keyword:if"}; !slices.Equal(found(src, lines), want) {
		t.Errorf("got %q, want %q", found(src, lines), want)
	}
}

// TestEndlessLexers has languages whose rules match nothing over and over on
// nearly any text, by themselves and as a block of code in Markdown, where
// nothing of this package sees their tokens.
func TestEndlessLexers(t *testing.T) {
	h := New()
	for _, tt := range [][2]string{
		{"a.jungle", "x := 1 // y\n"},
		{"a.jsonata", "$x{/*a"},
		{"a.md", "```jungle\nx := 1 // y\n```\n\n```go\nif x\n```\n"},
		{"a.md", "```jsonata\n$x{/*a\n```\n\n```go\nif x\n```\n"},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		lines, err := h.Lines(ctx, tt[0], tt[1])
		cancel()
		if err != nil {
			t.Errorf("%s: %v", tt[0], err)
		}
		if tt[0] == "a.md" && !slices.Contains(found(tt[1], lines), "keyword:if") {
			t.Errorf("no colors after the block: %q", found(tt[1], lines))
		}
	}
}

// TestEveryLexer gives each lexer a text made of what opens things in many
// languages. None may keep going, whatever it makes of the text.
func TestEveryLexer(t *testing.T) {
	t.Parallel()
	src := "if x := \"a\" { /*a 'b' `c` <a b=\"1\"> ${d} {{e}} [f](g) #h --i \\\n\t@j $k %l |m\n" +
		strings.Repeat("\"'`/*{([<\\", 5)
	places := make(chan struct{}, runtime.GOMAXPROCS(0))
	var all sync.WaitGroup
	for _, l := range lexers.All() {
		places <- struct{}{}
		all.Go(func() {
			defer func() { <-places }()
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			var p progress
			if err := p.read(ctx, l, src); err != nil && !errors.Is(err, ErrLexer) {
				t.Errorf("%s: %v", l.Config().Name, err)
			}
		})
	}
	all.Wait()
}

// A script cannot ask for the lexer that does not stop.
func TestHTTPIsNoScript(t *testing.T) {
	t.Parallel()
	for _, src := range []string{"#!http\nGET / HTTP/1.1\n", "#!/usr/bin/env HTTP\nGET / HTTP/1.1\n"} {
		if l := find("a", src); l != nil {
			t.Errorf("%q is read as %s", src, l.Config().Name)
		}
	}
}

// TestStops checks that a lexer can be stopped that reads the whole text
// before it gives the first token. Left alone, this one goes on for long.
func TestStops(t *testing.T) {
	t.Parallel()
	h := New()
	src := strings.Repeat("<script>let a = 1;</script><div on:click={f}>{a}</div>\n", 9_000)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if l, err := h.Lines(ctx, "a.svelte", src); l != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %d lines, %v", len(l), err)
	}
	for start := time.Now(); len(h.runs) > 0; time.Sleep(time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the lexer goes on")
		}
	}
}

// TestSharedLexers uses the lexers, which the whole process shares, while
// someone else does. It is for the race detector.
func TestSharedLexers(t *testing.T) {
	const src = "# a\n```go\nif x\n```\n"
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			tokens, err := lexers.Match("a.md").Tokenise(src)
			if err != nil {
				t.Error(err)
				return
			}
			for range tokens {
			}
		})
		all.Go(func() {
			if _, err := New().Lines(t.Context(), "a.md", src); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
}

// fake is a lexer for the files whose names end in its own.
type fake struct {
	chroma.Lexer
	name string
	lex  func(text string) (iter.Seq[chroma.Token], error)
}

func (f fake) Config() *chroma.Config { return &chroma.Config{Name: f.name} }
func (f fake) Tokenise(text string, _ ...chroma.TokeniseOption) (iter.Seq[chroma.Token], error) {
	return f.lex(text)
}

func with(fakes ...fake) *Highlighter {
	h := New()
	h.find = func(name, _ string) chroma.Lexer {
		for _, f := range fakes {
			if strings.HasSuffix(name, "."+f.name) {
				return f
			}
		}
		return nil
	}
	return h
}

// words gives each word of the text as a keyword, after waiting before it.
func words(wait time.Duration) func(string) (iter.Seq[chroma.Token], error) {
	return func(text string) (iter.Seq[chroma.Token], error) {
		return func(yield func(chroma.Token) bool) {
			for text != "" {
				time.Sleep(wait)
				n := strings.IndexAny(text[1:], "\n ") + 1
				if n == 0 {
					n = len(text)
				}
				if !yield(chroma.Token{Type: chroma.Keyword, Value: text[:n]}) {
					return
				}
				text = text[n:]
			}
		}, nil
	}
}

func TestPanic(t *testing.T) {
	const src = "a\nb\nc\nd"
	for name, tt := range map[string]struct {
		lex  func(string) (iter.Seq[chroma.Token], error)
		want []string
	}{
		"early": {
			func(string) (iter.Seq[chroma.Token], error) { panic("early") },
			[]string{"", "", "", ""},
		},
		"late": {
			func(string) (iter.Seq[chroma.Token], error) {
				return func(yield func(chroma.Token) bool) {
					_ = yield(chroma.Token{Type: chroma.Keyword, Value: "a"}) && yield(chroma.Token{Type: chroma.Keyword, Value: "\nb"})
					panic("late")
				}, nil
			},
			[]string{"keyword:a", "", "", ""},
		},
	} {
		lines, err := with(fake{name: "fake", lex: tt.lex}).Lines(t.Context(), "a.fake", src)
		if !errors.Is(err, ErrLexer) {
			t.Errorf("%s: error = %v", name, err)
		}
		if got := found(src, lines); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, want %q", name, got, tt.want)
		}
	}
}

// TestLostPlace has a lexer that gives other text than it was given: from
// there on, nothing says which part of the line is meant.
func TestLostPlace(t *testing.T) {
	const src = "a\nb\nc"
	for name, toks := range map[string][]chroma.Token{
		"other text": {{Type: chroma.Keyword, Value: "a\n"}, {Type: chroma.Keyword, Value: "x\n"}, {Type: chroma.Keyword, Value: "c"}},
		"too little": {{Type: chroma.Keyword, Value: "a\n"}, {Type: chroma.Keyword, Value: "b"}},
		"too much":   {{Type: chroma.Keyword, Value: "a\n"}, {Type: chroma.Keyword, Value: "b\ncc"}},
	} {
		h := with(fake{name: "fake", lex: func(string) (iter.Seq[chroma.Token], error) { return chroma.Literator(toks...), nil }})
		lines, err := h.Lines(t.Context(), "a.fake", src)
		if !errors.Is(err, ErrLexer) {
			t.Errorf("%s: error = %v", name, err)
		}
		if got, want := found(src, lines), []string{"keyword:a", "", ""}; !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

// TestSlow checks that what a slow lexer found in time is kept.
func TestSlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := with(fake{name: "fake", lex: words(maxTime / 4)})
		start := time.Now()
		src := strings.Repeat("a\n", 100)
		lines, err := h.Lines(t.Context(), "a.fake", src)
		if !errors.Is(err, ErrTooSlow) {
			t.Errorf("error = %v", err)
		}
		if lines.At(1) == nil || lines.At(100) != nil {
			t.Errorf("got %q", found(src, lines))
		}
		if d := time.Since(start); d != maxTime {
			t.Errorf("took %s", d)
		}
		time.Sleep(maxTime) // it ends at its next word
	})
}

// TestStuck has a lexer that does not hear that it is to stop.
func TestStuck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		h := with(
			fake{name: "stuck", lex: func(text string) (iter.Seq[chroma.Token], error) {
				<-release
				return words(0)(text)
			}},
			fake{name: "fake", lex: words(0)},
		)
		start := time.Now()
		if l, err := h.Lines(t.Context(), "a.stuck", "a"); l != nil || !errors.Is(err, ErrTooSlow) {
			t.Errorf("got %d lines, %v", len(l), err)
		}
		if d := time.Since(start); d != maxTime {
			t.Errorf("gave up after %s", d)
		}
		if l, err := h.Lines(t.Context(), "b.fake", "a"); err != nil || len(l) != 1 {
			t.Errorf("another file meanwhile: %d lines, %v", len(l), err)
		}
		close(release)
		synctest.Wait()
		if len(h.runs) != 0 {
			t.Errorf("%d lexers still have their place", len(h.runs))
		}
	})
}

// TestAllStuck fills every place with lexers that do not stop.
func TestAllStuck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		h := with(fake{name: "stuck", lex: func(string) (iter.Seq[chroma.Token], error) {
			<-release
			return chroma.Literator(), nil
		}}, fake{name: "fake", lex: words(0)})
		for range maxRuns {
			go func() { _, _ = h.Lines(t.Context(), "a.stuck", "a") }()
		}
		synctest.Wait()
		start := time.Now()
		if _, err := h.Lines(t.Context(), "a.fake", "a"); !errors.Is(err, ErrTooSlow) || time.Since(start) != maxTime {
			t.Errorf("got %v after %s", err, time.Since(start))
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := h.Lines(ctx, "a.fake", "a"); !errors.Is(err, context.Canceled) {
			t.Errorf("canceled while waiting for a place: %v", err)
		}
		close(release)
	})
}

func TestCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ended := false
		h := with(fake{name: "fake", lex: func(text string) (iter.Seq[chroma.Token], error) {
			time.Sleep(time.Second) // where it does not hear
			ended = true
			return words(time.Hour)(text)
		}})
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Millisecond, cancel)
		start := time.Now()
		l, err := h.Lines(ctx, "a.fake", strings.Repeat("a\n", 100))
		if l != nil || !errors.Is(err, context.Canceled) || time.Since(start) != time.Millisecond {
			t.Errorf("got %d lines, %v after %s", len(l), err, time.Since(start))
		}
		// It goes on until it can notice, and one word further.
		time.Sleep(time.Second + time.Hour)
		synctest.Wait()
		if !ended || len(h.runs) != 0 {
			t.Errorf("ended %t, %d lexers still running", ended, len(h.runs))
		}
	})
}

func TestInterpreter(t *testing.T) {
	for src, want := range map[string]string{
		"#!/bin/sh\nx":                         "sh",
		"#!/usr/bin/env python3.12\n":          "python",
		"#!/usr/bin/env -S A=1 ruby -w":        "ruby",
		"#! /usr/local/bin/bash -e\r\n":        "bash",
		"#!\n":                                 "",
		"#!/usr/bin/env":                       "",
		"echo #!/bin/sh":                       "",
		"":                                     "",
		"#!" + strings.Repeat("/", 1000) + "x": "",
	} {
		if got := interpreter(src); got != want {
			t.Errorf("interpreter(%.40q) = %q, want %q", src, got, want)
		}
	}
}

// draw puts the three together that a line of the diff is drawn from: its
// text made fit for the screen, the syntax, and the words that changed.
func draw(line string, syntax []Span, words []diff.Span) string {
	cuts := []int{0, len(line)}
	for _, s := range syntax {
		cuts = append(cuts, s.Start, s.End)
	}
	for _, w := range words {
		cuts = append(cuts, w.Start, w.End)
	}
	slices.Sort(cuts)
	var out []text.Line
	for i := range len(cuts) - 1 {
		out = append(out, text.Code(line[cuts[i]:cuts[i+1]]))
	}
	return text.Concat(out...).String()
}

func FuzzLines(f *testing.F) {
	names := []string{"a.go", "a.md", "a.html", "a.php", "a.py", "a.js", "a.svelte", "a.yaml", "a.rb", "a.jungle", "a.rst", "a.c", "a.sh", "a.raku", "a.erb"}
	for i, src := range []string{
		"func a() { /* x\n*/ return \"\x1b[31m\" }\r\n", "# a\n```go\nif\n```\n<b>x</b>\n", "<script>let a = 1</script>\n<?php if (1) { ?>",
		"a\rb\r\nc\n\n", "\xff\xfe\x00a\n", "日本\u2028語\u202e // \xe6\x97\n", "\ufeffimport x\n", "'''\n\"\"\"", "{{ a }}{% if %}", "",
	} {
		f.Add(uint8(i), src)
	}
	h := New()
	f.Fuzz(func(t *testing.T, name uint8, src string) {
		lines, err := h.Lines(t.Context(), names[int(name)%len(names)], src)
		if errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		all := strings.Split(src, "\n")
		if len(lines) > len(all) {
			t.Fatalf("%d lines of %d", len(lines), len(all))
		}
		for i, spans := range lines {
			line := all[i]
			if i < len(all)-1 {
				line = strings.TrimSuffix(line, "\r")
			}
			end := 0
			for _, s := range spans {
				if s.Start < end || s.End <= s.Start || s.End > len(line) || s.Kind == 0 || s.Kind > Comment {
					t.Fatalf("line %d, %q: spans %v", i+1, line, spans)
				}
				end = s.End
				if s.Start < len(line) && !utf8.RuneStart(line[s.Start]) && utf8.ValidString(line) {
					t.Fatalf("line %d, %q: %v starts inside a character", i+1, line, s)
				}
			}
			words, _ := diff.Inline(line, "x"+line)
			if got, want := draw(line, spans, words), text.Code(line).String(); got != want {
				t.Fatalf("line %d is drawn as %q, want %q", i+1, got, want)
			}
		}
	})
}

func BenchmarkLines(b *testing.B) {
	h := New()
	for name, src := range map[string]string{
		"a.go": "func add(a, b int) int {\n\treturn a + b // the sum, \"as is\"\n}\n\n",
		"a.md": "# A title\n\nSome *text* with `code` and a [link](to).\n\n```go\nx := 1\n```\n",
		"a.ts": "export const add = (a: number): string => `${a}` + 'x'; // sum\n",
	} {
		src = strings.Repeat(src, 100<<10/len(src))
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for b.Loop() {
				if _, err := h.Lines(b.Context(), name, src); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
