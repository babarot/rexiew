package comment

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

func follow(t *testing.T, s *Set, v View, files ...File) Moved {
	t.Helper()
	p, err := Follow(t.Context(), s.List(nil), Now{v, files})
	if err != nil {
		t.Fatal(err)
	}
	return s.Move(p)
}

func TestLines(t *testing.T) {
	const from = "a\nb\nc\nd\ne\n"
	for _, tt := range []struct {
		name  string
		l     Lines
		to    string
		want  Lines
		stale bool
	}{
		{"nothing changed", Lines{2, 3}, from, Lines{2, 3}, false},
		{"lines above", Lines{2, 3}, "x\ny\n" + from, Lines{4, 5}, false},
		{"lines gone above", Lines{3, 4}, "c\nd\ne\n", Lines{1, 2}, false},
		{"lines below", Lines{2, 3}, from + "x\n", Lines{2, 3}, false},
		{"rewritten above and below", Lines{3, 3}, "a\nB\nc\nD\ne\n", Lines{3, 3}, false},
		{"lines between", Lines{2, 4}, "a\nb\nx\ny\nc\nd\ne\n", Lines{2, 6}, false},
		{"one rewritten", Lines{2, 4}, "a\nb\nC\nd\ne\n", Lines{2, 4}, true},
		{"the last one rewritten", Lines{2, 4}, "a\nb\nc\nD\nDD\ne\n", Lines{2, 4}, true},
		{"one line rewritten as three", Lines{3, 3}, "a\nb\nx\ny\nz\nd\ne\n", Lines{3, 3}, true},
		{"three as one", Lines{2, 4}, "a\nx\ne\n", Lines{2, 2}, true},
		{"the first gone", Lines{2, 4}, "a\nc\nd\ne\n", Lines{2, 3}, true},
		{"the last gone", Lines{2, 4}, "a\nb\nc\ne\n", Lines{2, 3}, true},
		{"all gone", Lines{2, 4}, "a\ne\n", Lines{2, 2}, true},
		{"gone at the end", Lines{4, 5}, "a\nb\nc\n", Lines{3, 3}, true},
		{"the next one gone", Lines{2, 3}, "a\nb\nc\ne\n", Lines{2, 3}, false},
		{"other line endings", Lines{2, 3}, "a\r\nb\r\nc\r\nd\r\ne\r\n", Lines{2, 3}, false},
		{"no last newline", Lines{5, 5}, "a\nb\nc\nd\ne", Lines{5, 5}, false},
		{"nothing in common", Lines{1, 5}, "v\nw\n", Lines{1, 2}, true},
	} {
		got, stale, ok := newTrack(from, tt.to).lines(tt.l)
		if got != tt.want || stale != tt.stale || !ok {
			t.Errorf("%s: %v, stale %v, %v; want %v, %v", tt.name, got, stale, ok, tt.want, tt.stale)
		}
	}
	if _, stale, ok := newTrack(from, "").lines(Lines{1, 1}); ok || !stale {
		t.Errorf("in an empty file: stale %v, %v", stale, ok)
	}
	// Lines that are there many times go by what is around them.
	if got, stale, _ := newTrack("a\n}\nb\n}\n", "x\n}\na\nb\n}\n").lines(Lines{2, 2}); !stale || got != (Lines{4, 4}) {
		t.Errorf("a brace that is gone went to %v, stale %v", got, stale)
	}
}

// TestFollowRandomEdits edits texts and keeps track of each line. All lines
// differ, so that there is one answer.
func TestFollowRandomEdits(t *testing.T) {
	for seed := range int64(1500) {
		r := rand.New(rand.NewSource(seed))
		next := 0
		line := func() string { next++; return fmt.Sprintf("line %d\n", next) }
		var from []string
		for range 1 + r.Intn(30) {
			from = append(from, line())
		}
		to := slices.Clone(from)
		for range r.Intn(8) {
			at := r.Intn(len(to) + 1)
			switch r.Intn(3) {
			case 0:
				to = slices.Insert(to, at, line())
			case 1:
				to = slices.Delete(to, at, min(at+1+r.Intn(3), len(to)))
			default:
				if at < len(to) {
					to[at] = line()
				}
			}
		}
		tr := newTrack(strings.Join(from, ""), strings.Join(to, ""))
		for start := 1; start <= len(from); start++ {
			for end := start; end <= len(from); end++ {
				var at []int // of the lines still there
				for _, l := range from[start-1 : end] {
					if n := slices.Index(to, l); n >= 0 {
						at = append(at, n+1)
					}
				}
				got, stale, ok := tr.lines(Lines{start, end})
				bad := ok != (len(to) > 0) || stale != (len(at) < end-start+1)
				if ok {
					bad = bad || got.Start < 1 || got.End < got.Start || got.End > len(to)
					if len(at) > 0 { // it has all of them, and stops where they do unless others took the place of the rest
						bad = bad || got.Start > at[0] || got.End < at[len(at)-1]
					}
					if !stale {
						bad = bad || got != Lines{at[0], at[len(at)-1]}
					}
					// It is between what is around it.
					for n := start - 1; n >= 1; n-- {
						if i := slices.Index(to, from[n-1]); i >= 0 {
							atEnd := len(at) == 0 && i+1 == len(to)
							bad = bad || got.Start <= i+1 && !atEnd
							break
						}
					}
				}
				if bad {
					t.Fatalf("seed %d: %d-%d went to %v, stale %v, %v\nfrom %q\nto   %q\nstill there %v", seed, start, end, got, stale, ok, from, to, at)
				}
			}
		}
	}
}

// TestFollowRepeatedLines has few different lines, as code has. There, more
// than one answer can be right.
func TestFollowRepeatedLines(t *testing.T) {
	for seed := range int64(1500) {
		r := rand.New(rand.NewSource(seed))
		words := []string{"}\n", "\n", "a\n", "b\n", "\tif x {\n"}
		var from []string
		for range 1 + r.Intn(20) {
			from = append(from, words[r.Intn(len(words))])
		}
		to := slices.Clone(from)
		only := r.Intn(2) == 0 // lines that came
		for range r.Intn(6) {
			at := r.Intn(len(to) + 1)
			if only || r.Intn(2) == 0 || at == len(to) {
				to = slices.Insert(to, at, words[r.Intn(len(words))])
			} else {
				to = slices.Delete(to, at, at+1)
			}
		}
		tr := newTrack(strings.Join(from, ""), strings.Join(to, ""))
		for start := 1; start <= len(from); start++ {
			for end := start; end <= len(from); end++ {
				got, stale, _ := tr.lines(Lines{start, end})
				if stale {
					if only {
						t.Fatalf("seed %d: %d-%d is stale, and no line is gone\nfrom %q\nto   %q", seed, start, end, from, to)
					}
					continue
				}
				in := to[got.Start-1 : got.End]
				if in[0] != from[start-1] || in[len(in)-1] != from[end-1] {
					t.Fatalf("seed %d: %d-%d went to %v, other lines\nfrom %q\nto   %q", seed, start, end, got, from, to)
				}
				for _, l := range from[start-1 : end] {
					n := slices.Index(in, l)
					if n < 0 {
						t.Fatalf("seed %d: %d-%d went to %v, without %q", seed, start, end, got, l)
					}
					in = in[n+1:]
				}
			}
		}
	}
}

func TestFollowFiles(t *testing.T) {
	moved := "// new\n" + shopNew
	for _, tt := range []struct {
		name  string
		steps [][]File // one read after another
		want  Place
	}{
		{"moved", [][]File{{{Path: "cart.go", Old: Text(shopOld), New: Text(moved)}}},
			Place{Path: "cart.go", Range: Range{New: Lines{11, 11}}}},
		{"renamed", [][]File{{{Path: "basket.go", From: "cart.go", Old: Text(shopOld), New: Text(moved)}}},
			Place{Path: "basket.go", Range: Range{New: Lines{11, 11}}}},
		{"renamed, then committed", [][]File{
			{{Path: "basket.go", From: "cart.go", Old: Text(shopOld), New: Text(shopNew)}},
			{{Path: "cart.go"}, {Path: "basket.go", Old: Text(moved), New: Text(moved)}}},
			Place{Path: "basket.go", Range: Range{New: Lines{11, 11}}}},
		{"renamed and back", [][]File{
			{{Path: "basket.go", From: "cart.go", Old: Text(shopOld), New: Text(shopNew)}},
			{shop("cart.go")}},
			Place{Path: "cart.go", Range: Range{New: Lines{10, 10}}}},
		{"another file with its name", [][]File{
			{{Path: "basket.go", From: "cart.go", Old: Text(shopOld), New: Text(shopNew)}},
			{{Path: "cart.go", New: Text("other\n")}, {Path: "basket.go", Old: Text(shopNew), New: Text(shopNew)}}},
			Place{Path: "basket.go", Range: Range{New: Lines{10, 10}}}},
		{"deleted", [][]File{{{Path: "cart.go", Old: Text(shopOld)}}},
			Place{Path: "cart.go", Range: Range{New: Lines{10, 10}}, Stale: true, Gone: true}},
		{"deleted and back", [][]File{{{Path: "cart.go", Old: Text(shopOld)}}, {{Path: "cart.go", Old: Text(shopOld), New: Text(moved)}}},
			Place{Path: "cart.go", Range: Range{New: Lines{11, 11}}}},
		{"emptied", [][]File{{{Path: "cart.go", Old: Text(shopOld), New: Text("")}}},
			Place{Path: "cart.go", Range: Range{New: Lines{10, 10}}, Stale: true, Gone: true}},
		{"too large now", [][]File{{{Path: "cart.go", Old: Text(shopOld), New: Version{There: true, Unread: true}}}},
			Place{Path: "cart.go", Range: Range{New: Lines{10, 10}}, Stale: true, Gone: true}},
		{"not known", [][]File{{{Path: "cart.go", Old: Text(shopOld), New: Text(moved)}}, {}},
			Place{Path: "cart.go", Range: Range{New: Lines{11, 11}}}},
		{"rewritten and back", [][]File{{{Path: "cart.go", New: Text("x\n")}}, {shop("cart.go")}},
			Place{Path: "cart.go", Range: Range{New: Lines{10, 10}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := NewSet(clock())
			it := add(s, "cart.go", 10, "x")
			for _, files := range tt.steps {
				follow(t, s, uncommitted, files...)
			}
			if got, _ := s.Get(it.ID); got.Place != tt.want {
				t.Errorf("it is at %+v, want %+v", got.Place, tt.want)
			}
		})
	}
}

// TestFollowDeletedLines has a comment on a line that was deleted, and one on
// that and the line that took its place.
func TestFollowDeletedLines(t *testing.T) {
	f := shop("cart.go")
	rows := rowsOf(f)
	n := slices.IndexFunc(rows, func(r row) bool { return r.Old == 4 })
	s := NewSet(clock())
	old, _ := s.Save(s.Page(uncommitted, f, rows).Start(n, n, nil), "old")
	both, _ := s.Save(s.Page(uncommitted, f, rows).Start(n, n+1, nil), "both")
	at := func(id string) Place { i, _ := s.Get(id); return i.Place }

	// What is compared with changed: another commit.
	follow(t, s, uncommitted, File{Path: "cart.go", Old: Text("// c\n" + shopOld), New: f.New})
	if at(old.ID) != (Place{Path: "cart.go", Range: Range{Old: Lines{5, 5}}}) || at(both.ID).Old != (Lines{5, 5}) || at(both.ID).Stale {
		t.Errorf("they are at %+v and %+v", at(old.ID), at(both.ID))
	}
	// Another view knows nothing of the line, and leaves it.
	follow(t, s, branch, File{Path: "cart.go", Old: Text("z\n"), New: Text("// d\n" + shopNew)})
	if at(old.ID).Old != (Lines{5, 5}) || at(old.ID).Stale || at(both.ID).New != (Lines{5, 5}) || at(both.ID).Stale {
		t.Errorf("in another view they are at %+v and %+v", at(old.ID), at(both.ID))
	}
	// The deletion is committed.
	follow(t, s, uncommitted, File{Path: "cart.go", Old: f.New, New: f.New})
	if !at(old.ID).Stale || at(both.ID) != (Place{Path: "cart.go", Range: Range{New: Lines{4, 4}}}) {
		t.Errorf("after the commit they are at %+v and %+v", at(old.ID), at(both.ID))
	}
	follow(t, s, uncommitted, f)
	if at(old.ID).Stale || at(both.ID).Old != (Lines{4, 4}) {
		t.Errorf("and back they are at %+v and %+v", at(old.ID), at(both.ID))
	}
}

func TestCommitsAreNotFollowed(t *testing.T) {
	f := shop("cart.go")
	s := NewSet(clock())
	it, _ := s.Save(s.Page(commits, f, rowsOf(f)).Start(3, 4, nil), "x")
	if it.Code.New != "" || it.Code.Old != "" {
		t.Error("it keeps versions that it never needs")
	}
	here := add(s, "cart.go", 10, "y")
	for _, v := range []View{uncommitted, commits, wholeFiles} {
		n := Now{v, []File{{Path: "cart.go"}}}
		if v == wholeFiles {
			n.Files = nil
			if got := n.Missing(s.List(nil)); !slices.Equal(got, []string{"cart.go"}) {
				t.Errorf("missing are %v", got)
			}
		}
		p, err := Follow(t.Context(), s.List(nil), n)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.byID[it.ID].Place; got != it.Place {
			t.Errorf("%v moves it to %+v", v, got)
		}
		if got := p.byID[here.ID].Place; got.Gone != (v == uncommitted) {
			t.Errorf("%v has the other one at %+v", v, got)
		}
	}
}

func TestMoved(t *testing.T) {
	s := NewSet(clock())
	add(s, "a.go", 1, "1")
	add(s, "a.go", 10, "2")
	last := add(s, "b.go", 10, "3")
	files := []File{
		{Path: "a.go", New: Text("// x\n" + strings.Replace(shopNew, "four", "five", 1))},
		{Path: "b.go", New: Text("// x\n" + shopNew)},
	}
	items := s.List(nil)
	late := add(s, "c.go", 1, "4")
	if got := (Now{uncommitted, files}).Missing(s.List(nil)); !slices.Equal(got, []string{"c.go"}) {
		t.Errorf("missing are %v", got)
	}
	p, err := Follow(t.Context(), items, Now{uncommitted, files})
	if err != nil {
		t.Fatal(err)
	}
	s.Delete(last.ID)
	m := s.Move(p)
	if want := []MovedIn{{"a.go", 1, 1}}; !slices.Equal(m.Files, want) || !m.Again {
		t.Errorf("moved %+v, want %+v and again", m, want)
	}
	s.Delete(late.ID)
	if m := s.Move(p); len(m.Files) != 0 || m.Again {
		t.Errorf("once more it is %+v", m)
	}
	ctx, cancel := context.WithCancelCause(t.Context())
	why := errors.New("why")
	cancel(why)
	if _, err := Follow(ctx, items, Now{uncommitted, files}); !errors.Is(err, why) {
		t.Errorf("stopped, it gives %v", err)
	}
}

// numbered has some lines that are there often, as code does.
func numbered(n int) []string {
	out := make([]string, n)
	for i := range out {
		switch i % 5 {
		case 0:
			out[i] = "}\n"
		case 1:
			out[i] = "\n"
		default:
			out[i] = fmt.Sprintf("\tresult%d := compute(%d, other)\n", i, i*7)
		}
	}
	return out
}

func big(n int) (from, to string) {
	a := numbered(n)
	b := slices.Clone(a)
	for i := 3; i < n; i += n / 50 {
		b[i] = "changed\n"
	}
	b = slices.Insert(b, 10, "x\n", "y\n")
	return strings.Join(a, ""), strings.Join(b, "")
}

func BenchmarkTrack(b *testing.B) {
	r := rand.New(rand.NewSource(1))
	hard := func() string {
		var s strings.Builder
		for range 50_000 {
			fmt.Fprintf(&s, "%d\n", r.Intn(4))
		}
		return s.String()
	}
	from, to := big(50_000)
	h1, h2 := hard(), hard()
	for _, bb := range []struct{ name, from, to string }{
		{"same", from, strings.Clone(from)},
		{"top", from, "x\n" + from},
		{"edits", from, to},
		{"hard", h1, h2},
	} {
		b.Run(bb.name, func(b *testing.B) {
			for b.Loop() {
				newTrack(bb.from, bb.to)
			}
		})
	}
}

func manyOn(n int, file File) *Set {
	s := NewSet(time.Now)
	rows := rowsOf(file)
	for i := range n {
		s.Save(Draft{Code: newCode(uncommitted, file, rows[i*40:i*40+3])}, "x")
	}
	return s
}

func BenchmarkFollow(b *testing.B) {
	from, to := big(50_000)
	s := manyOn(1000, File{Path: "a.go", New: Text(from)})
	items := s.List(nil)
	for b.Loop() {
		if _, err := Follow(b.Context(), items, Now{uncommitted, []File{{Path: "a.go", New: Text(to)}}}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPage(b *testing.B) {
	from, _ := big(50_000)
	f := File{Path: "a.go", New: Text(from)}
	s, rows := manyOn(1000, f), rowsOf(f)
	for b.Loop() {
		s.Page(uncommitted, f, rows)
	}
}

// TestFollowLongText has the same text around an edit for longer than is
// compared at once, with the edit at every place of a line.
func TestFollowLongText(t *testing.T) {
	var lines []string
	for i := range 2000 {
		lines = append(lines, fmt.Sprintf("line %d\n", i+1))
	}
	from := strings.Join(lines, "")
	for at := 900; at < 900+300; at++ {
		to := slices.Clone(lines)
		to[at-1] = "x\ny" + to[at-1][at%5:]
		tr := newTrack(from, strings.Join(to, ""))
		for _, tt := range []struct {
			l     Lines
			want  Lines
			stale bool
		}{
			{Lines{at - 1, at - 1}, Lines{at - 1, at - 1}, false},
			{Lines{at + 1, at + 9}, Lines{at + 2, at + 10}, false},
			{Lines{2000, 2000}, Lines{2001, 2001}, false},
			{Lines{at - 1, at + 1}, Lines{at - 1, at + 2}, true},
		} {
			if got, stale, _ := tr.lines(tt.l); got != tt.want || stale != tt.stale {
				t.Fatalf("with line %d rewritten, %v went to %v, stale %v; want %v", at, tt.l, got, stale, tt.want)
			}
		}
	}
}

// TestGoneIsKept: a comment with no file is on no page, and still there to
// list, rewrite and delete.
func TestGoneIsKept(t *testing.T) {
	s := NewSet(clock())
	it := add(s, "cart.go", 10, "x")
	f := File{Path: "cart.go", Old: Text(shopOld)}
	follow(t, s, uncommitted, f)
	p := s.Page(uncommitted, f, rowsOf(f))
	if len(p.Boxes) != 0 || s.Count(uncommitted)["cart.go"] != 0 || len(s.List(nil)) != 1 {
		t.Errorf("it is in %d boxes and %d lists", len(p.Boxes), len(s.List(nil)))
	}
	d, ok := p.Edit(it.ID, nil)
	if !ok {
		t.Fatal("it cannot be rewritten")
	}
	if got, o := s.Save(d, "y"); o != Updated || got.Text != "y" || !got.Place.Gone {
		t.Errorf("rewritten it is %v, %+v", o, got)
	}
	if !s.Delete(it.ID) {
		t.Error("it cannot be deleted")
	}
}
