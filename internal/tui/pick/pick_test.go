package pick

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

var pen = draw.Pen{Widths: ansi.GraphemeWidth}

// TestAt has the character under every cell, both cells of a wide one.
func TestAt(t *testing.T) {
	r := Whole(text.Code("a日e\u0301👨\u200d👩\u200d👧z"), 3)
	for cell, want := range map[int]string{0: "", 2: "", 3: "a", 4: "日", 5: "日", 6: "e\u0301", 7: "👨\u200d👩\u200d👧", 8: "👨\u200d👩\u200d👧", 9: "z", 10: "", 99: ""} {
		p := r.At(pen, 0, 0, cell)
		if got := r.Text.String()[p.From:p.To]; got != want {
			t.Errorf("cell %d has %q, want %q", cell, got, want)
		}
	}
	// Scrolled sideways by two cells, the row begins in the middle of 日.
	r.X, r.Left = 1, 3
	if p := r.At(pen, 0, 0, 0); p.From != 1 || p.To != 1 {
		t.Errorf("left of the row is %d to %d", p.From, p.To)
	}
	if p := r.At(pen, 0, 0, 3); r.Text.String()[p.From:p.To] != "日" {
		t.Errorf("the first cell is %d to %d", p.From, p.To)
	}
}

// TestInvert changes how a part looks, and never what it says.
func TestInvert(t *testing.T) {
	l := pen.Line(draw.Run{Text: text.Code("ab")}, draw.Run{Text: text.Code("日本"), Style: draw.Style{Bold: true}})
	for from := range 9 {
		for to := range 9 {
			got := Invert(pen, l, from, to)
			if got.Plain() != l.Plain() || got.Width() != l.Width() {
				t.Errorf("%d to %d is %q", from, to, got.Plain())
			}
		}
	}
	if got, want := Invert(pen, l, 1, 5).String(), "a\x1b[7mb\x1b[m\x1b[1;7m日\x1b[m\x1b[1m本\x1b[m"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func rowsOf(t *testing.T, src string, width int) []Row {
	t.Helper()
	d, err := markdown.Parse(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	var out []Row
	for i := range d.Blocks {
		for _, r := range d.Blocks[i].Rows(width, true, pen) {
			out = append(out, Markdown(r, 0))
		}
	}
	return out
}

func all(rows []Row) string {
	var out Text
	for _, r := range rows {
		out.Add(r.Take(0, len(r.Text.String())), r.Glue)
	}
	return out.String()
}

// TestMarkdown copies the text of a block without what is only drawn.
func TestMarkdown(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"a paragraph", "one two three four five six", "one two three four five six"},
		{"a long word", strings.Repeat("a", 30), strings.Repeat("a", 30)},
		{"without spaces", "名前は後から変えられるので迷ったら空のまま", "名前は後から変えられるので迷ったら空のまま"},
		{"the title", "# One two three four", "One two three four"},
		{"a list", "- one two three four\n- b", "• one two three four\n• b"},
		{"a quote", "> one two three four", "one two three four"},
		{"code", "```\na  b\n\tif x {\n```", "a  b\n    if x {"},
		{"a long line of code", "```\n" + strings.Repeat("ab ", 9) + "c\n```", strings.Repeat("ab ", 9) + "c"},
		{"code in a list", "- x\n\n  ```\n  a\n  ```", "• x\n\na"},
	} {
		if got := all(rowsOf(t, tt.src, 14)); got != tt.want {
			t.Errorf("%s is %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestBroken(t *testing.T) {
	for _, s := range []string{"", "one two three four", "https://example.com/a/long/address and more", "  set in and so on"} {
		l := text.Code(s)
		if got := all(Broken(l, pen.WrapWords(l, 9), 0)); got != s {
			t.Errorf("%q is %q", s, got)
		}
	}
}

func TestChoice(t *testing.T) {
	a, b := Whole(text.Code("one"), 0), Whole(text.Code("two"), 0)
	var c Choice
	if c.Any() || c.Lost() {
		t.Error("nothing is something")
	}
	c.Start(a.At(pen, 4, 0, 1))
	if c.Move(a.At(pen, 4, 0, 1)); c.Any() {
		t.Error("a click chooses")
	}
	for _, tt := range []struct {
		to         Point
		row        int
		from, last int
		ok         bool
	}{
		{a.At(pen, 4, 0, 2), 4, 1, 3, true},
		{a.At(pen, 4, 0, 0), 4, 0, 2, true},
		{b.At(pen, 6, 0, 1), 6, 0, 2, true},
		{b.At(pen, 6, 0, 1), 7, 0, 0, false},
		{b.At(pen, 2, 0, 1), 4, 0, 2, true},
	} {
		c.Move(tt.to)
		if from, to, ok := c.In(tt.row, 0); ok != tt.ok || ok && (from != tt.from || to != tt.last) {
			t.Errorf("to %+v, row %d has %d to %d, %v", tt.to, tt.row, from, to, ok)
		}
	}
	text := func(s string) func(int, int) (string, bool) {
		return func(line, _ int) (string, bool) { return map[int]string{4: "one", 2: s}[line], true }
	}
	if c.Check(text("two")); c.Lost() || !c.Any() {
		t.Error("it is lost with nothing changed")
	}
	if c.Check(text("too")); !c.Lost() || c.Any() {
		t.Error("it is not lost with other text")
	}
}
