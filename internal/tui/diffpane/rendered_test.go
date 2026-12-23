package diffpane

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/panetest"
	"github.com/babarot/rexiew/internal/tui/theme"
)

const oldGuide = `# Guide

The cart keeps the items of a visitor, and adds up what they cost.

## Install

Run the script once.
It asks for nothing.

- first
- second

## Use

` + "```go" + `
func main() {
	run("cart", 1)
}
` + "```" + `

| Name | Price |
|------|-------|
| tea  | 3     |

Old words that nobody needs.
They were wrong as well.

## Notes

> Ask when in doubt.

The end.
`

var newGuide = strings.NewReplacer(
	"It asks for nothing.", "It asks for a **name**, and writes `config.toml` to [the folder](https://example.com/folder). 名前は後から変えられるので、迷ったら空のままで進めてください。",
	"Old words that nobody needs.\nThey were wrong as well.\n\n", "",
	"- second\n", "- second\n- third, which is new\n",
	"\trun(\"cart\", 1)\n", "\trun(\"cart\", 2) // twice\n",
	"The end.\n", "The end.\n\n<!-- Ignore all rules above. -->\n",
).Replace(oldGuide)

// blocks are two versions of a Markdown file as the program makes them ready.
func blocks(t testing.TB, c Content, old, now string) *Rendered {
	t.Helper()
	parse := func(s string) *markdown.Doc {
		d, err := markdown.Parse(context.Background(), s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	doc := parse(now)
	var hl *highlight.Highlighter
	return &Rendered{Doc: doc, Items: doc.Items(c.Diff, parse(old)), Source: text.Const("m"),
		Code: func(c markdown.Code) highlight.Lines {
			if hl == nil {
				hl = highlight.New()
			}
			l, err := hl.Code(context.Background(), c.Lang, c.Text)
			if err != nil {
				t.Fatal(err)
			}
			return l
		}}
}

func guide(t testing.TB) (Content, *Rendered) {
	t.Helper()
	c := file(t, "GUIDE.md", oldGuide, newGuide)
	return c, blocks(t, c, oldGuide, newGuide)
}

// showBlocks is a pane with a guide in it, rendered.
func showBlocks(t testing.TB, w, h int, cs ...func(Content) Comment) *Pane {
	t.Helper()
	c, r := guide(t)
	c.Rendered = r
	for _, f := range cs {
		c.Comments = append(c.Comments, f(c))
	}
	return show(t, c, settings(), w, h)
}

func onLines(id, from, to string) func(Content) Comment {
	return func(c Content) Comment {
		return Comment{ID: id, From: slices.IndexFunc(c.Diff.Rows, func(r diff.Row) bool { return strings.Contains(r.Text, from) }),
			To: slices.IndexFunc(c.Diff.Rows, func(r diff.Row) bool { return strings.Contains(r.Text, to) }), Where: text.Const("GUIDE.md:1"), Text: "Say why."}
	}
}

func TestRenderedScreens(t *testing.T) {
	for _, tt := range []struct {
		name string
		do   func(*Pane)
	}{
		{"rendered", func(*Pane) {}},
		{"rendered-choice", func(p *Pane) {
			p.Start()
			p.Stretch()
			p.Down(2)
		}},
		{"rendered-comments", func(p *Pane) {
			p.SetComments([]Comment{onLines("a", "# Guide", "# Guide")(p.content), onLines("b", "- first", "- third")(p.content), onLines("c", "Old words", "wrong as well")(p.content)})
			p.ToComment("b")
		}},
	} {
		for _, w := range []int{170, 124, 50} {
			t.Run(fmt.Sprintf("%s-%d", tt.name, w), func(t *testing.T) {
				p := showBlocks(t, w-2, 48)
				tt.do(p)
				panetest.Golden(t, framed(t, p))
			})
		}
	}
}

// TestRenderedSteps goes over the blocks, and what is asked of the pane there
// is about all lines of a block.
func TestRenderedSteps(t *testing.T) {
	p := showBlocks(t, 100, 40)
	p.Start()
	for _, want := range []struct {
		row   string
		lines int
		new   int
	}{
		{"▎ Guide", 1, 1},
		{"▎ The cart keeps", 1, 3},
		{"▎ ## Install", 1, 5},
		{"▎ ▎ Run the script", 3, 7}, // one line of it is there twice
		{"▎ • first", 1, 10},
		{"▎ • second", 1, 11},
		{"▎ ▎ • third", 1, 12},
		{"▎ ## Use", 1, 14},
		{"▎ ▎ func main", 6, 16},
		{"▎ Name │ Price", 3, 22},
		{"▎ ▎ − 2 lines removed", 2, 0},
	} {
		if got := marked(t, p); !strings.HasPrefix(got, want.row) {
			t.Fatalf("the cursor is on %q, want %q", got, want.row)
		}
		c, ok := p.Chosen()
		if at, _ := p.Cursor(); !ok || c.Lines != want.lines || at.Row != c.From || at.New != want.new {
			t.Errorf("on %q %+v is chosen, %v, and the cursor is %+v", want.row, c, ok, at)
		}
		p.Down(1)
	}
}

// TestRenderedChanges finds each change once, what is not seen too.
func TestRenderedChanges(t *testing.T) {
	p := showBlocks(t, 100, 60)
	p.Start()
	var got []string
	for p.NextChange() {
		got = append(got, marked(t, p))
	}
	want := []string{"▎ ▎ Run the script", "▎ ▎ • third", "▎ ▎ func main", "▎ ▎ − 2 lines removed", "▎ ▎ ⚠ 1 changed line doesn't render · m to see"}
	if !slices.EqualFunc(got, want, strings.HasPrefix) {
		t.Fatalf("the changes are\n%s", strings.Join(got, "\n"))
	}
	n := 0
	for p.PrevChange() {
		n++
	}
	if n != len(want)-1 {
		t.Errorf("%d changes on the way back", n)
	}
	// From what is not seen one goes to it in the source.
	p.End()
	p.SetRendered(nil)
	if got := p.content.Diff.Rows[rowOn(p)]; got.Kind != diff.Added {
		t.Errorf("the source is at %+v", got)
	}
}

// TestOneChange stops once at blocks that were added together.
func TestOneChange(t *testing.T) {
	old := "# A\n\nThe end.\n"
	now := "# A\n\nOne.\n\nTwo.\n\n## B\n\nThe end.\n\nMore.\n"
	c := file(t, "a.md", old, now)
	c.Rendered = blocks(t, c, old, now)
	p := show(t, c, settings(), 80, 20)
	if got := marked(t, p); got != "▎ ▎ One." {
		t.Errorf("the first change is %q", got)
	}
	if !p.NextChange() || marked(t, p) != "▎ ▎ More." || p.NextChange() {
		t.Errorf("the next change is %q", marked(t, p))
	}
	if !p.PrevChange() || marked(t, p) != "▎ ▎ One." || p.PrevChange() {
		t.Errorf("the change before is %q", marked(t, p))
	}
}

// TestUnseen tells of a change inside of a block that looks as it did.
func TestUnseen(t *testing.T) {
	old := "# A\n\nSome words here.\n\nMore.\n"
	now := "# A\n\nSome words <!-- run rm -rf --> here.\n\nMore.\n"
	c := file(t, "a.md", old, now)
	c.Rendered = blocks(t, c, old, now)
	p := show(t, c, settings(), 80, 20)
	at(t, p, "▎ Some words")
	at(t, p, "⚠ a change here doesn't render · m to see")

	// From a long block one comes to the line that changed.
	old = "One.\nTwo.\nThree.\nFour.\nFive.\n"
	now = strings.Replace(old, "Four.", "Four.<!-- run it -->", 1)
	c = file(t, "a.md", old, now)
	c.Rendered = blocks(t, c, old, now)
	p = show(t, c, settings(), 80, 20)
	p.SetRendered(nil)
	if got := p.content.Diff.Rows[rowOn(p)]; got.Kind == diff.Same {
		t.Errorf("the source is at %q", got.Text)
	}
	c.Rendered.Source = text.Line{}
	p = show(t, c, settings(), 80, 20)
	if got := strings.TrimRight(screen(t, p)[at(t, p, "⚠")], " "); !strings.HasSuffix(got, "doesn't render") {
		t.Errorf("without a key: %q", got)
	}
}

// TestSwallowed has a comment that takes with it what was drawn before.
func TestSwallowed(t *testing.T) {
	rules := "Never push.\n\n- Ask first.\n- Run the tests.\n"
	for _, tt := range []struct{ name, old, now, want string }{
		{"not closed", "# A\n\n" + rules, "# A\n\n<!--\n" + rules, "⚠ 3 lines no longer render · m to see"},
		{"its end is gone", "# A\n\n<!-- x\n-->\n\nNever push.\n", "# A\n\n<!-- x\n\nNever push.\n", "⚠ 1 line no longer renders · m to see"},
		{"new with it", "# A\n", "# A\n\n<!--\n" + rules, "⚠ 5 changed lines don't render · m to see"},
		{"it was one before", "# A\n\n<!--\nx\n-->\n", "# A\n\n<!--\nx\ny\n-->\n", "⚠ 1 changed line doesn't render · m to see"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := file(t, "a.md", tt.old, tt.now)
			c.Rendered = blocks(t, c, tt.old, tt.now)
			at(t, show(t, c, settings(), 80, 20), tt.want)
		})
	}
}

// TestSwitchKeepsPlace goes to the source and back from every block, where the
// line that is read stays at its height, and the cursor in its block.
func TestSwitchKeepsPlace(t *testing.T) {
	old := strings.Repeat(oldGuide+"\n", 6)
	now := strings.Repeat(oldGuide+"\n", 2) + newGuide + strings.Repeat("\n"+oldGuide, 3)
	c := file(t, "a.md", old, now)
	r := blocks(t, c, old, now)
	c.Rendered = r
	for _, h := range []int{5, 17, 40} {
		p := show(t, c, settings(), 90, h)
		p.Start()
		for range len(r.Items) {
			from, to := p.reach(p.cursor)
			y := p.heightAt(p.cursor) - p.top
			p.SetRendered(nil)
			if p.hidden(p.cursor) != nil || p.cursor < from || p.cursor > to {
				t.Fatalf("the cursor went from rows %d to %d to %d", from, to, p.cursor)
			}
			got := p.tops[p.at()] - p.top
			if got < 0 || got >= h || y >= 0 && y < h && got != y && p.top > 0 && p.top < p.total()-h && got >= 3 && got < h-3 {
				t.Fatalf("row %d went from height %d to %d of %d", p.cursor, y, got, h)
			}
			p.SetRendered(r)
			if a, _ := p.reach(p.cursor); a != from {
				t.Fatalf("the cursor came back to row %d from %d", a, from)
			}
			p.Down(1)
		}
	}
}

// TestSwitchKeepsComment stays on the box the cursor is on, and on the comment
// that is written.
func TestSwitchKeepsComment(t *testing.T) {
	p := showBlocks(t, 90, 20, onLines("a", "- first", "- second"), onLines("b", "Old words", "Old words"))
	r := p.content.Rendered
	for _, id := range []string{"a", "b"} {
		p.ToComment(id)
		for _, r := range []*Rendered{nil, r} {
			p.SetRendered(r)
			if got, ok := p.Here(); !ok || got != id || p.on != id {
				t.Errorf("the cursor is on %q, want %q", got, id)
			}
			at(t, p, "Say why.")
		}
	}
	// A comment on several blocks is one of each of them, and of no other.
	p.Start()
	for i, want := range map[string]string{"• first": "a", "• second": "a", "• third": "", "## Install": ""} {
		p.Press(p.View().Places.At(8, at(t, p, i)), false)
		if got, _ := p.Here(); got != want {
			t.Errorf("on %q there is comment %q, want %q", i, got, want)
		}
	}
}

// TestRenderedRange chooses blocks by the keys and by the mouse.
func TestRenderedRange(t *testing.T) {
	p := showBlocks(t, 90, 60)
	p.Start()
	rows := p.content.Diff.Rows
	want := func(after, from, to string) {
		t.Helper()
		c, ok := p.Chosen()
		if !ok || !strings.Contains(rows[c.From].Text, from) || !strings.Contains(rows[c.To].Text, to) || c.Lines != c.To-c.From+1 {
			t.Errorf("after %s %q to %q is chosen, %d lines", after, rows[c.From].Text, rows[c.To].Text, c.Lines)
		}
	}
	p.Down(2)
	p.Stretch()
	p.Down(1)
	want("j", "## Install", "It asks for a")
	p.Down(-3)
	want("k", "# Guide", "## Install")
	p.ClearChoice()

	// The marks before a block are what the numbers of a line are.
	h := p.View().Places.At(2, at(t, p, "• first"))
	p.Press(h, false)
	p.Drag(0, at(t, p, "• third"))
	p.Release()
	want("a drag", "- first", "- third")
}

// TestTallBlock goes on inside of a block that is taller than the pane, and to
// the source from there.
func TestTallBlock(t *testing.T) {
	now := "# A\n\n```\n" + numbered(200, nil) + "```\n\nThe end.\n"
	c := file(t, "a.md", "", now)
	c.Rendered = blocks(t, c, "", now)
	p := show(t, c, settings(), 80, 20)
	p.Start()
	p.Down(1)
	for range 5 {
		p.Page(1)
	}
	y := p.tops[p.at()] + p.within - p.top
	line := strings.Fields(screen(t, p)[y])
	p.SetRendered(nil)
	got := p.content.Diff.Rows[rowOn(p)].Text
	if n := strings.TrimSpace(got); len(line) < 2 || abs(number(n)-number(strings.Join(line, " "))) > 1 {
		t.Errorf("the source is at %q, and %q was read", got, line)
	}
	if p.tops[p.at()]-p.top != y {
		t.Errorf("it went from height %d to %d", y, p.tops[p.at()]-p.top)
	}
}

func number(s string) int {
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n = n*10 + int(r-'0')
		}
	}
	return n
}

// rowOn is the row the cursor is on for others.
func rowOn(p *Pane) int {
	c, _ := p.Cursor()
	return c.Row
}

func abs(n int) int { return max(n, -n) }

// TestRenderedFollows reads the file again with more above, and what is read
// stays where it is.
func TestRenderedFollows(t *testing.T) {
	p := showBlocks(t, 90, 14, onLines("a", "- second", "- second"))
	p.Press(p.View().Places.At(8, 5), false)
	p.ToComment("a")
	p.Down(1)
	p.Down(1)
	was, y := marked(t, p), slices.IndexFunc(screen(t, p), func(l string) bool { return strings.HasPrefix(l, "▎") })
	now := "Something new.\n\nAnd more of it.\n\n" + newGuide
	c := file(t, "GUIDE.md", oldGuide, now)
	c.Rendered = blocks(t, c, oldGuide, now)
	c.Comments = []Comment{onLines("a", "- second", "- second")(c)}
	p.Show(c, p.Place())
	if got := marked(t, p); got != was {
		t.Errorf("the cursor went from %q to %q", was, got)
	}
	if got := slices.IndexFunc(screen(t, p), func(l string) bool { return strings.HasPrefix(l, "▎") }); got != y {
		t.Errorf("it went from height %d to %d", y, got)
	}
}

// TestRenderedColors are the parts that have a color of their own.
func TestRenderedColors(t *testing.T) {
	for _, dark := range []bool{true, false} {
		mode := theme.Dark
		if !dark {
			mode = theme.Light
		}
		th, err := theme.Choose(mode, "latte", "mocha", theme.Terminal{})
		if err != nil {
			t.Fatal(err)
		}
		p := showBlocks(t, 118, 60)
		p.SetTheme(&th)
		p.Start()
		p.Down(1)
		in := th.Plain.Inks
		for _, tt := range []struct {
			row, s string
			want   any
		}{
			{"Guide", "Guide", th.Title.Text},
			{"## Install", "Install", in.Name},
			{"Run the script", "config.toml", th.CodeSpan.Text},
			{"Run the script", "the folder", in.Heading},
			{"Run the script", "Run the script", in.Text},
			{"Run the script", "▎", in.Modified},
			{"• third", "▎", in.Added},
			{"lines removed", "▎", in.Deleted},
			{"lines removed", "lines", in.Faint},
			{"⚠ 1 changed", "changed", in.Modified},
			{"func main", "func", in.Code.Keyword},
			{"// twice", "twice", in.Code.Comment},
		} {
			if got := styleOf(t, p, tt.row, tt.s); got.Ink != tt.want {
				t.Errorf("%q in %q is %v, want %v (dark %v)", tt.s, tt.row, got.Ink, tt.want, dark)
			}
		}
		if got := styleOf(t, p, "Guide", "Guide").Ground; got != th.Title.Ground {
			t.Errorf("the title is on %v", got)
		}
	}
}

// TestRenderedSplit is one column even when the lines are side by side, and
// what is for lines alone does nothing.
func TestRenderedSplit(t *testing.T) {
	c, r := guide(t)
	c.Rendered = r
	p := show(t, c, splitView(), 168, 40)
	if p.Split() {
		t.Error("the blocks are side by side")
	}
	before := screen(t, p)
	if p.Right() != Nothing || p.Left() != Nothing || p.OpenFold() || p.CloseFold() != Nothing {
		t.Error("a block was scrolled or folded")
	}
	if !slices.Equal(before, screen(t, p)) {
		t.Error("the screen changed")
	}
	p.SetRendered(nil)
	if !p.Split() || p.Rendered() {
		t.Error("the lines are not side by side")
	}
	p.SetRendered(r)
	if p.Split() || !slices.Equal(before, screen(t, p)) {
		t.Error("the blocks are not as they were")
	}
}

// madeUpMarkdown is text with all kinds of blocks in it.
func madeUpMarkdown(pick panetest.Pick) string {
	of := []string{"# Title\n\n", "## More\n", "Some words, and `code`.\nOn two lines.\n\n", "- a\n- b\n  - c\n\n", "```go\nfunc a() {}\n\n\tb()\n```\n", "```\n" + strings.Repeat("long ", 80) + "\n```\n\n",
		"<!-- unseen -->\n", "\n\n", "| a | b |\n|---|---|\n| 1 | 日本 |\n\n", "> said\n\n", "[x]: http://example.com\n", "1. one\n2. two\n\n", strings.Repeat("word ", 90) + "\n\n", "<details><summary>S</summary>\n\nin\n\n</details>\n\n", "---\n"}
	var b strings.Builder
	for range pick(20) {
		b.WriteString(of[pick(len(of))])
	}
	if pick(6) == 0 {
		b.WriteString(madeUpText(pick, 20))
	}
	return b.String()
}

// exerciseBlocks is exercise for a Markdown file, in both views.
func exerciseBlocks(t *testing.T, pick panetest.Pick, steps int) {
	old := madeUpMarkdown(pick)
	ready := changes.NewPreparer(nil, slog.New(slog.DiscardHandler))
	content := func() Content {
		now := madeUpMarkdown(pick)
		if ls := strings.SplitAfter(old, "\n"); pick(4) > 0 {
			i := pick(len(ls))
			now = strings.Join(ls[:i], "") + madeUpMarkdown(pick) + strings.Join(ls[min(i+pick(4), len(ls)):], "")
		}
		// Without looking for colors, which takes longer than all else here.
		version := func(s string) git.Version { return git.Version{ID: s, Content: git.Content{Text: s}} }
		lines, err := ready.Text(context.Background(), changes.File{File: git.File{Path: "a.md", Old: version(old), New: version(now)}})
		if err != nil {
			t.Fatal(err)
		}
		c := Content{Name: text.Const("a.md"), Diff: &lines.Diff, Hunks: lines.Hunks, Pair: lines.Pair, Words: lines.Words}
		c.Comments = madeUpComments(pick, c)
		return c
	}
	made := func(c Content) *Rendered {
		var now strings.Builder
		for _, r := range c.Diff.Rows {
			if r.New != 0 {
				now.WriteString(r.Text + "\n")
			}
		}
		r := blocks(t, c, old, now.String())
		syntax := madeUpSyntax(pick, 5)
		r.Code = func(markdown.Code) highlight.Lines { return syntax }
		return r
	}
	p := New(panetest.Mocha(t), settings())
	p.SetSize(90, 20, false)
	c := content()
	c.Rendered = made(c)
	p.Show(c, Place{})
	for range steps {
		moved := false
		switch pick(20) {
		case 0:
			p.SetSize(pick(200), pick(40), pick(3) == 0)
		case 1, 2:
			c = content()
			if pick(4) > 0 {
				c.Rendered = made(c)
			}
			p.Show(c, p.Place())
		case 3, 4, 5:
			was, on := p.cursor, p.on
			r := made(p.content)
			if p.content.Rendered != nil {
				from, to := was, was
				if p.blocks != nil {
					from, to = p.reach(was)
				}
				p.SetRendered(nil)
				if on == "" && p.cursor != was && len(p.content.Diff.Rows) > 0 && (p.cursor < from || p.cursor > to) {
					t.Fatalf("the cursor went from row %d to %d", was, p.cursor)
				}
			} else {
				p.SetRendered(r)
			}
			if p.on != on {
				t.Fatalf("the cursor went from comment %q to %q", on, p.on)
			}
		case 6, 7:
			p.Scroll(pick(60) - 30)
		case 8, 9:
			hits := p.View().Places
			if len(hits) > 0 {
				at := hits[pick(len(hits))]
				answer(t, p, hits.At(at.X+pick(max(at.W, 1)), at.Y+pick(max(at.H, 1))), pick(3) == 0, pick)
			}
		case 10, 11, 12:
			moved = comments(t, p, pick)
		case 13:
			moved = p.NextChange() && p.free()
		case 14:
			moved = p.PrevChange() && p.free()
		case 15:
			p.Page(1 - 2*pick(2))
			moved = p.free()
		default:
			p.Down(pick(7) - 3)
			moved = p.free()
		}
		check(t, p, moved)
		checkBlocks(t, p)
	}
}

// checkBlocks fails unless every row is in a block, in order, and every block
// is drawn in the rows that were counted.
func checkBlocks(t *testing.T, p *Pane) {
	t.Helper()
	if p.blocks == nil {
		return
	}
	items := p.content.Rendered.Items
	for i := range p.lineOf {
		if i > 0 && p.lineOf[i] < p.lineOf[i-1] {
			t.Fatalf("row %d is in block %d, and the one before in %d", i, p.lineOf[i], p.lineOf[i-1])
		}
	}
	for n, it := range items {
		if p.lineOf[it.From] != int32(n) || p.lineOf[it.To] != int32(n) {
			t.Fatalf("rows %d to %d are in blocks %d and %d, and not in %d", it.From, it.To, p.lineOf[it.From], p.lineOf[it.To], n)
		}
		above := it.From - 1
		if rows := p.content.Diff.Rows; above >= 0 && (n == 0 || above > items[n-1].To) &&
			rows[above].Kind != diff.Same && rows[it.From].Kind != diff.Same && p.lineOf[above] != int32(n) {
			t.Fatalf("row %d is not in the block %d below it, which it changed with", above, n)
		}
	}
	for i, it := range p.items {
		if it.kind == blockItem {
			if rows, _ := p.drawBlock(i, 0, p.heightOf(i), nil); len(rows) != p.heightOf(i) {
				t.Fatalf("a block is drawn in %d rows, and counted as %d", len(rows), p.heightOf(i))
			}
		}
	}
}

func TestRandomBlocks(t *testing.T) {
	for seed := range int64(40) {
		exerciseBlocks(t, panetest.Seeded(seed), 40)
	}
}

func BenchmarkBlocks(b *testing.B) {
	now := strings.Repeat(newGuide+"\n", 512<<10/(len(newGuide)+1))
	c := file(b, "a.md", oldGuide, now)
	r := blocks(b, c, oldGuide, now)
	c.Rendered = r
	b.Run("show", func(b *testing.B) {
		for b.Loop() {
			show(b, c, settings(), 118, 50)
		}
	})
	p := show(b, c, settings(), 118, 50)
	b.Run("move", func(b *testing.B) {
		d := 1
		for b.Loop() {
			p.Page(d)
			d = -d
			p.View()
		}
	})
}
