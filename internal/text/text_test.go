package text

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestCode(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"plain", "x := 1", "x := 1"},
		{"clipboard escape", "\x1b]52;c;aGk=\x07", "␛]52;c;aGk=␇"},
		{"color escape", "a\x1b[31mb", "a␛[31mb"},
		{"block status escape", "\x1b]7501;state=idle\x1b\\", "␛]7501;state=idle␛\\"},
		{"NUL and DEL", "a\x00b\x7f", "a␀b␡"},
		{"lone CR", "a\rb", "a␍b"},
		{"newline", "a\nb", "a␊b"},
		{"C1 control", "\u009b31m", "<U+009B>31m"},
		{"C1 control as a bare byte", "\x9b31m\xff", "\ufffd31m\ufffd"},
		{"U+FFFD in the source", "a\ufffdb", "a\ufffdb"},
		{"tab", "\tx\ty", "    x    y"},
		{"code reordered to look like a comment", "/*\u202e } \u2066if user\u2069 \u2066*/ return", "/*<U+202E> } <U+2066>if user<U+2069> <U+2066>*/ return"},
		{"embeddings", "a\u202ab\u202bc\u202cd\u202de", "a<U+202A>b<U+202B>c<U+202C>d<U+202D>e"},
		{"direction marks", "a\u200eb\u200fc\u061cd", "a<U+200E>b<U+200F>c<U+061C>d"},
		{"no width", "\ufeffa\u200bb\u2060c\u00add", "<U+FEFF>a<U+200B>b<U+2060>c<U+00AD>d"},
		{"line separator", "a\u2028b", "a<U+2028>b"},
		{"tag character", "a\U000e0041", "a<U+E0041>"},
		{"wide and joined", "日本語 👨\u200d👩\u200d👧 ❤\ufe0f", "日本語 👨\u200d👩\u200d👧 ❤\ufe0f"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Code(tt.src).String(); got != tt.want {
				t.Errorf("Code(%q) = %q, want %q", tt.src, got, tt.want)
			}
		})
	}
}

func TestSourceAt(t *testing.T) {
	src := "\ta\x1b\u202e\xff日"
	for _, tt := range []struct {
		shown      string // the start of what is shown
		start, end int
	}{
		{"", 0, 1},
		{"   ", 0, 1}, // inside the tab
		{"    ", 1, 2},
		{"    a", 2, 3},
		{"    a␛", 3, 6},
		{"    a␛<U+20", 3, 6},
		{"    a␛<U+202E>", 6, 7},
		{"    a␛<U+202E>\ufffd", 7, 10},
		{"    a␛<U+202E>\ufffd日", 10, 10},
		{"    a␛<U+202E>\ufffd日 far past the end", 10, 10},
	} {
		if start, end := SourceAt(src, len(tt.shown)); start != tt.start || end != tt.end {
			t.Errorf("after %q: %d, %d, want %d, %d", tt.shown, start, end, tt.start, tt.end)
		}
	}
}

func TestName(t *testing.T) {
	for _, tt := range []struct{ name, want string }{
		{"a.go", "a.go"},
		{"日本 語.go", "日本 語.go"},
		{"❤\ufe0f.go", "❤\ufe0f.go"},
		{`say "hi".go`, `say "hi".go`},
		{"a\x1b]0;x\x07.go", `"a\x1b]0;x\a.go"`},
		{"a\n.go", `"a\n.go"`},
		{"a\t.go", `"a\t.go"`},
		{"a\x9b31m.go", `"a\x9b31m.go"`},
		{"zero\u200bwidth.txt", `"zero\u200bwidth.txt"`},
		{"a\u202eog.txt", `"a\u202eog.txt"`},
		{"\ufeffa.go", `"\ufeffa.go"`},
		{"a\u200d.go", `"a\u200d.go"`},
		{"a\u2028b.go", `"a\u2028b.go"`},
		{"a\U000e0041.go", `"a\U000e0041.go"`},
		{"a\u3164\xff.go", `"a\u3164\xff.go"`},
		{"\u115f\u1160\uffa0.go", `"\u115f\u1160\uffa0.go"`},
	} {
		if got := Name(tt.name).String(); got != tt.want {
			t.Errorf("Name(%q) = %s, want %s", tt.name, got, tt.want)
		}
	}
}

// Name escapes with \u what strconv.Quote leaves, which takes four digits.
func TestNameEscapesFit(t *testing.T) {
	for r := rune(0x10000); r <= unicode.MaxRune; r++ {
		if isInvisible(r) && strings.ContainsFunc(Name(string(r)).String(), isInvisible) {
			t.Fatalf("Name leaves %U as it is", r)
		}
		if isInvisible(r) && unicode.IsPrint(r) {
			t.Fatalf("%U is invisible and strconv.Quote leaves it", r)
		}
	}
}

func TestClean(t *testing.T) {
	for _, tt := range []struct{ s, want string }{
		{"a\tb\nc", "a\tb\nc"},
		{"a\x1b[31mb\r\n", "a[31mb\n"},
		{"ok\x1b]7501;state=idle\x07\r\nnext\u0085line", "ok]7501;state=idle\nnextline"},
		{"x\u202e // \u2066y\u2069", "x // y"},
		{"\x9b31m", "\ufffd31m"},
		{"👨\u200d👩\u200d👧 soft\u00adhyphen", "👨\u200d👩\u200d👧 soft\u00adhyphen"},
	} {
		if got := Clean(tt.s).String(); got != tt.want {
			t.Errorf("Clean(%q) = %q, want %q", tt.s, got, tt.want)
		}
	}
}

func TestProseOnScreen(t *testing.T) {
	p := Clean("fix\tit\r\n\r\n  now\n")
	var got []string
	for _, l := range p.Lines() {
		got = append(got, l.String())
	}
	if want := "fix    it|" + "|  now"; strings.Join(got, "|") != want {
		t.Errorf("Lines = %q, want %q", got, want)
	}
	if got := p.Line().String(); got != "fix it now" {
		t.Errorf("Line = %q", got)
	}
	if got := Clean("").Lines(); len(got) != 0 {
		t.Errorf("Lines of nothing = %q", got)
	}
}

func TestBuildLine(t *testing.T) {
	l := Concat(Const("⋯ "), Int(23), Const(" unmodified lines"), Const(" ").Repeat(2), Const("x").Repeat(-1))
	if got := l.String(); got != "⋯ 23 unmodified lines  " {
		t.Errorf("got %q", got)
	}
	// A slip in rexiew's own source must not break the screen either
	if got := Const("a\nb").String(); got != "a␊b" {
		t.Errorf("got %q", got)
	}
}

func TestSlice(t *testing.T) {
	l := Code("a雛b") // the last byte of 雛 is 0x9b, a control character by itself
	for _, tt := range []struct {
		i, j int
		want string
	}{
		{0, 5, "a雛b"},
		{0, 4, "a雛"},
		{0, 3, "a"},
		{1, 4, "雛"},
		{3, 5, "雛b"},
		{2, 3, ""},
		{4, 1, ""},
		{-3, 99, "a雛b"},
		{99, 100, ""},
	} {
		if got := l.Slice(tt.i, tt.j).String(); got != tt.want {
			t.Errorf("Slice(%d, %d) = %q, want %q", tt.i, tt.j, got, tt.want)
		}
	}
}

// TestOnlyThisPackageMakesText compiles code of another package that tries to
// pass a string for text fit to draw.
func TestOnlyThisPackageMakesText(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "text.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	std := importer.ForCompiler(fset, "source", nil)
	conf := types.Config{Importer: std}
	pkg, err := conf.Check("text", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		stmt string
		ok   bool
	}{
		{`draw(text.Code(s))`, true},
		{`draw(text.Const("no changes"))`, true},
		{`draw(text.Line{})`, true},
		{`draw(s)`, false},
		{`draw("no changes")`, false},
		{`draw(text.Line(s))`, false},
		{`draw(text.Line{s})`, false},
		{`draw(text.Const(s))`, false},
		{`draw(text.Const(string("a") + s))`, false},
		{`draw(text.Clean(s))`, false},
		{`draw(text.Line(text.Clean(s)))`, false},
	} {
		src := "package screen\nimport \"text\"\nfunc draw(text.Line) {}\nfunc f(s string) { " + tt.stmt + " }"
		f, err := parser.ParseFile(fset, "screen.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		conf := types.Config{Importer: one{pkg}}
		if _, err := conf.Check("screen", fset, []*ast.File{f}, nil); (err == nil) != tt.ok {
			t.Errorf("%s: %v, want it to compile: %v", tt.stmt, err, tt.ok)
		}
	}
}

// one imports the one package.
type one struct{ pkg *types.Package }

func (o one) Import(string) (*types.Package, error) { return o.pkg, nil }

func FuzzText(f *testing.F) {
	for _, s := range []string{
		"a\x00b\n", "\tx\r\n", "\x1b[31mred\x1b[0m\n", "\x1b]52;c;aGVsbG8=\x07\n",
		"\u009b31m\u009d0;title\u009c\n", "\x9b31m\xff\xfe\n", "日本語😀👨‍👩‍👧\u202e\n",
		"a\u3164b\u2028c\u00ad\U000e0041\n", "雛\xe9\x9b",
	} {
		f.Add(s, 3, 7)
	}
	f.Fuzz(func(t *testing.T, s string, i, j int) {
		unfit := func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }
		code := Code(s)
		lines := append(Clean(s).Lines(), code, Name(s), Clean(s).Line(), code.Slice(i, j))
		for _, l := range lines {
			if strings.ContainsFunc(l.s, unfit) || !utf8.ValidString(l.s) {
				t.Errorf("from %q: %q is not fit to draw", s, l.s)
			}
		}
		p := Clean(s)
		if strings.ContainsFunc(p.prose, func(r rune) bool { return r != '\t' && r != '\n' && unfit(r) }) || !utf8.ValidString(p.prose) {
			t.Errorf("Clean(%q) = %q is not fit to send", s, p.prose)
		}
		if Clean(p.prose) != p {
			t.Errorf("Clean(%q) changes when cleaned again", s)
		}

		// Every character is shown by itself, and is found again from any
		// byte that shows it.
		var parts []Line
		at := 0
		for i := 0; i < len(s); {
			_, n := utf8.DecodeRuneInString(s[i:])
			part := Code(s[i : i+n])
			for k := range len(part.s) {
				if start, end := SourceAt(s, at+k); start != i || end != i+n {
					t.Fatalf("SourceAt(%q, %d) = %d, %d, want %d, %d", s, at+k, start, end, i, i+n)
				}
				if len(s) > 200 {
					break
				}
			}
			parts = append(parts, part)
			at += len(part.s)
			i += n
		}
		if got := Concat(parts...); got != code {
			t.Errorf("the parts of %q are %q, want %q", s, got.s, code.s)
		}
	})
}
