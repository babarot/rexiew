package diffpane

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

var update = flag.Bool("update", false, "rewrite the screens in testdata")

func mocha(t testing.TB) *theme.Theme {
	t.Helper()
	th, err := theme.Choose(theme.Dark, "latte", "mocha", theme.Terminal{})
	if err != nil {
		t.Fatal(err)
	}
	return &th
}

func settings() config.Diff { return config.Default().Diff }

// prepared is a file with two versions, made ready as the program does it.
func prepared(t testing.TB, name, old, now string) (*changes.Text, *changes.Colors) {
	t.Helper()
	version := func(s string) git.Version { return git.Version{ID: s, Content: git.Content{Text: s}} }
	// Deleted only tells that the old version has lines to color.
	f := changes.File{File: git.File{Path: name, Old: version(old), New: version(now)}, Deleted: 1}
	p := changes.NewPreparer(highlight.New(), slog.New(slog.DiscardHandler))
	lines, err := p.Text(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	colors, err := p.Colors(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	return lines, colors
}

// file is the content for two versions of a text, without colors.
func file(t testing.TB, name, old, now string) Content {
	t.Helper()
	c := colored(t, name, old, now)
	c.Colors = nil
	return c
}

func colored(t testing.TB, name, old, now string) Content {
	t.Helper()
	lines, colors := prepared(t, name, old, now)
	return Content{Name: text.Name(name), Diff: &lines.Diff, Hunks: lines.Hunks, Pair: lines.Pair, Words: lines.Words, Colors: colors.Row}
}

// show is a pane of a size with a file in it.
func show(t testing.TB, c Content, s config.Diff, w, h int) *Pane {
	t.Helper()
	p := New(mocha(t), s)
	p.SetSize(w, h, w < 80)
	p.Show(c, Place{})
	return p
}

// lines are n numbered lines, but for those that with has another text for.
func numbered(n int, with map[int]string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if s, ok := with[i]; ok {
			b.WriteString(s)
			continue
		}
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

// screen is what the pane shows, and checks that it is all there.
func screen(t testing.TB, p *Pane) []string {
	t.Helper()
	v := p.View()
	if len(v.Lines) != p.height {
		t.Fatalf("%d lines in a pane %d high", len(v.Lines), p.height)
	}
	out := make([]string, len(v.Lines))
	for i, l := range v.Lines {
		if got := p.pen.Widths.StringWidth(l.String()); got != p.width || l.Width() != p.width {
			t.Fatalf("line %d is %d wide and says %d, in a pane %d wide: %q", i, got, l.Width(), p.width, l.Plain())
		}
		out[i] = l.Plain()
	}
	return out
}

// marked is the line the mark of the cursor is on, or "" when it is not in
// sight.
func marked(t testing.TB, p *Pane) string {
	t.Helper()
	for _, l := range screen(t, p) {
		if strings.HasPrefix(l, "▎") {
			return strings.Join(strings.Fields(strings.TrimRight(l, "↑↓█│ ")), " ")
		}
	}
	return ""
}

func wantMarked(t testing.TB, p *Pane, after, want string) {
	t.Helper()
	if got := marked(t, p); got != "▎ "+want {
		t.Errorf("after %s the cursor is on %q, want %q\n%s", after, got, "▎ "+want, strings.Join(screen(t, p), "\n"))
	}
}

// at is the row of the pane that shows s.
func at(t testing.TB, p *Pane, s string) int {
	t.Helper()
	for y, l := range screen(t, p) {
		if strings.Contains(l, s) {
			return y
		}
	}
	t.Fatalf("%q is not in sight:\n%s", s, strings.Join(screen(t, p), "\n"))
	return -1
}

func press(t testing.TB, p *Pane, x int, s string) Pressed {
	t.Helper()
	return p.Press(p.View().Places.At(x, at(t, p, s)), false)
}

const oldCart = `// Package cart is a shopping cart.
package cart

import (
	"errors"
	"slices"
)

// ErrEmpty is returned for a cart with nothing in it.
var ErrEmpty = errors.New("cart: empty")

// Item is something to buy.
type Item struct {
	SKU   string
	Name  string // 名前
	Price int
	Qty   int
}

// Cart holds the items to buy.
type Cart struct{ items []Item }

// Add puts an item into the cart.
func (c *Cart) Add(it Item) { c.items = append(c.items, it) }

// Total adds up the prices of the items.
func (c *Cart) Total() (int, error) {
	if len(c.items) == 0 {
		return 0, ErrEmpty
	}
	sum := 0
	for _, it := range c.items {
		sum += it.Price
	}
	return sum, nil
}

// Clear takes everything out.
func (c *Cart) Clear() { c.items = nil }

// Len is how many kinds of item there are.
func (c *Cart) Len() int { return len(c.items) }
`

func newCart() string {
	s := strings.Replace(oldCart, "adds up the prices of the items.", "adds up the price times the quantity of each item, before any discount. カートが空のときは ErrEmpty を返すので、呼び出す側で確かめること。", 1)
	s = strings.Replace(s, "sum += it.Price\n", "sum += it.Price * it.Qty\n", 1)
	s = strings.Replace(s, "\n// Clear takes", `
// Remove takes the item with the SKU out of the cart. It reports whether
// the cart had the item.
func (c *Cart) Remove(sku string) bool {
	for i, it := range c.items {
		if it.SKU == sku {
			c.items = append(c.items[:i], c.items[i+1:]...)
			return true
		}
	}
	return false
}

// Clear takes`, 1)
	return s
}

func cart(t testing.TB) Content { return file(t, "cart/cart.go", oldCart, newCart()) }

// TestScreens compares whole panes with those in testdata, in the frame of
// the wide form.
func TestScreens(t *testing.T) {
	with := func(change func(*config.Diff)) config.Diff {
		s := settings()
		change(&s)
		return s
	}
	split := with(func(s *config.Diff) { s.View = config.ViewSplit })
	noWrap := with(func(s *config.Diff) { s.Wrap = false })
	readme := file(t, "README.md", numbered(400, nil), numbered(400, map[int]string{
		60: "日本語の長い行。" + strings.Repeat("カートの中身を確かめる。", 12) + "\n", 61: "", 390: "line 390\nadded\n",
	}))
	for _, tt := range []struct {
		name     string
		content  Content
		settings config.Diff
		widths   []int
		height   int
		do       func(*Pane)
	}{
		{"unified", cart(t), settings(), []int{170, 124, 50}, 40, nil},
		{"split", cart(t), split, []int{170, 124}, 34, nil},
		{"nowrap", cart(t), noWrap, []int{124, 50}, 32, func(p *Pane) { p.Right() }},
		{"nowrap-split", cart(t), noWrapSplit(noWrap), []int{170}, 32, nil},
		{"bars-for-signs", cart(t), with(func(s *config.Diff) { s.Signs = false }), []int{124}, 32, nil},
		{"opened", cart(t), settings(), []int{124, 50}, 30, func(p *Pane) { p.Start(); p.OpenFold(); p.Down(6) }},
		{"scrolled", readme, settings(), []int{124, 50}, 16, func(p *Pane) { p.NextChange() }},
		{"deleted", deleted(file(t, "cart/legacy.go", "package cart\n\nvar x = 1\n", "")), settings(), []int{124, 50}, 8, nil},
		{"endings", endings(t), settings(), []int{124, 50}, 14, nil},
		{"endings-split", endings(t), split, []int{170}, 10, nil},
		{"endings-nowrap", file(t, "a.txt", strings.Repeat("long ", 25)+"\r\nb", strings.Repeat("long ", 25)+"\nb\n"), noWrap, []int{124}, 6, func(p *Pane) { p.Right(); p.Right(); p.Right() }},
		{"submodule", file(t, "vendor/lib", "Subproject commit 8d0e4b7\n", "Subproject commit 5c1a9e2\n"), settings(), []int{124, 50}, 8, nil},
	} {
		for _, w := range tt.widths {
			t.Run(fmt.Sprintf("%s-%d", tt.name, w), func(t *testing.T) {
				h, narrow := tt.height, w < 80
				if !narrow {
					w -= 2
				}
				p := show(t, tt.content, tt.settings, w, h)
				if tt.do != nil {
					tt.do(p)
				}
				golden(t, framed(t, p))
			})
		}
	}
}

// endings is a file that lost "\r\n" at two lines, of which one is changed
// too, and got a newline at its end.
func endings(t testing.TB) Content {
	return file(t, "notes.txt",
		"# Notes\n\nwritten on one system\r\nread on another\r\nno longer\nthe same\nthe last line",
		"# Notes\n\nwritten on one system\nread on many others\nno longer\nthe same\nthe last line\n")
}

func noWrapSplit(s config.Diff) config.Diff {
	s.View = config.ViewSplit
	return s
}

func deleted(c Content) Content {
	c.Deleted = true
	return c
}

// framed is the pane as the screen will put it. The narrow form has no frame,
// so the end of its lines is marked.
func framed(t *testing.T, p *Pane) string {
	t.Helper()
	screen(t, p)
	lines := p.View().Lines
	end := "¦\n"
	if !p.narrow {
		edge := draw.Style{Ink: p.theme.Plain.Frame}
		lines, _ = draw.Pen{}.Frame(draw.Frame{Edge: edge, Title: p.Title()}, p.width+2, p.height+2, lines)
		end = "\n"
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Plain() + end)
	}
	return b.String()
}

func golden(t *testing.T, got string) {
	t.Helper()
	path := filepath.Join("testdata", filepath.Base(t.Name())+".txt")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the screen is not that of %s; look at it, and run go test -update to take it.\ngot:\n%swant:\n%s", path, got, want)
	}
}

// TestNotes shows what stands in place of the lines.
func TestNotes(t *testing.T) {
	long := text.Code("fatal: unable to read tree 5c1a9e2f0b8d7c6a5e4f3a2b1c0d9e8f7a6b5c4d")
	notes := []struct {
		name string
		c    Content
	}{
		{"empty", file(t, "a", "", "")},
		{"binary", Content{Note: Binary(12_400, 15_100)}},
		{"new binary", Content{Note: Binary(-1, 1)}},
		{"large", Content{Note: TooLarge(3_200_000, 0, 2_000_000, 50_000)}},
		{"many lines", Content{Note: TooLarge(120_000, 60_000, 2_000_000, 50_000)}},
		{"mode", Content{Note: ModeChanged(text.Code("100644"), text.Code("100755"))}},
		{"moved", Content{Note: Moved(text.Name("cart/price.go"), text.Name("cart/money.go"))}},
		{"failed", Content{Note: Failed(long)}},
	}
	for _, w := range []int{122, 50} {
		t.Run(fmt.Sprintf("notes-%d", w), func(t *testing.T) {
			var b strings.Builder
			for _, n := range notes {
				p := show(t, n.c, settings(), w, 9)
				fmt.Fprintf(&b, "%s:\n", n.name)
				for _, l := range screen(t, p) {
					b.WriteString(strings.TrimRight(l, " ") + "\n")
				}
				if len(p.View().Places) > 0 {
					t.Errorf("%s: there is something to press", n.name)
				}
			}
			golden(t, b.String())
		})
	}
}

func TestSize(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 bytes", 1: "1 byte", 999: "999 bytes", 1000: "1 KB", 12_400: "12.4 KB", 999_949: "999.9 KB",
		999_950: "1 MB", 2_000_000: "2 MB", 3_200_000_000: "3.2 GB",
	} {
		if got := size(n).String(); got != want {
			t.Errorf("size(%d) = %q, want %q", n, got, want)
		}
	}
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 20431: "20,431", 1234567: "1,234,567"} {
		if got := draw.Grouped(n).String(); got != want {
			t.Errorf("draw.Grouped(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestTitle(t *testing.T) {
	a, b := text.Name("a.go"), text.Name("b.go")
	d := diff.Compare("x\n", "y\nz\n")
	for _, tt := range []struct {
		c    Content
		want string
	}{
		{Content{Name: b, Diff: d}, "b.go  +2 -1"},
		{Content{Name: b, From: a, Diff: d}, "a.go → b.go  +2 -1"},
		{Content{Name: b, From: a, Note: Moved(a, b)}, "a.go → b.go"},
		{Content{Name: a, Deleted: true, Diff: diff.Compare("x\n", "")}, "a.go  deleted -1"},
		{Content{Name: a, Note: Binary(1, 2)}, "a.go"},
	} {
		p := show(t, tt.c, settings(), 80, 5)
		if got := (draw.Pen{}).Line(p.Title()...).Plain(); got != tt.want {
			t.Errorf("title = %q, want %q", got, tt.want)
		}
	}
}
