package diffpane

import (
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// styleOf is how s is drawn in the row of the pane that has row in it. It
// fails when s is in more than one style.
func styleOf(t *testing.T, p *Pane, row, s string) draw.Style {
	t.Helper()
	l := p.View().Lines[at(t, p, row)]
	from := strings.Index(l.Plain(), s)
	if from < 0 {
		t.Fatalf("%q is not in %q", s, l.Plain())
	}
	at := 0
	for _, r := range l.Runs() {
		end := at + len(r.Text.String())
		if from < end {
			if from+len(s) > end {
				t.Errorf("%q is in several styles in %q", s, l.Plain())
			}
			return r.Style
		}
		at = end
	}
	return draw.Style{}
}

func coloredCart(t *testing.T) *Pane {
	c := colored(t, "cart.go", oldCart, newCart())
	p := show(t, c, settings(), 120, 40)
	p.Down(1) // so the deleted line has no band
	return p
}

func TestLineColors(t *testing.T) {
	p := coloredCart(t)
	th := p.theme
	same, _ := th.Line(theme.LineSame, false)
	added, addedWord := th.Line(theme.LineAdded, false)
	deleted, _ := th.Line(theme.LineDeleted, false)
	fold, _ := th.Line(theme.LineFold, false)
	band, _ := th.Line(theme.LineAdded, true)
	for _, tt := range []struct {
		what, row, s string
		want         draw.Style
	}{
		{"numbers of a line that stays", " 27  27 ", " 27  27 ", draw.Style{Ink: same.Faint}},
		{"an operator", "sum := 0", ":= ", draw.Style{Ink: same.Text}},
		{"a number in the code", "sum := 0", "0", draw.Style{Ink: same.Code.Constant}},
		{"a keyword", "return sum", "return", draw.Style{Ink: same.Code.Keyword}},
		{"a comment", "// Clear takes", "// Clear takes everything out.", draw.Style{Ink: same.Code.Comment, Italic: true}},
		{"the sign and number of an added line", "// the cart had", " 39 +", draw.Style{Ink: added.Added, Ground: added.Ground}},
		{"those of a deleted line", "33     -", " 33     -", draw.Style{Ink: deleted.Deleted, Ground: deleted.Ground}},
		{"an added keyword", "return false", "return", draw.Style{Ink: added.Code.Keyword, Ground: added.Ground}},
		{"the ground after a line", "return false", strings.Repeat(" ", 40), draw.Style{Ground: added.Ground}},
		{"words added", "it.Price * it.Qty", " * it.Qty", draw.Style{Ink: addedWord.Text, Ground: addedWord.Ground}},
		{"what stays of the line", "it.Price * it.Qty", "it.Price", draw.Style{Ink: added.Text, Ground: added.Ground}},
		{"a line that is all new, in a comment", "prices of the items", "items", draw.Style{Ink: deleted.Code.Comment, Ground: deleted.Ground, Italic: true}},
		{"a fold", "⋯ 22", "⋯ 22 unmodified lines  @@ -23,18 +23,30 @@", draw.Style{Ink: fold.Fold, Ground: fold.Ground}},
		{"the dots of a fold", "⋯ 22", "…   …", draw.Style{Ink: fold.Faint, Ground: fold.Ground}},
		{"the mark of the cursor", "26 +", "▎", draw.Style{Ink: th.Plain.Text, Bold: true}},
		{"the band of the cursor", "26 +", " 26 + ", draw.Style{Ink: band.Added, Ground: band.Ground}},
	} {
		got := styleOf(t, p, tt.row, tt.s)
		if strings.TrimSpace(tt.s) == "" {
			got.Ink = nil
		}
		if got != tt.want {
			t.Errorf("%s: %q is %v, want %v", tt.what, tt.s, got, tt.want)
		}
	}
	// The band goes on in the rows a long line is broken into.
	if got := styleOf(t, p, "を返すので", "確かめる"); got.Ground != band.Ground {
		t.Errorf("the second row of the cursor's line is on %v, want %v", got.Ground, band.Ground)
	}
}

// TestChangedWords has them on their own ground, in the ink of the syntax for
// that ground, and brighter in the band of the cursor.
func TestChangedWords(t *testing.T) {
	old, now := "// the price of it\n", "// the weight of it\n"
	p := show(t, colored(t, "a.go", old, now), settings(), 80, 4)
	_, band := p.theme.Line(theme.LineDeleted, true)
	_, word := p.theme.Line(theme.LineAdded, false)
	if got, want := styleOf(t, p, "price", "price"), (draw.Style{Ink: band.Code.Comment, Ground: band.Ground, Italic: true}); got != want {
		t.Errorf("the word in the band is %v, want %v", got, want)
	}
	if got, want := styleOf(t, p, "weight", "weight"), (draw.Style{Ink: word.Code.Comment, Ground: word.Ground, Italic: true}); got != want {
		t.Errorf("the word is %v, want %v", got, want)
	}
}

// TestEndingColors has how a line ends in faint, on the ground of the line and
// not of the words, whatever color the code goes to its end in.
func TestEndingColors(t *testing.T) {
	c := file(t, "a", "x\r\none old", "x\none new\n")
	c.Colors = func(diff.Row) []highlight.Span { return []highlight.Span{{Start: 0, End: 99, Kind: highlight.Comment}} }
	p := show(t, c, settings(), 80, 6)
	p.End()
	on, _ := p.theme.Line(theme.LineDeleted, false)
	want := draw.Style{Ink: on.Faint, Ground: on.Ground}
	for row, s := range map[string]string{"x ␍": " ␍", "one old": " no newline at end"} {
		if got := styleOf(t, p, row, s); got != want {
			t.Errorf("%q is %v, want %v", s, got, want)
		}
	}
}

func TestSplitColors(t *testing.T) {
	s := settings()
	s.View = config.ViewSplit
	p := show(t, colored(t, "cart.go", oldCart, newCart()), s, 160, 40)
	missing, _ := p.theme.Line(theme.LineMissing, false)
	l := p.View().Lines[at(t, p, "the cart had")]
	if r := l.Runs()[2]; r.Ground != missing.Ground || r.Text.String() != strings.Repeat(" ", p.digits+3+p.code[0]) {
		t.Errorf("the side without a line is %q on %v", r.Text, r.Ground)
	}
	// Where one side is taller, the other keeps its own ground below.
	deleted, _ := p.theme.Line(theme.LineDeleted, true)
	l = p.View().Lines[at(t, p, "26 -")+1]
	if r := l.Runs()[2]; r.Ground != deleted.Ground {
		t.Errorf("below the shorter side is %v, want %v", r.Ground, deleted.Ground)
	}
	if got := styleOf(t, p, "Clear() {", "│"); got.Ink != p.theme.Border {
		t.Errorf("the line between is %v", got)
	}
}

// TestSyntaxComesLater gives the colors to a pane that is drawn already.
func TestSyntaxComesLater(t *testing.T) {
	c := colored(t, "cart.go", oldCart, newCart())
	want := show(t, c, settings(), 120, 40).View()
	later := cart(t)
	p := show(t, later, settings(), 120, 40)
	before := screen(t, p)
	if got := styleOf(t, p, "return false", "return false"); got.Ink == nil {
		t.Error("no color for text without syntax")
	}
	p.SetColors(c.Colors)
	for i, l := range p.View().Lines {
		if l.String() != want.Lines[i].String() {
			t.Errorf("line %d is %q, want %q", i, l, want.Lines[i])
		}
		if l.Plain() != before[i] {
			t.Errorf("the text of line %d moved", i)
		}
	}
	// Only the lines the lexer finished have colors.
	p.SetColors(func(r diff.Row) []highlight.Span {
		if r.New > 30 {
			return nil
		}
		return c.Colors(r)
	})
	screen(t, p)
}

// TestSpansBesideOddText has the colors where they belong in a line that is
// not shown as it is in the file.
func TestSpansBesideOddText(t *testing.T) {
	src := "\t\x1b\u202e if e\u0301 日本"
	span := func(s string, k highlight.Kind) highlight.Span {
		i := strings.Index(src, s)
		return highlight.Span{Start: i, End: i + len(s), Kind: k}
	}
	c := file(t, "a", "", src+"\n")
	// The second starts inside a letter with an accent, which has one color.
	spans := []highlight.Span{span("if", highlight.Keyword), span("\u0301", highlight.Type), span("本", highlight.Constant)}
	c.Colors = func(diff.Row) []highlight.Span { return spans }
	for _, w := range []int{100, 40} {
		p := show(t, c, settings(), w, 3)
		on, _ := p.theme.Line(theme.LineAdded, true)
		for s, want := range map[string]color.Color{
			"␛<U+202E> ": on.Text, "if": on.Code.Keyword, "e\u0301": on.Text, "日": on.Text, "本": on.Code.Constant,
		} {
			if got := styleOf(t, p, "if", s); got.Ink != want {
				t.Errorf("%d wide: %q is %v, want %v", w, s, got.Ink, want)
			}
		}
	}
}

// TestTerminalColors draws with the colors of the terminal by their number,
// and paints the whole pane when the theme is for the other background.
func TestTerminalColors(t *testing.T) {
	th, err := theme.Choose(theme.Dark, "terminal", "terminal", theme.Terminal{})
	if err != nil {
		t.Fatal(err)
	}
	p := show(t, cart(t), settings(), 120, 40)
	p.SetTheme(&th)
	p.Down(1)
	if got := styleOf(t, p, " 23  23 ", " 23  23 "); got.Ink != color.Color(ansi.BrightBlack) || got.Ground != nil {
		t.Errorf("the numbers are %v", got)
	}

	light, err := theme.Choose(theme.Light, "latte", "mocha", theme.Terminal{SchemeKnown: true, SchemeDark: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Content{cart(t), long(t), {Note: Failed()}} {
		p := show(t, c, settings(), 120, 40)
		p.SetTheme(&light)
		for i, l := range p.View().Lines {
			for _, r := range l.Runs() {
				if r.Ground == nil {
					t.Fatalf("line %d has %q on the terminal's own background", i, r.Text)
				}
			}
		}
	}
}

// TestLongLineAsksOnce has the parts of a long line asked for by the first
// frame only, and again when there are others.
func TestLongLineAsksOnce(t *testing.T) {
	c := file(t, "a", "", strings.Repeat("\tword", 2000)+"\n")
	asked := 0
	colors := func(diff.Row) []highlight.Span {
		asked++
		return []highlight.Span{{Start: 0, End: 5, Kind: highlight.Keyword}, {Start: 9000, End: 9005, Kind: highlight.Type}}
	}
	c.Colors = colors
	p := show(t, c, settings(), 100, 20)
	for range 3 {
		p.View()
		p.Page(1)
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	p.SetColors(colors)
	p.View()
	if asked != 2 {
		t.Errorf("with other colors, asked %d times", asked)
	}
	// The second is far into the line.
	on, _ := p.theme.Line(theme.LineAdded, true)
	for range 30 {
		for _, l := range p.View().Lines {
			for _, r := range l.Runs() {
				if r.Ink == on.Code.Type && strings.TrimSpace(r.Text.String()) == "word" {
					return
				}
			}
		}
		p.Page(1)
	}
	t.Error("the second part has no color")
}

// TestCommentColors has the lines around a comment in the color of its range,
// light for a saved one and full for the one the cursor is on or that is being
// written, and its lines on the ground of a range.
func TestCommentColors(t *testing.T) {
	p := show(t, reviewed(t), settings(), 122, 44)
	th := p.theme
	in := th.Plain
	saved, lit := draw.Style{Ink: th.RangeSaved}, draw.Style{Ink: th.Range}
	want := func(row, s string, want draw.Style) {
		t.Helper()
		if got := styleOf(t, p, row, s); got != want {
			t.Errorf("%q is %v, want %v", s, got, want)
		}
	}
	p.goTo(row(t, p.content, "sum := 0"))
	on, _ := th.Line(theme.LineRange, false)
	want("cart.go:42", "╭─ ", saved)
	want("cart.go:42", "comment", draw.Style{Ink: in.Faint, Bold: true})
	want("cart.go:42", " · cart/cart.go:42", draw.Style{Ink: in.Faint})
	want("cart.go:42", "stale", draw.Style{Ink: in.Modified, Bold: true})
	want("cart.go:42", "edit", draw.Style{Ink: in.Faint})
	want("> if it.SKU", "> if it.SKU == sku {", draw.Style{Ink: in.Faint})
	want("Compare them", "Compare them", draw.Style{Ink: in.Text})
	want("for i, it", "╭", draw.Style{Ink: th.RangeSaved, Ground: on.Ground})
	want("return true", " 44 +", draw.Style{Ink: on.Added, Ground: on.Ground})

	p.ToComment("c")
	want("cart.go:42", "╭─ ", lit)
	want("cart.go:42", "comment", draw.Style{Ink: th.Range, Bold: true})
	want("cart.go:42", "edit", draw.Style{Ink: in.Text})
	for _, s := range []string{"cart.go:42", "Compare them", "See the"} {
		want(s, "▎", draw.Style{Ink: in.Text, Bold: true})
	}
	if got := styleOf(t, p, "it.SKU == sku {", " 42 +").Ground; got != on.Ground {
		t.Errorf("the line above the box is on %v, with the cursor on the box", got)
	}
	p.AskDelete(text.Const("d"))
	want("cart.go:42", "d again to delete", draw.Style{Ink: in.Comment, Bold: true})

	p.Write(p.content.Comments[1])
	want("cart.go:41-47", "╭─ ", lit)
	want("cart.go:41-47", "edit", draw.Style{Ink: th.Range, Bold: true})
	want("cart.go:41-47", "save", draw.Style{Ink: in.Text})
	want("for i, it", "╭", draw.Style{Ink: th.Range, Ground: on.Ground})
	p.Done(p.content.Comments)

	p.goTo(row(t, p.content, "sum := 0"))
	p.Stretch()
	p.Down(1)
	band, _ := th.Line(theme.LineRange, true)
	want("sum := 0", "╭", draw.Style{Ink: th.Range, Ground: on.Ground})
	want("for _, it", "╰", draw.Style{Ink: th.Range, Ground: band.Ground})
	p.ClearChoice()
	pressOn(t, p, "sum := 0", false)
	p.Release()
	want("+ comment", " + comment ", draw.Style{Ink: th.Button.Text, Ground: th.Button.Ground, Bold: true})
}

// TestSideColors shows which side of a changed line the cursor is on: that one
// alone has the band, and its number in bold.
func TestSideColors(t *testing.T) {
	p := show(t, colored(t, "cart.go", oldCart, newCart()), splitView(), 168, 40)
	p.goTo(row(t, p.content, "it.Qty"))
	for _, left := range []bool{false, true} {
		if left {
			p.Left()
		}
		old, _ := p.theme.Line(theme.LineDeleted, left)
		now, _ := p.theme.Line(theme.LineAdded, !left)
		if got, want := styleOf(t, p, "it.Qty", " 33 -"), (draw.Style{Ink: old.Deleted, Ground: old.Ground, Bold: left}); got != want {
			t.Errorf("the old number is %v, want %v", got, want)
		}
		if got, want := styleOf(t, p, "it.Qty", " 33 +"), (draw.Style{Ink: now.Added, Ground: now.Ground, Bold: !left}); got != want {
			t.Errorf("the new number is %v, want %v", got, want)
		}
	}
	// A line that is the same on both sides has the band on both.
	p.Down(1)
	band, _ := p.theme.Line(theme.LineSame, true)
	for _, s := range []string{"▎  34   ", "│ 34   "} {
		if l := p.View().Lines[at(t, p, s)]; l.Runs()[1].Ground != band.Ground || l.Runs()[len(l.Runs())-3].Ground != band.Ground {
			t.Errorf("the band is not all along %q", l.Plain())
		}
	}
}
