package mdrow

import (
	"context"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// TestRow draws all rows of a text on both grounds: what is said stays what it
// is, on the ground it is given, and the colors of code are where the words are.
func TestRow(t *testing.T) {
	src := "# Title\n\nSome `code` and **more** and [a link](http://example.com).\n\n> said\n\n- item\n\n```go\n\tfunc 日本() { return \"\x1b\" } // " +
		strings.Repeat("long ", 30) + "\n```\n"
	doc, err := markdown.Parse(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	hl := highlight.New()
	for _, mode := range []string{theme.Dark, theme.Light} {
		th, err := theme.Choose(mode, "latte", "mocha", theme.Terminal{})
		if err != nil {
			t.Fatal(err)
		}
		for _, width := range []int{8, 40, 200} {
			rows := Layout(doc, width, true, draw.Pen{})
			inks := map[string]draw.Style{}
			for n := range doc.Blocks {
				b := &doc.Blocks[n]
				p := Painter{Theme: &th, Code: func(i int) highlight.Lines {
					l, _ := hl.Code(context.Background(), b.Code[i].Lang, b.Code[i].Text)
					return l
				}}
				for _, r := range rows.Of(n) {
					l := p.Row(b, r, th.Plain)
					var want, got strings.Builder
					for _, run := range r.Runs {
						want.WriteString(run.Text.String())
					}
					for _, run := range l.Runs() {
						got.WriteString(run.Text.String())
						inks[strings.TrimSpace(run.Text.String())] = run.Style
					}
					if got.String() != want.String() || l.Width() > width {
						t.Errorf("%q is drawn as %q, %d wide of %d", want.String(), got.String(), l.Width(), width)
					}
				}
			}
			if width < 200 {
				continue
			}
			for s, want := range map[string]any{"func": th.Plain.Code.Keyword, "return": th.Plain.Code.Keyword, "日本": th.Plain.Code.Function,
				"code": th.CodeSpan.Text, "a link": th.Plain.Heading, "said": th.Plain.Faint} {
				if got, ok := inks[s]; !ok || got.Ink != want {
					t.Errorf("%q is %+v, want %v", s, got, want)
				}
			}
			if !inks["more"].Bold {
				t.Error("what is bold is not")
			}
		}
	}
}

// TestRowAt goes from the lines of a block to its rows and back.
func TestRowAt(t *testing.T) {
	b := &markdown.Block{First: 10, Last: 19}
	for _, rows := range []int{1, 2, 10, 500} {
		last := 0
		for line := b.First; line <= b.Last; line++ {
			at := RowAt(b, line, rows)
			if at < last || at >= rows {
				t.Errorf("line %d is at row %d of %d", line, at, rows)
			}
			last = at
			if rows >= 10 && LineAt(b, at, rows) != line {
				t.Errorf("line %d comes back as %d", line, LineAt(b, at, rows))
			}
		}
		if RowAt(b, 1, rows) != 0 || RowAt(b, 99, rows) != rows-1 {
			t.Errorf("lines outside of the block are outside of its %d rows", rows)
		}
	}
}
