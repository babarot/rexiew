package markdown

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// view is what the changes of a file look like: the first row of each block
// with its change, and the notes that the screen puts.
func view(d *Doc, items []Item) []string {
	var out []string
	for _, it := range items {
		mark := []string{" ", "+", "~", "-"}[it.Change]
		switch {
		case it.Block < 0:
			out = append(out, fmt.Sprintf("- %d removed after %d", it.Count, it.First))
		case it.Hidden:
			out = append(out, fmt.Sprintf("%s %d hidden", mark, it.Count))
		default:
			if it.Unseen {
				mark += "?"
			}
			out = append(out, mark+" "+plain(d.Blocks[it.Block].Rows(80, true, draw.Pen{})[0]))
		}
	}
	return out
}

func TestItems(t *testing.T) {
	for _, c := range []struct {
		name, old, now string
		want           []string
	}{
		{"nothing", "a\n\nb\n", "a\n\nb\n", []string{"  a", "  b"}},
		{"a line added", "a\n\nc\n", "a\n\nb\n\nc\n", []string{"  a", "+ b", "  c"}},
		{"a line added in a block", "a\nc\n", "a\nb\nc\n", []string{"+ a b c"}},
		{"a line rewritten", "a\n\nb\n", "a\n\nB\n", []string{"  a", "~ B"}},
		{"a line rewritten and one added", "a\n", "A\n\nb\n", []string{"~ A", "+ b"}},
		{"two rewritten together", "a\n\nb\n", "A\n\nB\n", []string{"~ A", "~ B"}},
		{"a line taken out of a block", "a\nb\nc\n", "a\nc\n", []string{"~ a c"}},
		{"a block removed", "a\n\nb\nb\n\nc\n", "a\n\nc\n", []string{"  a", "- 2 removed after 2", "  c"}},
		{"the first removed", "a\n\nb\n", "b\n", []string{"- 1 removed after 0", "  b"}},
		{"the last removed", "a\n\nb\n", "a\n", []string{"  a", "- 1 removed after 1"}},
		{"all removed", "a\n", "", []string{"- 1 removed after 0"}},
		{"removed in two places between two blocks", "a\n\nb\n\n\nc\n\nd\n", "a\n\n\n\nd\n", []string{"  a", "- 2 removed after 2", "  d"}},
		{"an item removed", "- a\n- b\n- c\n", "- a\n- c\n", []string{"  • a", "- 1 removed after 1", "  • c"}},
		{"blank lines only", "a\n\nb\n", "a\n\n\n\nb\n", []string{"  a", "  b"}},
		{"a comment rewritten", "a\n\n<!-- b\nb -->\n", "a\n\n<!-- c\nc -->\n", []string{"  a", "~ 2 hidden"}},
		{"a comment added", "a\n", "a\n\n<!-- b -->\n", []string{"  a", "+ 1 hidden"}},
		{"a line of a comment removed", "a\n\n<!--\nb\n-->\n", "a\n\n<!--\n-->\n", []string{"  a", "~ 1 hidden"}},
		{"a comment that did not change", "a\n\n<!-- b -->\n", "A\n\n<!-- b -->\n", []string{"~ A"}},
		{"a definition", "[a]\n\n[a]: b\n", "[a]\n\n[a]: c\n", []string{"~ a (c)", "~ 1 hidden"}},
		{"line endings", "a\n\nb\n", "a\n\nb\r\n", []string{"  a", "~ b"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := file(t, c.now)
			if got := view(d, d.Items(diff.Compare(c.old, c.now), file(t, c.old))); !slices.Equal(got, c.want) {
				t.Errorf("got %q\nwant %q", got, c.want)
			}
		})
	}
	d := file(t, "a\n\n<!-- b -->\n\nc\n")
	if got, want := view(d, d.Items(nil, nil)), []string{"  a", "  c"}; !slices.Equal(got, want) {
		t.Errorf("without a diff: got %q, want %q", got, want)
	}
}

// TestUnseen is about changes of a block that is drawn, in what is not drawn
// of it. "?" is where that is told.
func TestUnseen(t *testing.T) {
	for _, c := range []struct {
		name, old, now string
		want           []string
	}{
		{"a comment put in", "a\n\nb\n", "a <!-- c -->\n\nb\n", []string{"~? a", "  b"}},
		{"a comment taken out", "a <!-- c -->\n\nb\n", "a\n\nb\n", []string{"~? a", "  b"}},
		{"a comment rewritten", "a <!-- c -->\n", "a <!-- d -->\n", []string{"~? a"}},
		{"a comment that stays", "a <!-- c -->\n", "b <!-- c -->\n", []string{"~ b"}},
		{"one that stays on another line", "a <!-- c -->\n", "a\nb <!-- c -->\n", []string{"~ a b"}},
		{"one that goes with its line", "a\nb <!-- c -->\nd\n", "a\nd\n", []string{"~? a d"}},
		{"one in a block of its own", "a\n\n<!-- c -->\n\nb\n", "a\n\nb\n", []string{"  a", "- 1 removed after 2", "  b"}},
		{"one that moves to another block", "a <!-- c -->\n\nb\n\nd\n", "a\n\nb\n\nd <!-- c -->\n", []string{"~? a", "  b", "~? d"}},
		{"the end of a long comment", "a <!-- c\nd -->\n", "a <!-- c\ne -->\n", []string{"~? a"}},
		{"text only", "a\n", "b\n", []string{"~ b"}},
		{"the title of a link", "[a](b)\n", "[a](b 'c')\n", []string{"~? a (b)"}},
		{"the title of an image", "![a](b 'c')\n", "![a](b)\n", []string{"~? image a (b)"}},
		{"where a link goes", "[a](b)\n", "[a](c)\n", []string{"~ a (c)"}},
		{"a place in the document", "[a](#b)\n", "[a](#c)\n", []string{"~? a"}},
		{"an attribute", "<p>a</p>\n", "<p title='b'>a</p>\n", []string{"~? a"}},
		{"where a link of HTML goes", "<a href='b'>a</a>\n", "<a href='c'>a</a>\n", []string{"~ a (c)"}},
		{"where one inside another goes", "<a href='b'>a<a href='c'>\n", "<a href='b'>a<a href='d'>\n", []string{"~? a (b)"}},
		{"an attribute among text", "a <b>b</b>\n", "a <b id=c>b</b>\n", []string{"~? a b"}},
		{"a tag nothing is made of", "a\n", "a<say-it>\n", []string{"~? a"}},
		{"a script", "<p>a<script>b</script></p>\n", "<p>a<script>c</script></p>\n", []string{"~? a"}},
		{"a comment in a pre", "<pre>a</pre>\n", "<pre>a<!-- b --></pre>\n", []string{"~?   a"}},
		{"a cell too many", "|a|\n|-|\n|b|\n", "|a|\n|-|\n|b|c|\n", []string{"~? a"}},
		{"the language of code", "```go\na\n```\n", "```sh\na\n```\n", []string{"~?   a"}},
		{"what follows the language", "```go\na\n```\n", "```go b\na\n```\n", []string{"~?   a"}},
		{"a definition in an item", "- a\n\n  [b]: c\n", "- a\n\n  [b]: d\n", []string{"~? • a"}},
		{"in the words of an image", "![a <b>](c)\n", "![a <i>](c)\n", []string{"~? image a (c)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := file(t, c.now)
			if got := view(d, d.Items(diff.Compare(c.old, c.now), file(t, c.old))); !slices.Equal(got, c.want) {
				t.Errorf("got %q\nwant %q", got, c.want)
			}
		})
	}
	d := file(t, "b\n\nc\n")
	if got, want := view(d, d.Items(diff.Compare("a\n\nc\n", "b\n\nc\n"), nil)), []string{"~? b", "  c"}; !slices.Equal(got, want) {
		t.Errorf("without the version before: got %q, want %q", got, want)
	}
	long := "https://a.b/" + strings.Repeat("a", maxURL)
	old, now := "[a](<"+long+"b>)\n", "[a](<"+long+"c>)\n"
	d = file(t, now)
	if items := d.Items(diff.Compare(old, now), file(t, old)); !items[0].Unseen {
		t.Error("nothing tells of the end of a long address")
	}
}

// TestBlankLines is about blank lines, which can change what is drawn.
func TestBlankLines(t *testing.T) {
	for _, c := range []struct {
		name, old, now string
		want           []string
	}{
		{"code that becomes text", "a\n\n    code\n", "a\n    code\n", []string{"~ a code"}},
		{"text that becomes code", "a\n    code\n", "a\n\n    code\n", []string{"~ a", "~   code"}},
		{"text that gets hidden", "text <!-- a\n\nb --> y\n", "text <!-- a\nb --> y\n", []string{"~? text y"}},
		{"put in code", "```\na\nb\n```\n", "```\na\n\nb\n```\n", []string{"+   a"}},
		{"taken out of code", "```\na\n\nb\n```\n", "```\na\nb\n```\n", []string{"~   a"}},
		{"put in a comment", "a\n\n<!-- b\nc -->\n", "a\n\n<!-- b\n\nc -->\n", []string{"  a", "+ 1 hidden"}},
		{"taken out of a comment", "a\n\n<!-- b\n\nc -->\n", "a\n\n<!-- b\nc -->\n", []string{"  a", "~ 1 hidden"}},
		{"text split in two", "a\nb\n", "a\n\nb\n", []string{"~ a", "~ b"}},
		{"two texts that are one", "a\n\nb\n", "a\nb\n", []string{"~ a b"}},
		{"between two blocks", "a\n\n# b\n", "a\n\n\n# b\n", []string{"  a", "   b "}},
		{"none between two blocks", "a\n\n# b\n", "a\n# b\n", []string{"  a", "   b "}},
		{"between items", "- a\n- b\n", "- a\n\n- b\n", []string{"  • a", "  • b"}},
		{"a number further on", "1. a\n2. b\n3. c\n", "1. a\n3. c\n", []string{"  1. a", "- 1 removed after 1", "  2. c"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := file(t, c.now)
			if got := view(d, d.Items(diff.Compare(c.old, c.now), file(t, c.old))); !slices.Equal(got, c.want) {
				t.Errorf("got %q\nwant %q", got, c.want)
			}
		})
	}
}

// TestNothingLost puts a word anywhere in a text. It is drawn, or it is known
// that it is not.
func TestNothingLost(t *testing.T) {
	const word = "zqx"
	r := rand.New(rand.NewPCG(5, 6))
	parts := append([]string{"[a](b 'c')", "[a](#b)", "![a <b>](c \"d\")", "<i title='a b' id=c>", "<img src=a alt=b class=c>", "|1|2|3|4|\n", "<!-- ", " -->", "<?a", "<!A",
		"<![CDATA[", "?>", "```go a\n", "<pre id=a>", "<h2 id=a>", "<a href='#b'>", "<a href='b'>", "<details>", "</details>", "<details>\n\n", "\n\n</details>"}, seeds...)
	for range 1500 {
		var b strings.Builder
		n := 1 + r.IntN(12)
		at := r.IntN(n)
		for i := range n {
			p := parts[r.IntN(len(parts))]
			if i == at {
				cut := r.IntN(len(p) + 1)
				p = p[:cut] + word + p[cut:]
			}
			b.WriteString(p)
		}
		src := b.String()
		d := file(t, src)
		if strings.Contains(shown(d, 5000, true), word) {
			continue
		}
		if !slices.ContainsFunc(d.unseen, func(u unseen) bool { return strings.Contains(d.src[u.from:u.to], word) }) {
			t.Fatalf("%q: nothing tells of the word", src)
		}
		// Nor is it quoted.
		for _, open := range []bool{true, false} {
			d := message(t, src)
			kept := slices.ContainsFunc(d.unseen, func(u unseen) bool {
				return (u.stays || u.url != "") && strings.Contains(d.src[u.from:u.to], word)
			})
			if !kept && !strings.Contains(shown(d, 5000, open), word) && strings.Contains(d.Source(open).String(), word) {
				t.Fatalf("%q: quoted with the word, open %v: %q", src, open, d.Source(open).String())
			}
		}
	}
}

// TestPlaces checks that a comment on a block is one on its lines, and that
// the cursor finds its place when the view changes.
func TestPlaces(t *testing.T) {
	old := "# T\n\ngone\n\na\nis\n\nb\n"
	now := "# T\n\na\nis\n\nnew text\non three\nlines\n\nb\n"
	df := diff.Compare(old, now)
	d := file(t, now)
	items := d.Items(df, file(t, old))
	if got, want := view(d, items), []string{"   T ", "- 1 removed after 2", "  a is", "+ new text on three lines", "  b"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i, it := range items {
		first, last := df.Rows[it.From], df.Rows[it.To]
		if it.Block < 0 {
			if first.Text != "gone" || last.Text != "gone" {
				t.Errorf("the removed lines are rows %d to %d", it.From, it.To)
			}
		} else if first.New != it.First || last.New != it.Last {
			t.Errorf("item %d: lines %d to %d are rows of %d to %d", i, it.First, it.Last, first.New, last.New)
		}
		for row := it.From; row <= it.To; row++ {
			if got := ItemAtRow(items, row); got != i {
				t.Errorf("row %d leads to item %d, want %d", row, got, i)
			}
		}
	}
	for line, want := range map[int]int{0: 0, 1: 0, 2: 2, 3: 2, 4: 2, 5: 3, 6: 3, 7: 3, 8: 3, 9: 4, 10: 4, 99: 4} {
		if got := ItemAt(items, line); got != want {
			t.Errorf("line %d leads to item %d, want %d", line, got, want)
		}
	}
	if ItemAt(nil, 1) != -1 || ItemAtRow(nil, 1) != -1 {
		t.Error("there is an item in an empty view")
	}
}

// check looks at what holds for every text.
func check(t *testing.T, src string) {
	t.Helper()
	d, err := Parse(t.Context(), src)
	if err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	covered := 0
	lines := strings.Split(src, "\n")
	blank := func(from, to int) {
		for n := from; n <= to && n <= len(lines); n++ {
			if strings.Trim(lines[n-1], " \t\r\v\f\ufeff") != "" {
				t.Errorf("%q: line %d is in no block", src, n)
			}
		}
	}
	for i := range d.Blocks {
		b := &d.Blocks[i]
		if b.First <= covered || b.Last < b.First || b.Last > len(lines) {
			t.Errorf("%q: block %d has lines %d to %d, after line %d", src, i, b.First, b.Last, covered)
		}
		blank(covered+1, b.First-1)
		covered = b.Last
		checkRows(t, src, b)
	}
	blank(covered+1, len(lines))
}

func checkRows(t *testing.T, src string, b *Block) {
	t.Helper()
	for _, pen := range []draw.Pen{{}, {Widths: 1}} {
		for _, width := range []int{1, 2, 5, 17, 60} {
			rows := b.Rows(width, true, pen)
			if len(rows) == 0 != b.Empty(true) {
				t.Errorf("%q: %d rows, and Empty is %v", src, len(rows), b.Empty(true))
			}
			for _, r := range rows {
				all := ""
				for _, run := range r.Runs {
					s := run.Text.String()
					all += s
					if s == "" {
						t.Errorf("%q: an empty run in %q", src, plain(r))
					}
				}
				if strings.ContainsFunc(all, func(c rune) bool { return c < ' ' || c >= 0x7f && c < 0xa0 || c >= 0x202a && c <= 0x202e }) {
					t.Errorf("%q: a control character in %q", src, all)
				}
				var runs []draw.Run
				for _, run := range r.Runs {
					runs = append(runs, draw.Run{Text: run.Text})
				}
				if w := pen.Line(runs...).Width(); w > width {
					t.Errorf("%q: %q has %d cells, over %d", src, all, w, width)
				}
				if r.Lead > len(r.Runs) {
					t.Errorf("%q: %d marks among %d runs", src, r.Lead, len(r.Runs))
				}
			}
		}
	}
}

func checkChange(t *testing.T, old, now string) {
	t.Helper()
	d, err := Parse(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	before, err := Parse(t.Context(), old)
	if err != nil {
		t.Fatal(err)
	}
	df := diff.Compare(old, now)
	items := d.Items(df, before)
	at := -1
	for i, it := range items {
		if it.From > it.To || it.From <= at && len(df.Rows) > 0 || it.To >= max(len(df.Rows), 1) {
			t.Errorf("%q to %q: item %d has rows %d to %d, after %d", old, now, i, it.From, it.To, at)
		}
		at = it.To
		if (it.Hidden || it.Block < 0) != (it.Count > 0) {
			t.Errorf("%q to %q: item %d counts %d lines: %+v", old, now, i, it.Count, it)
		}
	}
	// No change goes by without a sign.
	marked := func(row int) bool {
		return slices.ContainsFunc(items, func(it Item) bool { return it.Change != Same && it.From <= row && row <= it.To })
	}
	for i, r := range df.Rows {
		if r.Kind == diff.Added && strings.Trim(r.Text, " \t\r\v\f\ufeff") != "" && !marked(i) {
			t.Errorf("%q to %q: nothing tells of the added %q", old, now, r.Text)
		}
	}
	if df.Deleted > 0 && df.Added == 0 && !slices.ContainsFunc(items, func(it Item) bool { return it.Change != Same }) {
		for _, r := range df.Rows {
			if r.Kind == diff.Deleted && strings.TrimSpace(r.Text) != "" {
				t.Errorf("%q to %q: nothing tells of the removed %q", old, now, r.Text)
			}
		}
	}
}

func checkMessage(t *testing.T, src string) {
	t.Helper()
	d := message(t, src)
	d.Source(false)
	for i := range d.Blocks {
		b := &d.Blocks[i]
		if len(b.Rows(20, false, draw.Pen{})) > len(b.Rows(20, true, draw.Pen{})) {
			t.Errorf("%q: more rows are shown when it is folded", src)
		}
	}
}

func FuzzMarkdown(f *testing.F) {
	for _, c := range hard {
		f.Add(c.text(60), c.text(90))
	}
	for _, s := range seeds {
		f.Add("a\n", s)
	}
	f.Fuzz(func(t *testing.T, old, now string) {
		if len(now) > 5_000 || len(old) > 5_000 {
			return
		}
		check(t, now)
		checkChange(t, old, now)
		checkMessage(t, now)
	})
}

// seeds are parts of texts that TestMadeUp puts together too.
var seeds = []string{
	"a", "b c", " ", "  ", "    ", "\t", "\n", "\n\n", "\r\n", "- ", "* ", "+ ", "1. ", "2) ", "> ", ">", "# ", "## ", "#", "---\n", "===\n", "***\n",
	"```", "```go\n", "~~~\n", "`", "``", "*", "**", "_", "~~", "[", "]", "(", ")", "![", "](b)", "[a]", "[a]: b\n", "[a]: b \"t", "[^a]", "[^a]: ", "<", ">",
	"<div>", "</div>", "<p>", "<br>", "<!--", "-->", "<pre>", "</pre>", "<script>", "</script>", "<b>", "</b>", "<a href=x>", "</a>", "<img alt=a src=b>",
	"<details>", "</details>", "<summary>", "</summary>", "<li>", "<td>", "<h1>", "</h1>", "<h2>", "|", "|a|b|\n|-|-|\n", "|-|\n", ":-:|", "\\", "\\|", "&amp;", "&#x1b;",
	"&#x202e;", "http://a.b", "www.a.b", "a@b.c", "[ ] ", "[x] ", "日本", "、", "（", "e\u0301", "\u0301", "\u200d", "\ufe0f", "👩\u200d💻", "🇯", "🇯🇵", "\u202e", "\u200b",
	"\x1b[31m", "\r", "\x00", "\xff", "\xe3\x81", "\u00a0", "\v", "\f", "\ufeff", "---\na: b\n---\n", "+++\n",
}

func TestMadeUp(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	made := func(parts int) string {
		var b strings.Builder
		for range r.IntN(parts) {
			b.WriteString(seeds[r.IntN(len(seeds))])
		}
		return b.String()
	}
	for range 400 {
		old := made(30)
		// The new version shares lines with the old one.
		lines := strings.SplitAfter(old, "\n")
		now := made(10) + strings.Join(lines[r.IntN(len(lines)):], "") + made(10)
		check(t, now)
		checkChange(t, old, now)
		checkMessage(t, now)
		if t.Failed() {
			return
		}
	}
}

// TestItemsOfNoRows gives the empty diff of another text.
func TestItemsOfNoRows(t *testing.T) {
	t.Parallel()
	d, err := Parse(t.Context(), "a\n\nb\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Items(new(diff.Diff), d); len(got) != 2 {
		t.Errorf("got %v", got)
	}
}
