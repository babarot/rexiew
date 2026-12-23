package listpane

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// source is where the made-up input comes from: the numbers of a seed, or the
// bytes of the fuzzer.
type source func(n int) int

var pieces = []string{"a", "b", "B", "cart", " ", ".go", "日本", "e\u0301", "\u0301", "\u200d", "\ufe0f", "👩\u200d💻", "🇯", "\u202e",
	"\x1b[31m", "\r", "\n", "\t", "\xff", "\xe3\x81", "\u0e33", "\u200b", "\""}

func madeUpPath(pick source) string {
	var b strings.Builder
	for i := range 1 + pick(3) {
		if i > 0 {
			b.WriteString("/")
		}
		b.WriteString(pieces[pick(len(pieces))])
		if pick(3) == 0 {
			b.WriteString(pieces[pick(len(pieces))])
		}
		if pick(20) == 0 {
			b.WriteString(strings.Repeat(pieces[pick(len(pieces))], pick(300)))
		}
	}
	return b.String()
}

// madeUp is a list, mostly of the files of the one before.
func madeUp(pick source, before []File) []File {
	var out []File
	has := map[string]bool{}
	add := func(f File) {
		if !has[f.Path] {
			has[f.Path] = true
			out = append(out, f)
		}
	}
	if pick(8) > 0 {
		for _, f := range before {
			switch pick(8) {
			case 0:
			case 1:
				add(File{Path: madeUpPath(pick), OldPath: f.Path, Kind: Renamed, Word: text.Const("moved")})
			default:
				add(f)
			}
		}
	}
	for range pick(20) {
		add(File{Path: madeUpPath(pick), Kind: Kind(pick(4)), Added: pick(2000), Deleted: pick(3)})
	}
	for i := range out {
		j := pick(i + 1)
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// ignored makes some ignored folders up, some of which have files.
func ignored(pick source, fs []File) []Folder {
	var out []Folder
	has := map[string]bool{}
	for range pick(5) {
		path := madeUpPath(pick) + "/"
		if len(fs) > 0 && pick(2) == 0 {
			if dir, _ := parts(fs[pick(len(fs))].Path); dir != "" {
				path = dir
			}
		}
		if !has[path] {
			has[path] = true
			out = append(out, Folder{path, pick(2) == 0})
		}
	}
	return out
}

// exercise does things at random to a list, and checks after each that what it
// draws is whole, and that its places agree with it.
func exercise(t *testing.T, pick source, steps int) {
	p := New(mocha(t))
	var fs []File
	for range steps {
		moved := false
		switch pick(18) {
		case 0:
			p.SetSize(pick(120), pick(30), pick(3) == 0)
		case 1:
			p.SetSize(pick(12), pick(5), pick(3) == 0)
		case 2:
			p.SetPen(draw.Pen{Widths: ansi.Method(pick(2))})
		case 3, 4, 5:
			fs = madeUp(pick, fs)
			shown, ok := p.Shown()
			p.Set(Prepare(fs, ignored(pick, fs)...), 0)
			for _, f := range fs {
				if now, _ := p.Shown(); ok && f.Path == shown.Path && now.Path != shown.Path {
					t.Fatalf("%q was shown and is still there, but %q is shown", shown.Path, now.Path)
				}
			}
		case 6:
			p.SetFocused(pick(2) == 0)
		case 7:
			n := map[string]int{}
			for _, f := range fs {
				n[f.Path] = pick(4)
			}
			p.SetComments(n)
		case 8:
			p.Scroll(pick(40) - 20)
		case 9, 10, 11:
			if hits := p.View().Places; len(hits) > 0 {
				at := hits[pick(len(hits))]
				top := p.top
				h := hits.At(at.X+pick(max(at.W, 1)), at.Y+pick(max(at.H, 1)))
				if got := p.Press(h); got == Showed && p.top != top {
					t.Fatalf("a press on a file scrolled from %d to %d", top, p.top)
				} else if got == Nothing {
					t.Fatalf("a press on %#v did nothing", h.Target)
				}
			}
		case 12:
			p.ToShown()
			moved = true
		default:
			moved = true
			switch pick(8) {
			case 0:
				p.Down(pick(9) - 4)
			case 1:
				p.Page(1 - 2*pick(2))
			case 2:
				p.HalfPage(1 - 2*pick(2))
			case 3:
				p.NextFile()
			case 4:
				p.PrevFile()
			case 5:
				moved = p.Fold()
			case 6:
				moved = p.Unfold()
			case 7:
				p.Enter()
			}
		}
		check(t, p, len(fs), moved)
	}
}

func check(t *testing.T, p *Pane, n int, moved bool) {
	t.Helper()
	lines := screen(t, p)
	v := p.View()
	for i, l := range v.Lines {
		if strings.ContainsFunc(ansi.Strip(l.String()), func(r rune) bool { return r < ' ' || r == 0x7f || r == 0x202e }) {
			t.Fatalf("line %d has a character that is not to be drawn: %q", i, l)
		}
	}
	rows := 0
	for _, pl := range v.Places {
		if pl.X < 0 || pl.Y < 0 || pl.W < 0 || pl.H <= 0 || pl.X+pl.W > p.width || pl.Y+pl.H > p.height {
			t.Fatalf("%+v is outside of a list of %d by %d", pl, p.width, p.height)
		}
		if _, ok := pl.Target.(barTarget); !ok {
			rows++
		}
	}
	if len(p.files) != n || p.top < 0 || p.top > max(len(p.rows)-p.height, 0) {
		t.Fatalf("%d of %d files, and the top is %d of %d rows, %d in sight", len(p.files), n, p.top, len(p.rows), p.height)
	}
	if n == 0 {
		return
	}
	if want := min(len(p.rows)-p.top, p.inSight()); (p.width > 1 || p.flat && p.width > 0) && rows != want {
		t.Fatalf("%d of %d rows can be pressed", rows, want)
	}
	if !p.flat && !p.OnFolder() && p.rows[p.cursor] != p.shown {
		t.Fatalf("the cursor is on %q, and %q is shown", at(p), p.files[p.shown].Path)
	}
	if len(p.rowOf) != n || len(p.folderRow) != len(p.folders) {
		t.Fatalf("%d of %d files and %d of %d folders have a row", len(p.rowOf), n, len(p.folderRow), len(p.folders))
	}
	for i, row := range p.rowOf {
		if at := p.rows[row]; at != i && (at >= 0 || p.folderOf[i] != -1-at) {
			t.Fatalf("file %d is on the row of %d", i, at)
		}
	}
	if m := p.marked(); moved && p.height > 0 && (m < p.top || m >= p.top+p.inSight()) {
		t.Fatalf("the row %d that is marked is out of sight, from %d\n%s", m, p.top, strings.Join(lines, "\n"))
	}
}

func TestRandom(t *testing.T) {
	for seed := range int64(100) {
		exercise(t, rand.New(rand.NewSource(seed)).Intn, 60)
	}
}

func FuzzList(f *testing.F) {
	f.Add([]byte("a seed of no meaning"))
	f.Add([]byte{3, 1, 2, 3, 250, 17, 99, 4, 4, 4, 31, 200, 7, 8, 9, 5, 0, 0, 1})
	f.Fuzz(func(t *testing.T, b []byte) {
		n := 0
		pick := func(max int) int {
			if len(b) == 0 {
				return 0
			}
			v := int(b[n%len(b)])<<8 | int(b[(n*7+3)%len(b)])
			n++
			return (v + n/len(b)) % max
		}
		exercise(t, pick, min(len(b), 60))
	})
}

// big is a list of n files, ten in a folder.
func big(n int) []File {
	out := make([]File, n)
	for i := range out {
		out[i] = File{Path: fmt.Sprintf("internal/service%04d/handler/Handler%05d_test.go", i/10, i), Added: i, Deleted: i / 2}
	}
	return out
}

func BenchmarkView(b *testing.B) {
	for _, n := range []int{100, 3_000, 20_000} {
		p := tree(b, big(n), 40, 50)
		p.Down(n / 2)
		comments := map[string]int{}
		for _, f := range p.files {
			comments[f.Path] = 1
		}
		p.SetComments(comments)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for b.Loop() {
				for _, l := range p.View().Lines {
					_ = l.String()
				}
			}
		})
	}
	// One folder with all of them, folded, has them all to count.
	p := tree(b, big(3_000), 40, 50)
	for i := range p.files {
		p.files[i].Path = fmt.Sprintf("a/%05d", i)
	}
	p.SetFiles(p.files)
	p.SetComments(map[string]int{"a/00001": 1})
	p.Fold()
	b.Run("folded-3000", func(b *testing.B) {
		for b.Loop() {
			p.View()
		}
	})
}

func BenchmarkNewList(b *testing.B) {
	for _, n := range []int{3_000, 20_000} {
		p := tree(b, big(n), 40, 50)
		lists := [][]File{big(n), big(n + 1)}
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for i := 0; b.Loop(); i++ {
				p.SetFiles(lists[i%2])
			}
		})
	}
}

func BenchmarkFold(b *testing.B) {
	p := tree(b, big(3_000), 40, 50)
	for b.Loop() {
		p.Fold()
		p.Unfold()
	}
}
