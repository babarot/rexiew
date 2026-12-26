package listpane

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/tui/draw"
)

func TestMove(t *testing.T) {
	p := tree(t, files("a/1", "a/2", "b/3", "top"), 30, 20)
	want(t, p, "the start", "a/1", "a/1")
	p.Down(1)
	want(t, p, "down", "a/2", "a/2")
	p.Down(1)
	want(t, p, "down onto a folder", "b/", "a/2")
	if !p.OnFolder() {
		t.Error("the cursor is not said to be on a folder")
	}
	p.Down(2)
	want(t, p, "down over a file", "top", "top")
	p.Down(1)
	want(t, p, "down at the end", "top", "top")
	p.Down(-99)
	want(t, p, "up to the start", "a/", "top")
}

func TestPages(t *testing.T) {
	var paths []string
	for i := range 100 {
		paths = append(paths, fmt.Sprintf("%03d", i))
	}
	p := tree(t, files(paths...), 30, 10)
	for _, tt := range []struct {
		what string
		do   func()
		want string
	}{
		{"a page", func() { p.Page(1) }, "010"},
		{"half a page", func() { p.HalfPage(1) }, "015"},
		{"a page up", func() { p.Page(-1) }, "005"},
		{"half a page up", func() { p.HalfPage(-1) }, "000"},
		{"a page up at the start", func() { p.Page(-1) }, "000"},
		{"many pages", func() { p.Page(50) }, "099"},
	} {
		tt.do()
		want(t, p, tt.what, tt.want, tt.want)
		inSight(t, p, tt.what, "M "+tt.want)
	}
}

func TestFold(t *testing.T) {
	p := tree(t, files("a/1", "a/2", "b/3", "top"), 30, 20)
	p.Down(1)
	if p.Unfold() {
		t.Error("a file was unfolded")
	}
	if !p.Fold() {
		t.Error("the folder of a file was not folded")
	}
	want(t, p, "folding from a file", "a/", "a/2")
	if p.Rows() != 4 {
		t.Errorf("%d rows are left", p.Rows())
	}
	if p.Fold() {
		t.Error("a folded folder was folded again")
	}
	p.Down(1)
	want(t, p, "down past a folded folder", "b/", "a/2")
	p.Down(-1)
	if got := p.Enter(); got != Toggled || p.Rows() != 6 {
		t.Errorf("enter did %v, and there are %d rows", got, p.Rows())
	}
	p.Fold()
	if !p.Unfold() || p.Rows() != 6 {
		t.Error("the folder was not unfolded")
	}
	p.Down(99)
	if p.Fold() || p.Unfold() {
		t.Error("a file at the top was folded")
	}
	if got := p.Enter(); got != Showed {
		t.Errorf("enter on a file did %v", got)
	}
}

// TestNextFile goes through the files in the order of the list and round
// again, also those that are folded away.
func TestNextFile(t *testing.T) {
	p := tree(t, files("top", "b/3", "b/4", "a/1"), 30, 3)
	p.Down(1)
	p.Fold() // b
	want(t, p, "folding", "b/", "a/1")
	for _, w := range [][2]string{{"b/", "b/3"}, {"b/", "b/4"}, {"top", "top"}, {"a/1", "a/1"}} {
		if !p.NextFile() {
			t.Error("there is no next file")
		}
		want(t, p, "the next file", w[0], w[1])
		inSight(t, p, "the next file", strings.TrimPrefix(w[0], "a/"))
	}
	p.PrevFile()
	want(t, p, "the file before the first", "top", "top")
	p.PrevFile()
	want(t, p, "the file before", "b/", "b/4")

	if one := tree(t, files("a"), 30, 3); one.NextFile() || one.PrevFile() {
		t.Error("a single file has another")
	}
	if none := tree(t, nil, 30, 3); none.NextFile() || none.Fold() || none.Enter() != Nothing {
		t.Error("an empty list did something")
	}
}

func TestPress(t *testing.T) {
	p := tree(t, shop(), 40, 20)
	p.SetFocused(false)
	if got := press(t, p, "legacy.go"); got != Showed {
		t.Errorf("a press on a file did %v", got)
	}
	want(t, p, "a press on a file", "cart/legacy.go", "cart/legacy.go")
	if got := press(t, p, "cart/"); got != Toggled {
		t.Errorf("a press on a folder did %v", got)
	}
	want(t, p, "a press on a folder", "cart/", "cart/legacy.go")
	if strings.Contains(strings.Join(screen(t, p), "\n"), "legacy") {
		t.Error("the folder is not folded")
	}
	press(t, p, "cart/")
	inSight(t, p, "another press", "legacy.go")
	if got := p.Press(p.View().Places.At(3, 19)); got != Nothing {
		t.Errorf("a press below the list did %v", got)
	}
	want(t, p, "a press below the list", "cart/", "cart/legacy.go")

	// The whole width of a row can be pressed.
	_, y := place(t, p, "go.mod")
	for _, x := range []int{0, 20, 38} {
		p.Down(-99)
		p.Press(p.View().Places.At(x, y))
		want(t, p, "a press beside the name", "go.mod", "go.mod")
	}
}

// TestPressStaysPut has the rows where they were under the mouse, and so the
// second press of two on the same one, when the list was scrolled and has no
// focus.
func TestPressStaysPut(t *testing.T) {
	var paths []string
	for i := range 60 {
		paths = append(paths, fmt.Sprintf("%d/%02d", i/6, i))
	}
	p := tree(t, files(paths...), 30, 10)
	p.SetFocused(false)
	p.Scroll(30)
	_, y := place(t, p, "▾ 5/")
	for range 2 {
		press(t, p, " 5/")
		p.SetFocused(true)
		if _, now := place(t, p, " 5/"); now != y {
			t.Errorf("the folder went from row %d to %d", y, now)
		}
	}
}

// TestPressAfterChange has a press on what was drawn before the list changed.
func TestPressAfterChange(t *testing.T) {
	p := tree(t, files("a/1", "b/2", "c/3"), 30, 10)
	hit := p.View().Places.At(5, 3) // b/2
	folder := p.View().Places.At(5, 2)
	p.SetFiles(files("0/0", "a/1", "b/2", "c/3"))
	p.Press(hit)
	want(t, p, "a press", "b/2", "b/2")
	p.SetFiles(files("a/1", "c/3"))
	before := at(p)
	if p.Press(hit) != Nothing || p.Press(folder) != Nothing || at(p) != before {
		t.Error("a press reached what is gone")
	}
}

func TestScroll(t *testing.T) {
	p := tree(t, shop(), 40, 6)
	p.Scroll(4)
	want(t, p, "the wheel", ".github/workflows/test.yml", ".github/workflows/test.yml")
	if p.sight.Top != 4 {
		t.Errorf("the wheel scrolled to %d", p.sight.Top)
	}
	p.SetFiles(shop()[:10]) // the cursor stays out of sight
	p.SetFiles(shop())
	if p.sight.Top != 4 {
		t.Errorf("a new list scrolled to %d", p.sight.Top)
	}
	p.Down(1)
	if p.sight.Top > 2 {
		t.Errorf("a key left the cursor out of sight, at %d", p.sight.Top)
	}
	p.Scroll(99)
	if want := len(p.rows) - 6; p.sight.Top != want {
		t.Errorf("scrolled to %d, past %d", p.sight.Top, want)
	}

	bar := func(y int) { p.Press(p.View().Places.At(39, y)) }
	bar(0)
	if want := len(p.rows) - 7; p.sight.Top != want {
		t.Errorf("the arrow scrolled to %d, want %d", p.sight.Top, want)
	}
	cursor := at(p)
	bar(1)
	if p.sight.Top != 0 || at(p) != cursor {
		t.Errorf("the track scrolled to %d, with the cursor on %s", p.sight.Top, at(p))
	}
}

// TestSightWithoutFocus has the file that is shown in sight and not the cursor.
func TestSightWithoutFocus(t *testing.T) {
	p := tree(t, shop(), 40, 5)
	p.Down(99)
	p.Down(-99) // the cursor is at the first folder, and the last file is shown
	inSight(t, p, "going up", ".github")
	p.SetFocused(false)
	inSight(t, p, "leaving the list", "README.md")
	p.SetFocused(true)
	inSight(t, p, "coming back", ".github")
	p.SetSize(40, 4, false)
	inSight(t, p, "another height", ".github")
}

func TestPopup(t *testing.T) {
	p := flat(t, shop(), 48, 22)
	first := ".github/workflows/test.yml"
	want(t, p, "opening", first, first)
	p.Down(2)
	want(t, p, "moving", "cart/cart.go", first)
	if got := p.Enter(); got != Showed {
		t.Errorf("enter did %v", got)
	}
	want(t, p, "enter", "cart/cart.go", "cart/cart.go")

	// One press is enough, on the name and on the folder below it.
	if got := press(t, p, "round_test.go"); got != Showed {
		t.Errorf("a press on a name did %v", got)
	}
	want(t, p, "a press on a name", "internal/price/round_test.go", "internal/price/round_test.go")
	x, y := place(t, p, "legacy.go")
	if got := p.Press(p.View().Places.At(x, y+1)); got != Showed {
		t.Errorf("a press on a folder below a name did %v", got)
	}
	want(t, p, "a press below a name", "cart/legacy.go", "cart/legacy.go")
	if got := p.Press(draw.Hit{}); got != Nothing {
		t.Errorf("a press beside the files did %v", got)
	}
	if p.Fold() || p.Unfold() || p.OnFolder() {
		t.Error("there are folders in the popup")
	}
}

// TestForms keeps what is folded, and the file, when the screen gets narrow and
// wide again.
func TestForms(t *testing.T) {
	p := tree(t, shop(), 40, 20)
	press(t, p, "go.mod")
	press(t, p, "cart/")
	rows := p.Rows()
	p.SetSize(48, 22, true)
	want(t, p, "getting narrow", "go.mod", "go.mod")
	p.SetSize(40, 20, false)
	want(t, p, "getting wide", "go.mod", "go.mod")
	if p.Rows() != rows {
		t.Errorf("%d rows, before %d", p.Rows(), rows)
	}
}

// TestRoom has as many files in sight as there is room for with two rows each, and
// the chosen one among them.
func TestRoom(t *testing.T) {
	t.Parallel()
	fs := files("a", "b", "c", "d", "e", "f")
	for h, want := range []int{0, 1, 1, 1, 1, 2, 2, 3, 3, 4, 4, 5, 6} {
		p := flat(t, fs, 30, h)
		if got := len(p.View().Places); got != want {
			t.Errorf("%d files in %d rows, not %d", got, h, want)
		}
		if p.Rows() != 2*len(fs) {
			t.Errorf("the list takes %d rows", p.Rows())
		}
		for range fs {
			if lines := screen(t, p); h > 0 && !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "▎") }) {
				t.Errorf("%q is not in sight in %d rows", at(p), h)
			}
			p.Down(1)
		}
	}
}

// TestBeside tells which files the next and the previous one are.
func TestBeside(t *testing.T) {
	t.Parallel()
	p := flat(t, files("a", "b", "c"), 30, 5)
	for _, want := range []struct {
		at         int
		prev, next string
	}{{1, "c", "b"}, {2, "a", "c"}, {3, "b", "a"}, {1, "c", "b"}} {
		prev, next := p.Beside()
		if at, n := p.At(); at != want.at || n != 3 || prev.Path != want.prev || next.Path != want.next {
			t.Errorf("%d of %d, between %q and %q, not %+v", at, n, prev.Path, next.Path, want)
		}
		p.NextFile()
	}
	p.SetFiles(nil)
	prev, next := p.Beside()
	if at, n := p.At(); at != 0 || n != 0 || prev != (File{}) || next != (File{}) {
		t.Errorf("no files are %d of %d, between %q and %q", at, n, prev.Path, next.Path)
	}
}

func TestNewList(t *testing.T) {
	before := files("a/1", "a/2", "b/3", "b/4", "c/5", "top")
	renamed := func(old, now string) []File {
		out := slices.Clone(before)
		for i := range out {
			if out[i].Path == old {
				out[i].Path, out[i].OldPath, out[i].Kind = now, old, Renamed
			}
		}
		return out
	}
	without := func(paths ...string) []File {
		return slices.DeleteFunc(slices.Clone(before), func(f File) bool { return slices.Contains(paths, f.Path) })
	}
	for _, tt := range []struct {
		name          string
		on            string // what is pressed first
		folder        string // and then moved to, with the keys
		now           []File
		cursor, shown string
	}{
		{"the same", "3", "", before, "b/3", "b/3"},
		{"a file came before", "3", "", append(files("0/0", "a/11"), before...), "b/3", "b/3"},
		{"a file went before", "3", "", without("a/1", "a/2"), "b/3", "b/3"},
		{"the file went", "3", "", without("b/3"), "b/4", "b/4"},
		{"the last file of a folder went", "4", "", without("b/4"), "b/3", "b/3"},
		{"the folder went", "4", "", without("b/3", "b/4"), "c/5", "c/5"},
		{"the last file went", "top", "", without("top"), "c/5", "c/5"},
		{"another file came in its place", "4", "", files("z"), "z", "z"},
		{"renamed", "3", "", renamed("b/3", "z/9"), "z/9", "z/9"},
		{"on a folder", "3", "a/", before, "a/", "b/3"},
		{"the first file of the folder went", "3", "a/", without("a/1"), "a/", "b/3"},
		{"the folder of the cursor went", "3", "a/", without("a/1", "a/2"), "b/", "b/3"},
		{"the folder of the cursor was renamed", "3", "c/", renamed("c/5", "x/5"), "x/", "b/3"},
		{"only files at the top are left", "top", "a/", files("top", "z"), "top", "top"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := tree(t, before, 30, 20)
			press(t, p, tt.on)
			for tt.folder != "" && at(p) != tt.folder {
				p.cursor = p.rowOfSpot(spot{folder: tt.folder}, Prepare(before).finder)
			}
			p.SetFiles(tt.now)
			want(t, p, tt.name, tt.cursor, tt.shown)
		})
	}

	// Renamed once more, and back.
	p := tree(t, renamed("b/3", "z/9"), 30, 20)
	press(t, p, "9")
	p.SetFiles(renamed("b/3", "y/8"))
	want(t, p, "another name", "y/8", "y/8")
	p.SetFiles(before)
	want(t, p, "the old name", "b/3", "b/3")
}

func TestNewListFolded(t *testing.T) {
	folded := func(p *Pane) string {
		var out []string
		for _, l := range screen(t, p) {
			if name, ok := strings.CutPrefix(l, " ▸ "); ok {
				out = append(out, strings.TrimSpace(strings.TrimRight(name, "↑↓█│ ")))
			}
		}
		return strings.Join(out, " ")
	}
	p := tree(t, files("a/1", "b/2", "c/3"), 30, 20)
	press(t, p, "b/")
	for _, tt := range []struct {
		now  []File
		want string
	}{
		{files("a/1", "b/2", "b/9", "c/3"), "b/"},
		{files("a/1", "c/3"), ""},
		{files("a/1", "b/2", "c/3"), "b/"}, // it is back
		{nil, ""},
		{files("a/1", "b/2", "c/3"), "b/"},
		{[]File{{Path: "a/1"}, {Path: "z/2", OldPath: "b/2"}, {Path: "c/3"}}, "z/"},
	} {
		p.SetFiles(tt.now)
		if got := folded(p); got != tt.want {
			t.Errorf("with %v, %q is folded, want %q", tt.now, got, tt.want)
		}
	}
	// One opened under its new name stays open when it gets its old one back.
	press(t, p, "z/")
	p.SetFiles(files("a/1", "b/2", "c/3"))
	if got := folded(p); got != "" {
		t.Errorf("%q is folded after it was opened by its other name", got)
	}
	// A file that goes to a folder that was there does not fold it.
	p = tree(t, files("a/1", "b/2"), 30, 20)
	press(t, p, "b/")
	p.SetFiles([]File{{Path: "a/1"}, {Path: "a/2", OldPath: "b/2"}})
	if got := folded(p); got != "" {
		t.Errorf("%q is folded", got)
	}
}

// TestNewListAfterNone has the list where it was when there was nothing to show
// for a while.
func TestNewListAfterNone(t *testing.T) {
	p := tree(t, shop(), 40, 6)
	press(t, p, "cart.go")
	p.SetFiles(nil)
	if _, ok := p.Shown(); ok || p.View().Places != nil {
		t.Error("an empty list shows a file")
	}
	p.SetTooMany(30000)
	p.SetFiles(shop())
	want(t, p, "being empty", "cart/cart.go", "cart/cart.go")
}

// TestNewListStaysPut has the row of the cursor at the same height when files
// come before it.
func TestNewListStaysPut(t *testing.T) {
	p := tree(t, shop(), 40, 6)
	p.Down(9)
	p.Down(-2)
	_, y := place(t, p, "money.go")
	p.SetFiles(append(files("0/0", "0/1", "0/2"), shop()...))
	if _, now := place(t, p, "money.go"); now != y {
		t.Errorf("the cursor went from row %d to %d", y, now)
	}
}

// TestWheel has the wheel choose, with the focus every row and without it the files
// alone, also after the list was scrolled away.
func TestWheel(t *testing.T) {
	p := tree(t, files("a/1", "a/2", "b/3", "c"), 30, 3)
	p.Wheel(1)
	want(t, p, "the wheel", "a/2", "a/2")
	p.Wheel(1)
	want(t, p, "the wheel", "b/", "a/2")
	p.SetFocused(false)
	p.Wheel(1)
	want(t, p, "the wheel without the focus", "b/3", "b/3")
	p.Wheel(-1)
	want(t, p, "back", "a/2", "a/2")
	p.Wheel(-1)
	p.Scroll(9)
	p.Wheel(-1)
	want(t, p, "the wheel at the first file", "a/1", "a/1")
	inSight(t, p, "the wheel", "1")
	p.Fold()
	p.Wheel(1)
	want(t, p, "the wheel from a folder that is folded", "b/3", "b/3")

	p = flat(t, files("a", "b", "c"), 30, 5)
	p.Wheel(1)
	want(t, p, "the wheel in the popup", "b", "a")

	p = tree(t, nil, 30, 5)
	p.SetFocused(false)
	p.Wheel(1) // there is nothing
}
