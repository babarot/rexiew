package markdown

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// filled is s over and over, up to n bytes.
func filled(s string) func(n int) string {
	return func(n int) string { return strings.Repeat(s, max(n, 0)/len(s)+1)[:max(n, 0)] }
}

// hard are texts that made some Markdown parser take time that grows faster
// than their size, or could make one.
var hard = []struct {
	name string
	text func(n int) string
}{
	{"open brackets", filled("[")},
	{"open images", filled("![")},
	{"open links", filled("[a](")},
	{"open links in angles", filled("[a](<b")},
	{"open titles", filled("[a](b \"")},
	{"open links with text", filled("[a](b")},
	{"brackets in brackets", func(n int) string { return strings.Repeat("[", n/2) + strings.Repeat("]", n/2) }},
	{"links in links", func(n int) string { return strings.Repeat("[", n/5) + "a" + strings.Repeat("](b)", n/5) }},
	{"images in images", func(n int) string { return strings.Repeat("![", n/6) + "a" + strings.Repeat("](b)", n/6) }},
	{"more and more backticks", func(n int) string {
		var b strings.Builder
		for i := 1; b.Len() < n; i++ {
			b.WriteString(strings.Repeat("`", i) + "a")
		}
		return b.String()[:n]
	}},
	{"backticks that do not match", filled("`a``")},
	{"emphasis in words", filled("a**b_c")},
	{"open emphasis", filled("*a_ ")},
	{"emphasis in emphasis", func(n int) string { return strings.Repeat("*a **b ", n/14) + strings.Repeat("b** a* ", n/14) }},
	{"stars", filled("*")},
	{"three stars", filled("***a ")},
	{"tildes", filled("~~a ~b ")},
	{"less than", filled("<")},
	{"open tags", filled("a <a ")},
	{"open comments", filled("a <!-- ")},
	{"open instructions", filled("a <? ")},
	{"open declarations", filled("a <!A ")},
	{"open cdata", filled("a <![CDATA[ ")},
	{"open attributes", filled("a <a b='")},
	{"tags in a block", filled("<div a='\n")},
	{"open tags in a block", filled("<div <a b=\"<a b='")},
	{"comments", filled("<!-- a -->\n\n")},
	{"links with titles", filled("[a](b 'c') ")},
	{"attributes", filled("<p a=b>\n")},
	{"attributes of one tag", func(n int) string { return "<p " + filled("a=b ")(n-4) + ">" }},
	{"details in details", filled("<details><summary>")},
	{"details in blocks", filled("<details>\n\n")},
	{"anchors", filled("<p><a href='x'>")},
	{"quote in quote", filled("> ")},
	{"quote in quote by line", func(n int) string {
		var b strings.Builder
		for i := 1; b.Len() < n; i++ {
			b.WriteString(strings.Repeat(">", i%300) + "a\n")
		}
		return b.String()[:n]
	}},
	{"list in list", func(n int) string { return strings.Repeat("- ", n/2) + "a" }},
	{"list in list by line", func(n int) string {
		var b strings.Builder
		for i := 0; b.Len() < n; i++ {
			b.WriteString(strings.Repeat("  ", i%300) + "- a\n")
		}
		return b.String()[:n]
	}},
	{"list, quote and number", filled("> - 1. ")},
	{"one long list", filled("- a\n")},
	{"empty items", filled("-\n\n")},
	{"lists of other marks", filled("- a\n+ b\n* c\n")},
	{"footnote in footnote", filled("[^a]: ")},
	{"footnotes", filled("[^a]: b\n")},
	{"notes on a footnote", func(n int) string { return filled("[^a] ")(n-10) + "\n\n[^a]: b" }},
	{"table of empty cells", func(n int) string {
		return strings.Repeat("|a", n/8) + "\n" + strings.Repeat("|-", n/8) + "\n" + strings.Repeat("|\n", n/4)
	}},
	{"long table", func(n int) string { return "|a|b|\n|-|-|\n" + filled("|x|y|\n")(n-12) }},
	{"wide table", func(n int) string {
		return strings.Repeat("|a", n/6) + "\n" + strings.Repeat("|-", n/6) + "\n" + strings.Repeat("|b", n/6)
	}},
	{"table of long words", func(n int) string {
		return "|a|b|\n|-|-|\n|" + strings.Repeat("x", n/2) + "|" + strings.Repeat("y", n/2) + "|"
	}},
	{"pipes in code", func(n int) string { return "|a|b|\n|-|-|\n|`" + filled("\\|")(n-15) }},
	{"rows of dashes", filled("a|b\n-|x\n")},
	{"link definitions", filled("[a]: b\n")},
	{"many link definitions", func(n int) string {
		var b strings.Builder
		for i := 0; b.Len() < n; i++ {
			fmt.Fprintf(&b, "[%d]: [%d]\n", i, i+1)
		}
		return b.String()[:n]
	}},
	{"definitions with open titles", filled("[a]: b \"\n")},
	{"open labels", filled("[a\n")},
	{"links to one definition", func(n int) string { return filled("[a] ")(n-2010) + "\n\n[a]: /" + strings.Repeat("b", 2000) }},
	{"paragraphs of one definition", func(n int) string { return filled("[a]\n\n")(n-2010) + "\n\n[a]: /" + strings.Repeat("b", 2000) }},
	{"definition that is too long", func(n int) string { return filled("[a]\n\n")(n/2) + "\n\n[a]: /" + strings.Repeat("b", n/2-10) }},
	{"addresses", filled("http://a.b ")},
	{"an address of brackets", filled("http://a.b/(")},
	{"www", filled("www.")},
	{"mail", filled("a.b-@")},
	{"entities", filled("&amp;&#x;&a")},
	{"backslashes", filled("\\")},
	{"underlines", filled("a\n-\n")},
	{"short paragraphs", filled("ab\n\n")},
	{"text", filled("lorem ipsum dolor sit amet\n")},
	{"one line", filled("lorem ipsum dolor sit amet ")},
	{"one word", filled("x")},
	{"one long comment", func(n int) string { return "<!--" + filled("a\n\n")(n-4) }},
	{"spaces", filled(" ")},
	{"spaces at the ends", filled("a          \n")},
	{"tabs", filled("\ta\n")},
	{"deep code", filled("```\n\n")},
	{"wide characters", filled("日本語の")},
	{"accents on one letter", filled("\u0301")},
	{"joined emoji", filled("👩\u200d")},
	{"flags", filled("🇯🇵")},
	{"no width", filled("a\u200d")},
	{"broken text", filled("\xff\xe3 ")},
	{"zeros", filled("\x00")},
}

// used is how much of the processors the test has taken so far.
func used(t *testing.T) time.Duration {
	t.Helper()
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// took is how much of the processors the text takes to parse and to lay out.
// The time on the clock depends on what else the computer does.
func took(t *testing.T, src string) time.Duration {
	t.Helper()
	start := used(t)
	d, err := Parse(t.Context(), src)
	if err != nil && !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if err == nil {
		d.Items(diff.Compare("", src), &Doc{})
		(&Doc{}).Items(diff.Compare(src, ""), d)
		for i := range d.Blocks {
			d.Blocks[i].Rows(80, true, draw.Pen{})
		}
	}
	return used(t) - start
}

// TestHardTexts looks for texts that take time that grows with the square of
// their size. Those that a limit of its own keeps quick are as large as a file
// can be. The others are smaller to keep the test short. The slowest takes
// a second or two with the race detector.
func TestHardTexts(t *testing.T) {
	const limit = 5 * time.Second
	for _, c := range hard {
		size := maxBlock / 4
		if strings.Contains(c.name, "definitions") || slices.Contains([]string{
			"quote in quote", "quote in quote by line", "list in list", "list in list by line", "list, quote and number", "footnote in footnote",
		}, c.name) {
			size = maxBytes
		}
		if strings.Contains(c.name, "table") {
			size = maxBlock - 1 // a larger one is not read as a table
		}
		t.Run(c.name, func(t *testing.T) {
			if d := took(t, c.text(size)); d > limit {
				t.Errorf("took %v", d)
			}
		})
	}
	// Rows of the block that is the largest allowed, one cell wide.
	d, err := Parse(t.Context(), filled("[a](b) `c` ")(maxBlock-1))
	if err != nil {
		t.Fatal(err)
	}
	start := used(t)
	d.Blocks[0].Rows(1, true, draw.Pen{})
	if d := used(t) - start; d > limit {
		t.Errorf("rows of one cell took %v", d)
	}
}
