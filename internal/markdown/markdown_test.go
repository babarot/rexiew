package markdown

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/util"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

var update = flag.Bool("update", false, "rewrite the rows in testdata")

func file(t testing.TB, src string) *Doc {
	t.Helper()
	d, err := Parse(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func message(t testing.TB, src string) *Doc {
	t.Helper()
	d, err := ParseMessage(t.Context(), text.Clean(src))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// plain is a row without its styles.
func plain(r Row) string {
	var b strings.Builder
	for _, run := range r.Runs {
		b.WriteString(run.Text.String())
	}
	return b.String()
}

// shown is all of a text as it is on the screen.
func shown(d *Doc, width int, open bool) string {
	var b strings.Builder
	for i := range d.Blocks {
		for _, r := range d.Blocks[i].Rows(width, open, draw.Pen{}) {
			b.WriteString(plain(r) + "\n")
		}
	}
	return b.String()
}

var kindNames = [...]string{Plain: "plain", Title: "title", Heading: "heading", Quote: "quote", CodeSpan: "span", CodeText: "code",
	Link: "link", URL: "url", Summary: "summary", Mark: "mark", Faint: "faint"}

// dump is all of a text with its lines, and what each run is.
func dump(d *Doc, width int, open bool) string {
	var b strings.Builder
	for i := range d.Blocks {
		k := &d.Blocks[i]
		if k.Gap {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%d-%d", k.First, k.Last)
		for _, c := range k.Code {
			fmt.Fprintf(&b, " code %q in %q", c.Text, c.Lang)
		}
		b.WriteString("\n")
		for _, r := range k.Rows(width, open, draw.Pen{}) {
			var kinds []string
			for _, run := range r.Runs {
				kind := kindNames[run.Kind]
				if run.Bold {
					kind += "+bold"
				}
				if run.Italic {
					kind += "+italic"
				}
				if n := len(kinds); n == 0 || kinds[n-1] != kind {
					kinds = append(kinds, kind)
				}
			}
			row := plain(r)
			fmt.Fprintf(&b, "  %s|%s|%s %s\n", []string{"\\", " ", "-"}[r.Glue], row,
				strings.Repeat(" ", max(width-textWidth(text.Code(row), draw.Pen{}), 0)), strings.Join(kinds, " "))
		}
	}
	return b.String()
}

func TestForms(t *testing.T) {
	sources, err := filepath.Glob("testdata/*.md")
	if err != nil || len(sources) == 0 {
		t.Fatal("no texts to try", err)
	}
	for _, path := range sources {
		name := strings.TrimSuffix(filepath.Base(path), ".md")
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		type view struct {
			name  string
			width int
			open  bool
			doc   *Doc
		}
		views := []view{{"60", 60, true, file(t, string(src))}, {"24", 24, true, file(t, string(src))}}
		if strings.HasPrefix(name, "message") {
			views = []view{{"open", 60, true, message(t, string(src))}, {"closed", 60, false, message(t, string(src))}}
		}
		for _, v := range views {
			t.Run(name+"-"+v.name, func(t *testing.T) {
				got := dump(v.doc, v.width, v.open)
				path := filepath.Join("testdata", name+"-"+v.name+".txt")
				if *update {
					if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if got != string(want) {
					t.Errorf("%s differs, run with -update to see how:\n%s", path, got)
				}
			})
		}
	}
}

func nested(marker string, depth int) string {
	var b strings.Builder
	for d := range depth {
		fmt.Fprintf(&b, "%s%s item %d\n", strings.Repeat(" ", d*(len(marker)+1)), marker, d)
	}
	return b.String()
}

func TestDepth(t *testing.T) {
	const note = "block nested too deeply to render · source below"
	fence := "```\n" + strings.Repeat(" ", 40) + "far in\n" + strings.Repeat("> ", 30) + "x\n```\n"
	for _, c := range []struct {
		name, src string
		deep      bool
		has       string
	}{
		{"quotes at the limit", strings.Repeat("> ", 12) + "deep", false, "│ deep"},
		{"quotes over it", strings.Repeat("> ", 13) + "deep", true, "> > > deep"},
		{"many quotes", strings.Repeat("> ", 5000) + "deep", true, "> > >"},
		{"items at the limit", nested("-", 12), false, "• item 11"},
		{"items over it", nested("-", 13), true, "- item 12"},
		{"numbers at the limit", nested("1.", 12), false, "1. item 11"},
		{"numbers over it", nested("1.", 13), true, "1. item 12"},
		{"items on a line", strings.Repeat("- ", 13) + "deep", true, "- - -"},
		{"all kinds", strings.Repeat("> - 1. ", 5) + "deep", true, "> - 1. > - 1."},
		{"footnotes", strings.Repeat("[^a]: ", 13) + "deep", true, "[^a]: [^a]:"},
		{"code that looks deep", fence, false, "> > >"},
		{"code in an item", "- item\n\n  " + strings.ReplaceAll(fence, "\n", "\n  "), false, "> > >"},
		{"code in a quote", "> ```\n> " + strings.Repeat("> ", 50) + "x\n", false, "> > >"},
		{"indented code", "    " + strings.Repeat("- ", 20) + "x", false, "- - -"},
		{"after a fence that ends with its item", "- ```\n" + nested("-", 13), true, "- item 12"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := shown(file(t, "# Title\n\n"+c.src+"\n\nThe *end*.\n"), 200, true)
			if strings.Contains(got, note) != c.deep || !strings.Contains(got, c.has) {
				t.Errorf("want %q, and deep %v:\n%s", c.has, c.deep, got)
			}
			// Only the block itself is shown as it is written.
			if !strings.Contains(got, " Title ") || !strings.Contains(got, "The end.") {
				t.Errorf("the blocks around it are not rendered:\n%s", got)
			}
		})
	}
}

func TestSizes(t *testing.T) {
	if _, err := Parse(t.Context(), strings.Repeat("a", maxBytes+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a file over the limit: %v", err)
	}
	if _, err := Parse(t.Context(), strings.Repeat("a", maxBytes)); err != nil {
		t.Errorf("a file at the limit: %v", err)
	}
	const note = "block too large to render · source below"
	rows := func(bytes int) string { return "|a|b|\n|-|-|\n" + filled("|*x*|y|\n")(bytes-13) + "|" }
	for _, c := range []struct {
		name, src string
		large     bool
		has       string
	}{
		{"a table at the limit", rows(maxBlock), false, "x  │ y"},
		{"a table over it", rows(maxBlock + 1), true, "|*x*|y|"},
		// The limit is for an item, and not for the list.
		{"a long list", strings.Repeat("- an *item*\n", 2*maxBlock/12), false, "• an item"},
		{"a long item", "- " + strings.Repeat("*word* ", maxBlock/7+1), true, "- *word*"},
		{"empty cells", strings.Repeat("|a", 250) + "\n" + strings.Repeat("|-", 250) + "\n" + strings.Repeat("|\n", 250), true, "|a|a"},
		{"definitions in one paragraph", strings.Repeat("[a]: b\n", maxDefLines+1), true, "[a]: b"},
		{"as many as are allowed", strings.Repeat("[a]: b\n", maxDefLines), false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := shown(file(t, "# Title\n\n"+c.src+"\n\nThe *end* of [it].\n\n[it]: /there\n"), 200, true)
			if strings.Contains(got, note) != c.large || !strings.Contains(got, c.has) {
				t.Errorf("want %q, and large %v:\n%.2000s", c.has, c.large, got)
			}
			if !strings.Contains(got, " Title ") || !strings.Contains(got, "The end of it (/there).") {
				t.Errorf("the blocks around it are not rendered:\n%.2000s", got)
			}
		})
	}
}

func TestDefinitions(t *testing.T) {
	long := "https://example.com/" + strings.Repeat("a", maxURL)
	got := shown(file(t, "See [d], [e] and [f](<"+long+">).\n\n[d]: "+long+"\n[E]: /e 'title'\n"), 5000, true)
	short := long[:startURL] + "…"
	if want := "See d (" + short + "), e (/e) and f (" + short + ").\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	// Each of the many links to a definition shows it.
	def := "\n\n[d]: /" + strings.Repeat("a", 1900)
	if _, err := Parse(t.Context(), strings.Repeat("[d]\n\n", 1000)+def); err != nil {
		t.Errorf("a thousand links: %v", err)
	}
	if _, err := Parse(t.Context(), strings.Repeat("[d]\n\n", 2000)+def); !errors.Is(err, ErrTooLarge) {
		t.Errorf("two thousand links: %v", err)
	}
}

// TestKnownLinks checks that a block leaves no definition behind: it would
// point into the text of that block while the next one is read.
func TestKnownLinks(t *testing.T) {
	p, pc := newParsers(), parser.NewContext()
	if _, err := p.parse(p.whole, pc, "[a]: b\n\n[a]\n"); err != nil {
		t.Fatal(err)
	}
	if n := len(pc.LinkDefinitions()); n > 0 {
		t.Errorf("%d definitions are kept", n)
	}
	if _, err := p.parse(p.blocks, pc, "[a]: b\n"); err != nil || len(pc.LinkDefinitions()) != 1 {
		t.Errorf("the first time through has to find them: %v", err)
	}
}

func TestFault(t *testing.T) {
	// Without a parser it runs into a nil pointer.
	if root, err := newParsers().parse(nil, parser.NewContext(), "a"); !errors.Is(err, ErrParser) || root != nil {
		t.Errorf("got %v, %v", root, err)
	}
}

// ending is a context that ends after it was looked at a number of times.
type ending struct {
	context.Context
	left int
}

func (e *ending) Err() error {
	if e.left--; e.left < 0 {
		return context.Canceled
	}
	return nil
}

// TestOneByOne checks that a block does not depend on the others being read
// before it, by the same text read in one go.
func TestOneByOne(t *testing.T) {
	inOne := func(src string) *Doc {
		b := &builder{p: newParsers(), src: src, defs: map[string]parser.LinkDefinition{}, doc: &Doc{src: src, starts: lineStarts(src), uses: map[string]use{}}}
		pc := parser.NewContext()
		root, err := b.p.parse(b.p.blocks, pc, src)
		if err != nil {
			t.Fatal(err)
		}
		for _, def := range pc.LinkDefinitions() {
			b.defs[util.ToLinkReference(def.Label())] = parser.NewLinkDefinition(def.Label(), def.Destination(), nil)
		}
		if chunks := b.chunks(root, 0); len(chunks) > 0 {
			b.p.deep, b.p.large = nil, nil
			b.item = chunk{first: chunks[0].first, last: len(b.doc.starts), number: -1}
			b.base = b.doc.starts[chunks[0].first-1]
			b.text = []byte(src[b.base:])
			// All definitions are known here, and not only those looked for.
			pc := parser.NewContext()
			for _, def := range b.defs {
				pc.AddLinkDefinition(def)
			}
			root, err := b.p.parse(b.p.whole, pc, src[b.base:])
			if err != nil {
				t.Fatal(err)
			}
			inOrder(root)
			b.blocks(root, &level{}, false)
		}
		b.finish()
		return b.doc
	}
	compare := func(src string) {
		t.Helper()
		all := func(d *Doc) string {
			for i := range d.Blocks {
				d.Blocks[i].Gap = false // is by the lists of the first time through
			}
			return dump(d, 60, true)
		}
		if got, want := all(file(t, src)), all(inOne(src)); got != want {
			t.Fatalf("%q\none by one:\n%s\nin one go:\n%s", src, got, want)
		}
	}
	for _, src := range []string{
		"- a\n\n---\n",
		"- abc\n\n- - -\n",
		"* Note\n\ntext\n\n* * *\n\nmore\n",
		"**Bold start** of a paragraph\n\nwords\n\n******************************\n",
		"# T\n\n- one\n- two\n\n-----\n\n## Next\n",
		"text <!-- never closed, a long line of words that goes on\n\nshort <!-- a comment --> tail\n",
		"a <? x\n\nb <?php echo 1 ?> c\n",
		"- a\n  - b\n  - - -\n\n- next item\n",
		"[ẞ  a\nB] [c\\]] [d]\n\n> [e\n> f] ![x][ G ]\n\n[SS A b]: 1\n[c\\]]: 2\n[E F]: 3\n[g]: 4\n",
		"http://a.b\\[c]\n\n[c]: d\n",
	} {
		compare(src)
	}

	r := rand.New(rand.NewPCG(3, 4))
	parts := []string{"a\n", "b c\n", "\n", "\n", "\n", "- ", "* ", "+ ", "1. ", "2. ", "7) ", "> ", "  ", "    ", "   ", "\t", "# h\n", "---\n", "***\n", "* * *\n", "- - x\n",
		"```\n", "~~~\n", "<div>\n", "</div>\n", "<!--\n", "-->\n", "a <!-- ", " -->", "<?", "?>", "<!A", ">", "<![CDATA[", "]]>", "<b>x</b>\n", "<pre>\n", "</pre>\n",
		"[a]: b\n", "[a]\n", "[A ]", "[a][", "[c\nd]", "[C D]: e\n", "[\\]]", "[\\]]: f\n", "\\", "`", "![", "]", "[^n]: f\n", "[^n]\n", "- [ ] t\n", "-\n", "1.\n", "text\n"}
	for range 1500 {
		var b strings.Builder
		for range 1 + r.IntN(14) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		if _, end := frontMatter(b.String()); end == 0 {
			compare(b.String())
		}
	}
}

func TestStop(t *testing.T) {
	src := strings.Repeat("a\n\n", 100)
	for _, left := range []int{0, 1, 2, 50} {
		if d, err := Parse(&ending{t.Context(), left}, src); !errors.Is(err, context.Canceled) || d != nil {
			t.Errorf("ended after %d: %v, %v", left, d, err)
		}
	}
}

// TestUnderlinedTable has a line that the parser takes for the underline of
// the text above the table.
func TestUnderlinedTable(t *testing.T) {
	d := file(t, "text\n|a|b|\n|-|-|\n|1|2|\n---\n")
	if got := shown(d, 20, true); got != "## text\na │ b\n──┼──\n1 │ 2\n" || len(d.Blocks) != 2 || d.Blocks[1].First != 2 {
		t.Errorf("got %d blocks:\n%s", len(d.Blocks), got)
	}
}

// TestDefinitionsBefore has text that goes on after link definitions.
func TestDefinitionsBefore(t *testing.T) {
	for src, want := range map[string][]int{
		"x\n\n[a]: b\ntext\nmore\n": {1, 1, 3, 5},
		"[a]: b\n[c]: d\ntext\n":    {1, 3},
		"[a]: b\ntext\n---\n":       {1, 3},
		"[a]: b\n|c|\n|-|\n":        {1, 3},
		"[a]: b\n\ntext\n":          {1, 1, 3, 3},
		"[a]: b\n# text\n":          {1, 1, 2, 2},
	} {
		var got []int
		for _, b := range file(t, src).Blocks {
			got = append(got, b.First, b.Last)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: blocks of lines %v, want %v", src, got, want)
		}
	}
}

// TestHidden is about HTML that hides text over several blocks.
func TestHidden(t *testing.T) {
	for _, c := range []struct {
		src, want string
	}{
		{"<!-- a\n\n# b\n\nc -->\n", ""},
		{"<!-- a\n\n# never closed\n", ""},
		{"<style>\na {}\n\nb {}\n</style>\n", ""},
		{"<script>\na\n\n<b>\n</script>\n", ""},
		{"[a]: b\n\n[c]: d\n", ""},
		{"\n\n", ""},
		{"", ""},
		{"<!-- a -->\n\nb\n", "b\n"},
		{"a <!-- b --> c\n", "a c\n"},
		{"<div hidden>\n\na\n\n</div>\n", "a\n"},
		{"&nbsp;\n", "\u00a0\n"},
		{"<p>a <b <i>c</i></p>\n", "a <b c\n"},
		// What only looks like a comment ends at the first ">".
		{"<div>\n<?x>\na\n</div>\n", "a\n"},
		{"<div>\n<!x>a\n</div>\n", "a\n"},
		{"<div>\n<![CDATA[ a > b\nc\n</div>\n", "b c\n"},
		{"<? a > b ?>\n", "b ?>\n"},
		{"a <? b > c ?> d\n", "a c ?> d\n"},
		{"a <![CDATA[ b > c ]]> d\n", "a c ]]> d\n"},
		{"<div><!-- a > b --!> c <!--> d <!---> e</div>\n", "c d e\n"},
		{"<!-- a > b\n-- >\n--> c\n", "c\n"},
	} {
		d := file(t, c.src)
		if got := shown(d, 40, true); got != c.want {
			t.Errorf("%q shows %q, want %q", c.src, got, c.want)
		}
		if d.Empty() != (c.want == "") {
			t.Errorf("%q: Empty is %v", c.src, d.Empty())
		}
	}
}

func TestTextOfOthers(t *testing.T) {
	for src, want := range map[string]string{
		"a\x1b[31mb":                        "a␛[31mb",
		"a&#x1b;[31mb":                      "a␛[31mb",
		"a&#x202e;b\u202ec":                 "a<U+202E>b<U+202E>c",
		"`a\x07b`":                          "a␇b",
		"```\na\x1bb\r\n```":                "  a␛b",
		"[a\x1b](b\x1bc)":                   "",
		"[a](<b\u202ec>)":                   "a (b<U+202E>c)",
		"<div title='\x1b'>a\x1b":           "a␛",
		"<a href='x&#x1b;y'>a</a>":          "a (x␛y)",
		"![a\x07](b)":                       "image a␇ (b)",
		"|a\x07|\n|-|":                      "a␇",
		"a\u200bb":                          "a<U+200B>b",
		"👩\u200d💻":                          "👩\u200d💻",
		"[^\x1b]: a":                        "[^␛]: a",
		"https://a.b/\u202e":                "",
		"[https://good.com](https://e.vil)": "https://good.com (https://e.vil)",
		"[https://a.b](https://a.b)":        "https://a.b",
		"<https://a.b> and www.a.b":         "https://a.b and www.a.b",
		"[top](#top)":                       "top",
		"[](b)":                             "(b)",
	} {
		got := shown(file(t, src), 80, true)
		if want == "" {
			want = got
		}
		if first, _, _ := strings.Cut(got, "\n"); first != want && got != want {
			t.Errorf("%q shows %q, want %q", src, got, want)
		}
		if i := strings.IndexFunc(got, func(r rune) bool { return r < ' ' && r != '\n' || r == '\u202e' || r == 0x7f }); i >= 0 {
			t.Errorf("%q shows a control character: %q", src, got)
		}
	}
}

func TestWrap(t *testing.T) {
	for _, c := range []struct {
		name, src string
		width     int
		want      []string // each with how it is glued before it
	}{
		{"words", "one two three four", 9, []string{"\\one two", " three", " four"}},
		{"a long word", "a abcdefghij b", 4, []string{"\\a", " abcd", "-efgh", "-ij b"}},
		{"a word as long as the row", "abcd efgh", 4, []string{"\\abcd", " efgh"}},
		{"wide", "日本語の文章です", 7, []string{"\\日本語", "-の文章", "-です"}},
		{"closing marks", "日本語。日本（語）", 6, []string{"\\日本", "-語。日", "-本", "-（語）"}},
		{"both", "日本語 and 日本", 8, []string{"\\日本語", " and 日本"}},
		{"emoji", "👩\u200d💻👩\u200d💻", 3, []string{"\\👩\u200d💻", "-👩\u200d💻"}},
		{"accents", "ae\u0301e\u0301", 2, []string{"\\ae\u0301", "-e\u0301"}},
		{"too narrow", "a日b", 1, []string{"\\a", "-…", "-b"}},
		{"hard breaks", "a  \nb\\\nc", 9, []string{"\\a", "\\b", "\\c"}},
		{"lines of wide text", "日本\n語 a\nb", 20, []string{"\\日本語 a b"}},
		{"an accent after bold", "**ab**\u0301c", 2, []string{"\\ab\u0301", "-c"}},
		{"spaces in code", "`a  b`", 9, []string{"\\a  b"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := file(t, c.src)
			var got []string
			for _, r := range d.Blocks[0].Rows(c.width, true, draw.Pen{Widths: 1}) {
				got = append(got, []string{"\\", " ", "-"}[r.Glue]+plain(r))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestCodeRows checks that the rows of code tell where they are in it, so that
// the syntax found in the text can be drawn on them.
func TestCodeRows(t *testing.T) {
	d := file(t, "- a\n\n  ```go title=x\n  func f() {\n  \tabcdefgh\n  }\n  ```\n\n  ~~~\n  x\n  ~~~\n")
	k := &d.Blocks[0]
	want := []Code{{"go", "func f() {\n\tabcdefgh\n}"}, {"", "x"}}
	if !slices.Equal(k.Code, want) {
		t.Fatalf("got %q, want %q", k.Code, want)
	}
	rows := 0
	for _, r := range k.Rows(14, true, draw.Pen{}) {
		if r.Code == nil {
			continue
		}
		rows++
		line := text.Code(strings.Split(k.Code[r.Code.Index].Text, "\n")[r.Code.Line-1]).String()
		run := r.Runs[len(r.Runs)-1]
		if len(r.Runs) != r.Lead+1 || run.Kind != CodeText || !strings.HasPrefix(line[r.Code.From:], run.Text.String()) {
			t.Errorf("%+v is %q, in %q", *r.Code, plain(r), line)
		}
	}
	if rows != 5 {
		t.Errorf("%d rows of code, want 5", rows)
	}
}

func TestFrontMatter(t *testing.T) {
	for _, c := range []struct {
		src, lang string
		last      int
	}{
		{"---\na: b\n\nc: d\n---\n# T\n", "yaml", 5},
		{"---\r\na: b\r\n---\r\n# T\r\n", "yaml", 3},
		{"\ufeff---\na: b\n...\n# T\n", "yaml", 3},
		{"+++\na = 1\n+++\n# T\n", "toml", 3},
		{"---\n# a note\na: b\n---\n", "yaml", 4},
		// Rules, and a text between them.
		{"---\n\ntext\n\n---\n", "", 0},
		{"---\nsome text: more\n---\n", "", 0},
		{"---\na: b\n", "", 0},
		{"# T\n---\na: b\n---\n", "", 0},
	} {
		d := file(t, c.src)
		lang, last := "", 0
		if len(d.Blocks[0].Code) > 0 {
			lang, last = d.Blocks[0].Code[0].Lang, d.Blocks[0].Last
		}
		if lang != c.lang || last != c.last {
			t.Errorf("%q: %q to line %d, want %q to %d", c.src, lang, last, c.lang, c.last)
		}
	}
}

func TestFolds(t *testing.T) {
	const src = "Look:\n\n<details><summary>The  logs</summary>\n\nA hidden line.\n\n<details><summary>Inner</summary>\n\nDeep.\n\n</details>\n\n" +
		"After inner.\n\n</details>\n\nThe end.\n"
	d := message(t, src)
	if got, want := shown(d, 40, false), "Look:\n▸ The logs\nThe end.\n"; got != want {
		t.Errorf("closed: %q, want %q", got, want)
	}
	if got, want := shown(d, 40, true), "Look:\n▾ The logs\nA hidden line.\n▾ Inner\nDeep.\nAfter inner.\nThe end.\n"; got != want {
		t.Errorf("open: %q, want %q", got, want)
	}
	if got, want := d.Source(false).String(), "Look:\n\n\n\nThe end.\n"; got != want {
		t.Errorf("the source while closed: %q, want %q", got, want)
	}
	if got := d.Source(true).String(); got != src {
		t.Errorf("the source while open: %q", got)
	}
	if !d.Folds() || message(t, "a").Folds() {
		t.Error("Folds does not tell whether there is something to fold")
	}
	// What is reviewed is never folded.
	if got := shown(file(t, src), 40, false); !strings.Contains(got, "A hidden line.") || strings.Contains(got, "▸") {
		t.Errorf("a file: %q", got)
	}

	for _, c := range []struct{ name, src, want string }{
		{"in one block", "<details>\n<summary>S</summary>\nhidden\n</details>after", "▸ S\nafter\n"},
		{"without a summary", "<details>\nhidden\n</details>", "▸ Details\n"},
		{"with a summary of several paragraphs", "<details><summary><p>A</p><p>B</p><h3>C</h3>D</summary>\nhidden\n</details>", "▸ A\n  B\n  C\n  D\n"},
		{"never closed", "<details><summary>S</summary>\n\nseen", "S\nseen\n"},
		{"closed in a paragraph", "<details><summary>S</summary>\n\nhidden</details>\n\nafter", "▸ S\nafter\n"},
		{"closed once too often", "</details>\n\nseen\n\n</details>", "seen\n"},
		{"in code", "```\n<details>\n```\n\nseen\n\n</details>", "  <details>\nseen\n"},
		{"in an item", "- a\n\n  <details><summary>S</summary>\n\n  hidden\n\n  </details>\n- b", "• a\n  \n  ▸ S\n• b\n"},
		{"in upper case", "<DETAILS><SUMMARY>S</SUMMARY>\n\nhidden\n\n</DETAILS>", "▸ S\n"},
	} {
		if got := shown(message(t, c.src), 40, false); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}

	// A block that is all folded has nothing to draw, not even its Gap.
	for i := range d.Blocks {
		k := &d.Blocks[i]
		if rows := k.Rows(40, false, draw.Pen{}); k.Empty(false) != (len(rows) == 0) {
			t.Errorf("block %d: %d rows, and Empty is %v", i, len(rows), k.Empty(false))
		}
	}
	if !d.Blocks[2].Empty(false) || d.Blocks[2].Empty(true) {
		t.Error("a folded block does not tell that it is")
	}

	many := message(t, strings.Repeat("<details><summary>S</summary>\n\nhidden\n\n</details>\n\n", maxFolds+3))
	got := shown(many, 40, false)
	if n := strings.Count(got, "▸ S"); n != maxFolds {
		t.Errorf("%d folded, want %d", n, maxFolds)
	}
	if n := strings.Count(got, "hidden"); n != 3 {
		t.Errorf("%d of those over the limit are shown, want 3", n)
	}
}

// TestSource checks that a quote has nothing that the reader did not see.
func TestSource(t *testing.T) {
	const fold = "<details><summary>S</summary>\n\n"
	for _, c := range []struct {
		name, src string
		open      bool
		want      string
	}{
		{"a fold that ends in a paragraph", fold + "a</details> b\nc\n\nd", false, "\n\nd"},
		{"the same open", fold + "a</details> b\nc\n\nd", true, fold + "a</details> b\nc\n\nd"},
		{"one that ends in a heading", fold + "a</details> b\n---\n\nd", false, "\n\nd"},
		{"one that ends in a table", fold + "|a|\n|-|\n|b</details>|\n|c|\n\nd", false, "\n\nd"},
		{"one that ends in a quote", fold + "> a</details> b\n> c\n\nd", false, "\n\nd"},
		{"comments", "a <!-- b --> c\n\n<!--\n\nd\n\n-->\n\ne", true, "a  c\n\n\n\ne"},
		{"a script", "<p>a<script>b</script></p>", true, "<p>a<script></script></p>"},
		{"titles", "[a](b 'c') ![d](e \"f\")", true, "[a](b '') ![d](e \"\")"},
		{"attributes", "<p id=a>b <a href='c' title='d'>e</a></p>", true, "<p >b <a href='c' >e</a></p>"},
		{"a cell too many", "|a|\n|-|\n|b|c|", true, "|a|\n|-|\n|b|"},
		{"what follows a language", "```go a\nb\n```", true, "```go\nb\n```"},
		{"addresses that are left out", "[a](#b)", true, "[a](#b)"},
		{"definitions", "[a]\n\n[a]: b 'c'\n[d]: e", true, "[a]\n\n[a]: b ''\n"},
		{"one that only a fold uses", fold + "[a]\n\n</details>\n\n[a]: b", false, "\n\n"},
		{"the same open", fold + "[a]\n\n</details>\n\n[a]: b", true, fold + "[a]\n\n</details>\n\n[a]: b"},
	} {
		if got := message(t, c.src).Source(c.open).String(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestMessage(t *testing.T) {
	// Settings are at the top of files only.
	if got := shown(message(t, "---\na: b\n---\n"), 5, true); got != "─────\n## a:\nb\n" {
		t.Errorf("a rule and a heading: %q", got)
	}
	// The forges keep the lines of a message.
	if got, want := shown(message(t, "a\nb"), 40, true), "a\nb\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := shown(file(t, "a\nb"), 40, true), "a b\n"; got != want {
		t.Errorf("a file: got %q, want %q", got, want)
	}
	long := message(t, strings.Repeat("a line\n", 3000))
	if !long.Cut || !strings.HasSuffix(long.Source(true).String(), "a line") || len(long.Source(true).String()) > maxMessage {
		t.Errorf("cut %v to %d bytes", long.Cut, len(long.Source(true).String()))
	}
	wide := message(t, strings.Repeat("日", 3000)+strings.Repeat("語", 3000))
	if s := wide.Source(true).String(); !wide.Cut || strings.Contains(s, "\ufffd") || !strings.HasSuffix(s, "語") {
		t.Error("a message of one line is not cut between characters")
	}
	if message(t, strings.Repeat("a", maxMessage)).Cut {
		t.Error("a message at the limit is cut")
	}
}

func TestCodeLine(t *testing.T) {
	c := Code{Text: "a\n\nb"}
	for n, want := range map[int]string{1: "a", 2: "", 3: "b", 4: "", 0: "a"} {
		if got := c.Line(n); got != want {
			t.Errorf("line %d is %q, want %q", n, got, want)
		}
	}
}
