package diffpane

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/diff"
)

// TestReadAgain keeps the cursor on its line, where it is on the screen, when
// the file was written to.
func TestReadAgain(t *testing.T) {
	old := numbered(100, nil)
	for _, tt := range []struct {
		name string
		now  map[int]string // before
		then map[int]string // and when read again
		to   int            // the new line the cursor is put on
		want string
	}{
		{"nothing changed", map[int]string{50: "x\n"}, map[int]string{50: "x\n"}, 50, "50 + x"},
		{"lines above", map[int]string{50: "x\n"}, map[int]string{48: "a\nb\nc\n", 50: "x\n"}, 50, "52 + x"},
		{"lines gone above", map[int]string{50: "x\n"}, map[int]string{48: "", 50: "x\n"}, 50, "49 + x"},
		{"lines below", map[int]string{50: "x\n"}, map[int]string{50: "x\n", 52: "a\nb\n"}, 50, "50 + x"},
		{"rewritten", map[int]string{50: "x\n"}, map[int]string{50: "y\n"}, 50, "50 + y"},
		{"one of three rewritten", map[int]string{50: "x\ny\nz\n"}, map[int]string{50: "x\nyy\nz\n"}, 51, "51 + yy"},
		{"gone", map[int]string{50: "x\n51\n"}, map[int]string{50: "x\n"}, 51, "51 51 line 51"},
		{"the same line many times", map[int]string{50: "}\n}\n}\n"}, map[int]string{47: "}\n}\n", 50: "}\n}\n}\n"}, 51, "52 + }"},
		{"now unchanged", map[int]string{50: "x\n"}, map[int]string{47: "a\n"}, 50, "50 50 line 50"},
		{"now far from a change", map[int]string{50: "x\n"}, map[int]string{20: "a\n"}, 50, "… … ⋯ 77 unmodified lines"},
	} {
		p := show(t, file(t, "a", old, numbered(100, tt.now)), settings(), 80, 20)
		for i, r := range p.content.Diff.Rows {
			if r.New == tt.to {
				p.goTo(i)
			}
		}
		y := markedAt(t, p)
		p.Show(file(t, "a", old, numbered(100, tt.then)), p.Place())
		wantMarked(t, p, tt.name, tt.want)
		if got := markedAt(t, p); got != y && p.top > 0 {
			t.Errorf("%s: the cursor went from row %d to %d", tt.name, y, got)
		}
	}
}

func markedAt(t *testing.T, p *Pane) int {
	t.Helper()
	for y, l := range screen(t, p) {
		if strings.HasPrefix(l, "▎") {
			return y
		}
	}
	t.Fatal("the cursor is not in sight")
	return -1
}

// TestReadAgainOnDeleted follows a deleted line by the old version.
func TestReadAgainOnDeleted(t *testing.T) {
	old := numbered(30, nil)
	p := show(t, file(t, "a", old, numbered(30, map[int]string{20: ""})), settings(), 80, 20)
	wantMarked(t, p, "opening", "20 - line 20")
	p.Show(file(t, "a", old, numbered(30, map[int]string{2: "a\nb\nc\n", 20: ""})), p.Place())
	wantMarked(t, p, "reading again", "20 - line 20")
	// The whole file is gone.
	p.Down(1)
	p.Show(file(t, "a", old, ""), p.Place())
	wantMarked(t, p, "deleting it", "21 - line 21")
	// And is there again.
	p.Show(file(t, "a", old, old+"x\n"), p.Place())
	wantMarked(t, p, "writing it again", "… … ⋯ 27 unmodified lines @@ -28,3 +28,4 @@")
}

// TestReadAgainScrolledAway keeps what is read in sight, not the cursor.
func TestReadAgainScrolledAway(t *testing.T) {
	now := numbered(100, nil)
	p := show(t, file(t, "a", "", now), settings(), 80, 10)
	p.Scroll(50)
	p.Show(file(t, "a", "", "above\n"+now), p.Place())
	if got := at(t, p, "line 51"); got != 0 {
		t.Errorf("line 51 is at %d", got)
	}
	if p.cursor != 1 {
		t.Errorf("the cursor is on row %d", p.cursor)
	}
}

// TestOpenedStaysOpen reads a file again with lines unfolded in it.
func TestOpenedStaysOpen(t *testing.T) {
	old := numbered(100, nil)
	p := show(t, file(t, "a", old, numbered(100, map[int]string{40: "x\n", 90: "y\n"})), settings(), 80, 20)
	p.Start()
	p.OpenFold()
	folds := func() (closed []string) {
		for _, f := range p.folds {
			if !f.open {
				closed = append(closed, foldLabel(f, false).String())
			}
		}
		return closed
	}
	const rest = "⋯ 43 unmodified lines|⋯ 7 unmodified lines"
	want := func(after string, want string) {
		t.Helper()
		var got []string
		for _, f := range folds() {
			name, _, _ := strings.Cut(f, "  @@")
			got = append(got, name)
		}
		if s := strings.Join(got, "|"); s != want {
			t.Errorf("after %s the folds are %q, want %q", after, s, want)
		}
	}
	want("opening the first", rest)
	// A change in the middle of what is open makes two parts of it.
	p.Show(file(t, "a", old, numbered(100, map[int]string{20: "new\n", 40: "x\n", 90: "y\n"})), p.Place())
	want("a change in it", rest)
	p.Show(file(t, "a", old, numbered(100, map[int]string{40: "x\n", 90: "y\n"})), p.Place())
	want("the change is gone", rest)
	p.CloseFold()
	want("closing it", "⋯ 36 unmodified lines|"+rest)

	// Another file and back: each has its own.
	p.Start()
	p.OpenFold()
	p.Down(10)
	first, place := p.content, p.Place()
	p.Show(cart(t), Place{})
	if len(folds()) != 2 {
		t.Errorf("another file has the folds %v", folds())
	}
	p.Show(first, place)
	want("coming back", rest)
	wantMarked(t, p, "coming back", "11 11 line 11")
}

// TestPlaceSurvivesNote reads a file that for once could not be shown.
func TestPlaceSurvivesNote(t *testing.T) {
	c := long(t)
	p := show(t, c, settings(), 80, 12)
	p.NextChange()
	p.Show(Content{Note: Binary(1, 2)}, p.Place())
	p.Show(c, p.Place())
	wantMarked(t, p, "the lines are back", "80 - line 80")
}

func TestCarryFollowsEveryLine(t *testing.T) {
	from := diff.Compare("", "a\nb\nc\nd\ne\nf\n")
	to := diff.Compare("", "a\nx\ny\nc\nd\nz\nf\ng\n")
	got := carry(from, to, []int{0, 1, 2, 3, 4, 5})
	for i, want := range []int{0, 1, 3, 4, 5, 6} {
		if got[i] != want {
			t.Errorf("line %d went to %d, want %d", i, got[i], want)
		}
	}
}

// TestCarryThroughHardMiddle has more lines between two edits than are
// compared, with next to none that is there once.
func TestCarryThroughHardMiddle(t *testing.T) {
	const n = 40_000
	r := rand.New(rand.NewSource(1))
	random := func(mark map[int]string) string {
		var b strings.Builder
		for i := range n {
			if s, ok := mark[i]; ok {
				b.WriteString(s)
			}
			fmt.Fprintf(&b, "%d\n", r.Intn(4))
		}
		return b.String()
	}
	old := random(map[int]string{10_000: "here\n", 10_050: "here too\n", 10_100: "moved\n", 30_000: "there\n"})
	now := random(map[int]string{500: "moved\n", 10_400: "here\n", 10_450: "here too\n", 30_200: "there\n"})
	from, to := diff.Compare("", old), diff.Compare("", now)
	row := func(d *diff.Diff, s string) int {
		return slices.IndexFunc(d.Rows, func(r diff.Row) bool { return r.Text == s })
	}
	here, there := row(from, "here"), row(from, "there")
	got := carry(from, to, []int{here, here + 5, there, there + 7, 3, len(from.Rows) - 1})
	a, b := row(to, "here"), row(to, "there")
	if got[0] != a || got[2] != b || got[3] != b+7 {
		t.Errorf("the lines went to %v, want %d, one after it, %d and %d", got[:4], a, b, b+7)
	}
	if got[1] <= a || got[1] >= a+50 { // compared, up to the next that is there once
		t.Errorf("a line after %d went to %d", a, got[1])
	}
	if got[4] > 20 || got[5] < b {
		t.Errorf("a line near the start went to %d, and the last to %d", got[4], got[5])
	}
}

// TestCarryBetweenFarEdits follows lines in a long middle as well as in a
// short one, where most of them are there once.
func TestCarryBetweenFarEdits(t *testing.T) {
	const n = 20_000
	from := diff.Compare("", numbered(n, map[int]string{9_000: "}\n", 9_001: "}\n", 9_002: "}\n"}))
	to := diff.Compare("", numbered(n, map[int]string{2: "a\nb\nc\n", 9_000: "}\n", 9_001: "}\n", 9_002: "}\n", 15_000: "", n - 1: "z\n"}))
	got := carry(from, to, []int{99, 9_000, 14_999, 15_999})
	if want := []int{101, 9_002, 15_001, 16_000}; !slices.Equal(got, want) {
		t.Errorf("the lines went to %v, want %v", got, want)
	}
}

func BenchmarkCarryHard(b *testing.B) {
	r := rand.New(rand.NewSource(1))
	random := func() *diff.Diff {
		var s strings.Builder
		for range 50_000 {
			fmt.Fprintf(&s, "%d\n", r.Intn(4))
		}
		return diff.Compare("", s.String())
	}
	from, to := random(), random()
	for b.Loop() {
		carry(from, to, []int{25_000, 25_010})
	}
}
