package listpane

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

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

// shop is a list with every kind of row, not in the order it is shown in.
func shop() []File {
	return []File{
		{Path: ".github/workflows/test.yml", Added: 1, Deleted: 1},
		{Path: "README.md", Added: 55, Deleted: 7},
		{Path: "assets/logo.png", Word: text.Const("binary")},
		{Path: "cart/cart.go", Added: 14, Deleted: 2},
		{Path: "cart/cart_test.go", Kind: Added, Added: 14},
		{Path: "cart/legacy.go", Kind: Deleted, Deleted: 10},
		{Path: "cart/money.go", OldPath: "cart/price.go", Kind: Renamed, Word: text.Const("moved")},
		{Path: "go.mod", Added: 1, Deleted: 1},
		{Path: "internal/price/round.go", Kind: Added, Added: 6},
		{Path: "internal/price/round_test.go", Kind: Added, Added: 1209, Deleted: 0},
		{Path: "scripts/release.sh", Word: text.Const("mode")},
	}
}

func files(paths ...string) []File {
	out := make([]File, len(paths))
	for i, p := range paths {
		out[i] = File{Path: p, Added: i}
	}
	return out
}

// tree is a list beside the diff that has the focus.
func tree(t testing.TB, fs []File, w, h int) *Pane {
	t.Helper()
	p := New(mocha(t))
	p.SetSize(w, h, false)
	p.SetFocused(true)
	p.SetFiles(fs)
	return p
}

func flat(t testing.TB, fs []File, w, h int) *Pane {
	t.Helper()
	p := New(mocha(t))
	p.SetSize(w, h, true)
	p.SetFiles(fs)
	return p
}

// screen is what the list shows, and checks that it is all there.
func screen(t testing.TB, p *Pane) []string {
	t.Helper()
	v := p.View()
	if len(v.Lines) != p.height {
		t.Fatalf("%d lines in a list %d high", len(v.Lines), p.height)
	}
	out := make([]string, len(v.Lines))
	for i, l := range v.Lines {
		if got := p.pen.Widths.StringWidth(l.String()); got != p.width || l.Width() != p.width {
			t.Fatalf("line %d is %d wide and says %d, in a list %d wide: %q", i, got, l.Width(), p.width, l.Plain())
		}
		out[i] = l.Plain()
	}
	return out
}

// place is where s is on the screen.
func place(t testing.TB, p *Pane, s string) (x, y int) {
	t.Helper()
	lines := screen(t, p)
	for y, l := range lines {
		if before, _, ok := strings.Cut(l, s); ok {
			return p.pen.Width(text.Code(before)), y
		}
	}
	t.Fatalf("%q is not in sight:\n%s", s, strings.Join(lines, "\n"))
	return 0, 0
}

func press(t testing.TB, p *Pane, s string) Did {
	t.Helper()
	return p.Press(p.View().Places.At(place(t, p, s)))
}

// at is where the cursor is, and shown the file that is.
func at(p *Pane) string {
	if len(p.rows) == 0 {
		return ""
	}
	if s := p.spot(p.cursor); s.folder != "" {
		return s.folder
	}
	return p.spot(p.cursor).file.Path
}

func want(t testing.TB, p *Pane, after, cursor, shown string) {
	t.Helper()
	f, _ := p.Shown()
	if at(p) != cursor || f.Path != shown {
		t.Errorf("after %s the cursor is on %q and %q is shown, want %q and %q\n%s", after, at(p), f.Path, cursor, shown, strings.Join(screen(t, p), "\n"))
	}
}

func inSight(t testing.TB, p *Pane, after, s string) {
	t.Helper()
	if !slices.ContainsFunc(screen(t, p), func(l string) bool { return strings.Contains(l, s) }) {
		t.Errorf("after %s %q is not in sight:\n%s", after, s, strings.Join(screen(t, p), "\n"))
	}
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

func framed(t testing.TB, p *Pane) string {
	t.Helper()
	screen(t, p)
	lines, _ := draw.Pen{}.Frame(draw.Frame{Title: p.Title()}, p.width+2, p.height+2, p.View().Lines)
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Plain() + "\n")
	}
	return b.String()
}

// TestScreens compares whole lists with those in testdata. The widths are
// those of the frame: beside a diff on a screen of 170 and of 124, the
// narrowest there can be, below the diff, and the popup of a narrow screen.
func TestScreens(t *testing.T) {
	comments := map[string]int{"cart/cart.go": 2, "cart/legacy.go": 1, "internal/price/round_test.go": 12}
	var many []File
	for i := range 40 {
		many = append(many, File{Path: fmt.Sprintf("pkg%d/file%02d.go", i/8, i), Added: i})
	}
	odd := []File{
		{Path: "docs/設計/とても長い名前のファイルをここに置いておく.md", Added: 3},
		{Path: "docs/設計/短い.md", Added: 3},
		{Path: "a\x1b[31m\u202e/b\n.go", Added: 1},
		{Path: "a very/long folder/name that/does not/fit in/the list/x.go", Added: 1},
		{Path: "same", Kind: Deleted, Deleted: 1},
		{Path: "same/same", Kind: Added, Added: 1},
		{Path: "bad\xff.go", Added: 1},
	}
	for _, tt := range []struct {
		name   string
		files  []File
		sizes  [][2]int
		flat   bool
		change func(*Pane)
	}{
		{"tree", shop(), [][2]int{{37, 20}, {27, 20}, {16, 20}}, false, nil},
		{"folded", shop(), [][2]int{{37, 14}, {16, 14}}, false, func(p *Pane) { p.Down(3); p.Fold(); p.Down(1); p.Fold() }},
		{"below", shop(), [][2]int{{124, 8}}, false, func(p *Pane) { p.Down(7) }},
		{"odd", odd, [][2]int{{37, 16}, {24, 16}}, false, nil},
		{"none", nil, [][2]int{{27, 6}}, false, nil},
		{"popup", shop(), [][2]int{{50, 13}}, true, func(p *Pane) { press(t, p, "round_test.go") }},
		{"popup-odd", odd, [][2]int{{50, 9}}, true, nil},
		{"popup-more", many, [][2]int{{50, 12}}, true, func(p *Pane) { p.Down(15) }},
		{"popup-end", many, [][2]int{{50, 12}}, true, func(p *Pane) { p.Down(99) }},
	} {
		for _, s := range tt.sizes {
			t.Run(fmt.Sprintf("%s-%d", tt.name, s[0]), func(t *testing.T) {
				p := tree(t, tt.files, s[0]-2, s[1]-2)
				if tt.flat {
					p = flat(t, tt.files, s[0]-2, s[1]-2)
				}
				p.SetComments(comments)
				if tt.change != nil {
					tt.change(p)
				}
				golden(t, framed(t, p))
			})
		}
	}
}

func TestTitle(t *testing.T) {
	p := New(mocha(t))
	title := func() string { return (draw.Pen{}).Line(p.Title()...).Plain() }
	for _, tt := range []struct {
		do   func()
		want string
	}{
		{func() {}, "Changes"},
		{func() { p.SetFiles(shop()) }, "Changes (11)"},
		{func() { p.SetSize(48, 5, true) }, "files (11)"},
		{func() { p.SetSize(48, 5, false); p.SetTooMany(20431) }, "Changes (20,431)"},
		{func() { p.SetFiles(nil) }, "Changes (0)"},
	} {
		tt.do()
		if got := title(); got != tt.want {
			t.Errorf("the title is %q, want %q", got, tt.want)
		}
	}
}

// TestPlain lists files that nobody told to have changed.
func TestPlain(t *testing.T) {
	p := NewPlain(mocha(t))
	p.SetSize(40, 10, false)
	title := func() string { return (draw.Pen{}).Line(p.Title()...).Plain() }
	if got := title(); got != "Files" {
		t.Errorf("the title is %q before the files are known", got)
	}
	p.Set(Prepare(files("cmd/a.go", "z.go")), 0)
	p.SetComments(map[string]int{"cmd/a.go": 2, "gone.go": 1})
	if got := title(); got != "Files (2)" {
		t.Errorf("the title is %q", got)
	}
	got := strings.Join(screen(t, p), "\n")
	for _, s := range []string{"M ", "+", "-"} {
		if strings.Contains(got, s) {
			t.Errorf("%q is in the list of files that did not change:\n%s", s, got)
		}
	}
	inSight(t, p, "comments", "●2")
	if !p.Has("z.go") || p.Has("cmd") || p.Has("gone.go") {
		t.Error("the list does not know its files")
	}
	p.Set(Prepare(files("a.go")), 1999)
	if got := title(); got != "Files (1 of 2,000)" {
		t.Errorf("the title is %q", got)
	}
}

// TestOrder has folders before the files at the top, a folder next to those in
// it, and capital letters among the small ones.
func TestOrder(t *testing.T) {
	p := tree(t, files("b.go", "README.md", "go.mod", "a/z.go", "a/B.go", "a/a.go", "a-b/x", "a/b/x", "A/x", "Zoo/x", "same", "same/x", "c/X.go", "c/x.go"), 40, 30)
	var got []string
	for r := range p.rows {
		s := p.spot(r)
		if s.folder != "" {
			got = append(got, s.folder)
		} else {
			got = append(got, "  "+s.file.Path)
		}
	}
	want := []string{"a-b/", "  a-b/x", "A/", "  A/x", "a/", "  a/a.go", "  a/B.go", "  a/z.go", "a/b/", "  a/b/x",
		"c/", "  c/X.go", "  c/x.go", "same/", "  same/x", "Zoo/", "  Zoo/x", "  b.go", "  go.mod", "  README.md", "  same"}
	if !slices.Equal(got, want) {
		t.Errorf("the rows are %q\nwant %q", got, want)
	}
}

func styleOf(t *testing.T, p *Pane, row, s string) draw.Style {
	t.Helper()
	_, y := place(t, p, row)
	for _, r := range p.View().Lines[y].Runs() {
		if strings.Contains(r.Text.String(), s) {
			return r.Style
		}
	}
	t.Fatalf("%q is not in the row of %q", s, row)
	return draw.Style{}
}

func TestColors(t *testing.T) {
	p := tree(t, shop(), 60, 20)
	p.SetComments(map[string]int{"cart/cart.go": 2})
	in, on := p.theme.Plain, p.theme.Selected
	check := func(what, row, s string, want draw.Style) {
		t.Helper()
		if got := styleOf(t, p, row, s); got != want {
			t.Errorf("%s: %q is %v, want %v", what, s, got, want)
		}
	}
	check("a folder", "cart/", "cart/", draw.Style{Ink: in.Text, Bold: true})
	check("its sign", "cart/", "▾", draw.Style{Ink: in.Faint})
	check("a changed file", "cart.go", "M", draw.Style{Ink: in.Modified, Bold: true})
	check("a new file", "cart_test.go", "A", draw.Style{Ink: in.Added, Bold: true})
	check("a deleted file", "legacy.go", "D", draw.Style{Ink: in.Deleted, Bold: true})
	check("a renamed file", "money.go", "R", draw.Style{Ink: in.Modified, Bold: true})
	check("a name", "cart.go", "cart.go", draw.Style{Ink: in.Text})
	check("comments", "cart.go", "●2", draw.Style{Ink: in.Comment, Bold: true})
	check("lines added", "cart.go", "+14", draw.Style{Ink: in.Added})
	check("lines deleted", "cart.go", "-2", draw.Style{Ink: in.Deleted})
	check("a word", "logo.png", "binary", draw.Style{Ink: in.Faint})

	// The row of the cursor, on the file that is shown.
	check("the cursor", "test.yml", "test.yml", draw.Style{Ink: on.Text, Ground: on.Ground, Bold: true})
	check("the cursor", "test.yml", "+1", draw.Style{Ink: on.Added, Ground: on.Ground})
	// The cursor on a folder is apart from the file that is shown.
	p.Down(-1)
	check("the cursor", ".github", ".github/workflows/", draw.Style{Ink: on.Text, Ground: on.Ground, Bold: true})
	check("the file shown", "test.yml", "test.yml", draw.Style{Ink: in.Text, Bold: true})
	// Without the focus only the file shown stands out.
	p.SetFocused(false)
	check("the cursor without the focus", ".github", ".github/workflows/", draw.Style{Ink: in.Text, Bold: true})
	check("the file shown", "test.yml", "test.yml", draw.Style{Ink: on.Text, Ground: on.Ground, Bold: true})
	// In a folded folder, that stands for it.
	p.Fold()
	check("the folder with the file shown", ".github", ".github/workflows/", draw.Style{Ink: on.Text, Ground: on.Ground, Bold: true})

	p.SetSize(60, 20, true)
	press(t, p, "cart/cart.go")
	check("the mark in the popup", "cart/cart.go", "▎", draw.Style{Ink: on.Frame, Ground: on.Ground, Bold: true})
	check("the path", "cart/cart.go", "cart/cart.go", draw.Style{Ink: on.Text, Ground: on.Ground, Bold: true})
	check("what is waited for", "cart/cart.go", "tap", draw.Style{Ink: on.Comment, Ground: on.Ground})
}

// TestGround paints every cell when the theme is for the other background than
// the terminal has.
func TestGround(t *testing.T) {
	light, err := theme.Choose(theme.Light, "latte", "mocha", theme.Terminal{SchemeKnown: true, SchemeDark: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []int{5, 30} {
		for _, isFlat := range []bool{false, true} {
			p := tree(t, shop(), 40, h)
			p.SetSize(40, h, isFlat)
			p.SetTheme(&light)
			p.SetComments(map[string]int{"cart/cart.go": 1})
			for i, l := range p.View().Lines {
				for _, r := range l.Runs() {
					if r.Ground == nil {
						t.Fatalf("line %d has %q on the terminal's own background", i, r.Text)
					}
				}
			}
		}
	}
}

// TestCounts has the name cut before the counts, whatever it is made of.
func TestCounts(t *testing.T) {
	long := strings.Repeat("とても長い", 30) + ".go"
	fs := []File{{Path: long, Added: 120, Deleted: 45}, {Path: "a/" + long, Added: 120, Deleted: 45}}
	for w := 20; w < 60; w++ {
		for _, pen := range []draw.Pen{{}, {Widths: ansi.GraphemeWidth}} {
			p := tree(t, fs, w, 5)
			p.SetPen(pen)
			p.SetComments(map[string]int{long: 3, "a/" + long: 3})
			for _, isFlat := range []bool{false, true} {
				p.SetSize(w, 5, isFlat)
				n := 0
				for _, l := range screen(t, p) {
					if strings.Contains(l, "…") && strings.Contains(l, " ●3 +120 -45") {
						n++
					}
				}
				if n != 2 {
					t.Fatalf("%d wide, %d rows with their counts:\n%s", w, n, strings.Join(screen(t, p), "\n"))
				}
			}
		}
	}
}

// withIgnored has ignored files and folders: one that is closed, one that is
// open and has another in it, and an open one with nothing in it.
func withIgnored() *Prepared {
	fs := files("src/a.go", "README.md", "zoo/z.go")
	for _, p := range []string{"node_modules/b.js", "src/x.log", "y.log"} {
		fs = append(fs, File{Path: p, Ignored: true})
	}
	return Prepare(fs, Folder{Path: "node_modules/", Open: true}, Folder{Path: "node_modules/own/"}, Folder{Path: "void/", Open: true}, Folder{Path: "build/"})
}

func TestIgnored(t *testing.T) {
	t.Parallel()
	p := NewPlain(mocha(t))
	p.SetSize(40, 14, false)
	p.SetFocused(true)
	p.Set(withIgnored(), 0)
	want := []string{" ▸ build/", " ▾ node_modules/", "     b.js", " ▸ node_modules/own/", " ▾ src/", "     a.go", "     x.log", " ▾ void/", " ▾ zoo/", "     z.go", "   README.md", "   y.log"}
	var got []string
	for _, l := range screen(t, p) {
		if l = strings.TrimRight(l, " │█"); l != "" {
			got = append(got, l)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("the rows are\n%s", strings.Join(got, "\n"))
	}
	for i := range got {
		if strings.Join(strings.Fields(got[i]), " ") != strings.Join(strings.Fields(want[i]), " ") {
			t.Errorf("row %d is %q, want %q", i, got[i], want[i])
		}
	}
	if s := draw.Line(p.pen.Line(p.Title()...)).Plain(); s != "Files (3)" {
		t.Errorf("the title is %q", s)
	}
	faint := p.theme.Plain.Faint
	for row, dim := range map[string]bool{"build/": true, "b.js": true, "x.log": true, "src/": false, "z.go": false} {
		if is := styleOf(t, p, row, row).Ink == faint; is != dim {
			t.Errorf("%s is dim: %v", row, is)
		}
	}
	asks := func(what string, want Folder) {
		t.Helper()
		if got, ok := p.Asked(); got != want || ok != (want != Folder{}) {
			t.Errorf("%s: asked for %+v, %v", what, got, ok)
		}
		if _, again := p.Asked(); again {
			t.Errorf("%s: asked twice", what)
		}
	}
	p.Down(-20)
	asks("a move", Folder{})
	if !p.OnFolder() || p.Fold() {
		t.Error("a closed folder can be closed")
	}
	p.Unfold()
	asks("right on a closed one", Folder{"build/", true})
	press(t, p, "node_modules/own/")
	asks("a press on a closed one", Folder{"node_modules/own/", true})
	p.ShowFile("node_modules/b.js")
	p.Fold()
	asks("left in an open one", Folder{"node_modules/", false})
	p.Set(Prepare(files("src/a.go", "README.md"), Folder{Path: "node_modules/"}), 0)
	if p.spot(p.cursor).folder != "node_modules/" {
		t.Errorf("after it is closed the cursor is on %+v", p.spot(p.cursor))
	}

	// The popup has no folders but these.
	p.SetSize(40, 14, true)
	p.Set(withIgnored(), 0)
	if p.Rows() != 6+4 {
		t.Errorf("the popup has %d rows", p.Rows())
	}
	if press(t, p, "build/") != Waits {
		t.Error("one press opens a folder")
	}
	inSight(t, p, "one press", "tap again to open")
	if press(t, p, "build/") != Toggled {
		t.Error("the second does not")
	}
	asks("two presses", Folder{"build/", true})

	// There can be nothing else.
	p = NewPlain(mocha(t))
	p.SetSize(40, 14, false)
	p.Set(Prepare(nil, Folder{Path: "build/"}), 0)
	p.Down(1)
	p.Enter()
	asks("enter with nothing else", Folder{"build/", true})
	if _, ok := p.Shown(); ok {
		t.Error("a folder is shown as a file")
	}
}
