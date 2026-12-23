package comment

import (
	"bytes"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/diff"
)

func rowWith(t *testing.T, rows []diff.Row, kind diff.Kind, text string) int {
	t.Helper()
	for n, r := range rows {
		if r.Kind == kind && strings.Contains(r.Text, text) {
			return n
		}
	}
	t.Fatalf("no row has %q", text)
	return 0
}

func TestSaveDraft(t *testing.T) {
	s, f := NewSet(clock()), shop("cart.go")
	rows := rowsOf(f)
	page := func() *Page { return s.Page(uncommitted, f, rows) }
	four := rowWith(t, rows, diff.Added, "four()")

	if _, got := s.Save(page().Start(four, four, nil), " \n\t"); got != Nothing || s.Len() != 0 {
		t.Errorf("an empty comment: %v, %d comments", got, s.Len())
	}
	first, got := s.Save(page().Start(four, four, nil), "why?")
	if got != Added || first.ID == "" || first.Place.New != (Lines{10, 10}) || first.Created != first.Updated {
		t.Fatalf("added %v, %+v", got, first)
	}

	// The same lines again: it is rewritten.
	d := page().Start(four, four, nil)
	if d.ID != first.ID || d.Text != "why?" {
		t.Fatalf("the same row starts %+v", d)
	}
	for _, tt := range []struct {
		text string
		want Outcome
		left string
	}{{"why?", Nothing, "why?"}, {"  ", Kept, "why?"}, {"why four?", Updated, "why four?"}} {
		it, got := s.Save(d, tt.text)
		if got != tt.want || it.Text != tt.left || it.ID != first.ID || s.Len() != 1 {
			t.Errorf("saving %q gives %v, %q; want %v, %q", tt.text, got, it.Text, tt.want, tt.left)
		}
	}
	if it, _ := s.Get(first.ID); !it.Updated.After(it.Created) || it.Code != first.Code {
		t.Errorf("rewritten it is %+v", it)
	}

	// Lines that overlap are others.
	if d := page().Start(four-1, four, nil); d.ID != "" {
		t.Error("a wider range opens the comment on one line of it")
	} else if _, got := s.Save(d, "both"); got != Added || s.Len() != 2 {
		t.Errorf("a wider range gives %v", got)
	}

	// Deleted while it was rewritten: what was written is not lost.
	d, _ = page().Edit(first.ID, nil)
	byID, _ := s.Edit(first.ID)
	if !s.Delete(first.ID) || s.Delete(first.ID) {
		t.Error("it can be deleted once")
	}
	if _, got := s.Save(d, d.Text); got != Nothing {
		t.Errorf("not changed, it comes back: %v", got)
	}
	for _, d := range []Draft{d, byID} {
		if it, got := s.Save(d, "new words"); got != Added || it.ID != first.ID || it.Place.New != (Lines{10, 10}) {
			t.Errorf("it comes back as %v, %+v", got, it)
		}
		s.Delete(first.ID)
	}
	if _, ok := s.Edit(first.ID); ok {
		t.Error("a comment that is gone can be edited")
	}
}

func TestStaleRewritten(t *testing.T) {
	s, f := NewSet(clock()), shop("cart.go")
	it := add(s, "cart.go", 10, "x")
	f.New = Text(strings.Replace(shopNew, "four()", "five()", 1))
	follow(t, s, uncommitted, f)
	p := s.Page(uncommitted, f, rowsOf(f))
	if len(p.Boxes) != 1 || !p.Boxes[0].Place.Stale || s.Stale() != 1 {
		t.Fatalf("the boxes are %+v", p.Boxes)
	}
	d, _ := p.Edit(it.ID, nil)
	if got, _ := s.Save(d, "y"); got.Place.Stale || got.Code.Rows[0].Text != "\tfive()" || got.Code.New != f.New.Text {
		t.Errorf("rewritten it is %+v", got)
	}
	if m := follow(t, s, uncommitted, f); len(m.Files) != 0 || s.Stale() != 0 {
		t.Errorf("then it moves: %+v", m)
	}
}

// TestWhereShown has a comment of each kind in each view.
func TestWhereShown(t *testing.T) {
	f := shop("cart.go")
	rows := rowsOf(f)
	gone, came := rowWith(t, rows, diff.Deleted, "one()"), rowWith(t, rows, diff.Added, "one(1)")
	whole := File{Path: f.Path, Old: f.New, New: f.New}
	for _, tt := range []struct {
		name     string
		in       View
		from, to int
		want     map[View]string
	}{
		{"a line that is there", uncommitted, came, came, map[View]string{uncommitted: "one(1)", branch: "one(1)", wholeFiles: "one(1)"}},
		{"a line that was deleted", uncommitted, gone, gone, map[View]string{uncommitted: "one()"}},
		{"both", uncommitted, gone, came, map[View]string{uncommitted: "one()/one(1)", branch: "one(1)", wholeFiles: "one(1)"}},
		{"commits", commits, came, came, map[View]string{commits: "one(1)"}},
		{"deleted in a branch", branch, gone, gone, map[View]string{branch: "one()"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := NewSet(clock())
			s.Save(s.Page(tt.in, f, rows).Start(tt.from, tt.to, nil), "x")
			for _, v := range []View{uncommitted, branch, {Scope: Branch, Base: "dev"}, {Scope: LastTurn}, wholeFiles, commits, {Scope: Commits, From: "1", To: "2"}} {
				f := f
				if v == wholeFiles {
					f = whole
				}
				rows := rowsOf(f)
				p := s.Page(v, f, rows)
				got := ""
				for _, b := range p.Boxes {
					var in []string
					for _, r := range rows[b.From : b.To+1] {
						in = append(in, strings.TrimSpace(r.Text))
					}
					got = strings.Join(in, "/")
				}
				want := tt.want[v]
				if v.Base == "dev" || v.Scope == LastTurn {
					want = tt.want[wholeFiles]
				}
				if got != want {
					t.Errorf("%+v shows it on %q, want %q", v, got, want)
				}
				if n := s.Count(v)["cart.go"]; n != len(p.Boxes) {
					t.Errorf("%+v counts %d", v, n)
				}
				// Where it is seen, the same lines open it.
				for _, b := range p.Boxes {
					if d := p.Start(b.From, b.To, nil); d.ID == "" {
						t.Errorf("%+v starts a second one", v)
					}
				}
			}
			if s.Len() != 1 {
				t.Errorf("there are %d", s.Len())
			}
		})
	}
}

func TestOrder(t *testing.T) {
	s := NewSet(clock())
	add(s, "b.go", 9, "b9")
	add(s, "a.go", 5, "a5")
	add(s, "b.go", 2, "b2")
	add(s, "z.go", 1, "z1")
	add(s, "c.go", 1, "c1")
	if got := texts(s.List(nil)); got != "a5|b2|b9|c1|z1" {
		t.Errorf("by name: %s", got)
	}
	if got := texts(s.List([]string{"z.go", "b.go"})); got != "z1|b2|b9|a5|c1" {
		t.Errorf("in the order of the files: %s", got)
	}
	want := map[string]int{"a.go": 1, "b.go": 2, "c.go": 1, "z.go": 1}
	if got := s.Count(uncommitted); !maps.Equal(got, want) {
		t.Errorf("the counts are %v", got)
	}
	s.Clear()
	if s.Len() != 0 || len(s.List(nil)) != 0 {
		t.Error("not all are deleted")
	}
}

func TestNextAndPrev(t *testing.T) {
	s, f := NewSet(clock()), shop("cart.go")
	rows := rowsOf(f)
	p := s.Page(uncommitted, f, rows)
	if _, ok := p.Next(0, ""); ok {
		t.Error("there is a next one of none")
	}
	if _, ok := p.Prev(9, ""); ok {
		t.Error("there is one before none")
	}
	for _, r := range [][2]int{{7, 7}, {2, 7}, {3, 3}} {
		s.Save(p.Start(r[0], r[1], nil), string(rune('a'+r[0])))
	}
	p = s.Page(uncommitted, f, rows)
	d, h, c := p.Boxes[0], p.Boxes[1], p.Boxes[2] // the last two end on one row
	if d.Text+h.Text+c.Text != "dhc" {
		t.Fatalf("the boxes are in the order %s%s%s", d.Text, h.Text, c.Text)
	}
	for _, tt := range []struct {
		row        int
		id         string
		next, prev string
	}{
		{0, "", "d", ""}, {3, "", "d", ""}, {4, "", "h", "d"}, {7, "", "h", "d"}, {8, "", "", "c"},
		{3, d.ID, "h", ""}, {7, h.ID, "c", "d"}, {7, c.ID, "", "h"}, {4, "gone", "h", "d"},
	} {
		next, _ := p.Next(tt.row, tt.id)
		prev, _ := p.Prev(tt.row, tt.id)
		if next.Text != tt.next || prev.Text != tt.prev {
			t.Errorf("from row %d and box %q: next %q, prev %q; want %q, %q", tt.row, tt.id, next.Text, prev.Text, tt.next, tt.prev)
		}
	}
	if b, ok := p.On(5); !ok || b.Text != "c" {
		t.Errorf("row 5 is in %q", b.Text)
	}
	if _, ok := p.On(8); ok {
		t.Error("row 8 is in a comment")
	}
}

func TestFoldedRowsAreLeftOut(t *testing.T) {
	s, f := NewSet(clock()), shop("cart.go")
	p := s.Page(uncommitted, f, rowsOf(f))
	d := p.Start(0, 6, func(n int) bool { return n > 0 && n < 6 })
	if len(d.Code.Rows) != 2 || d.Code.Range().New != (Lines{1, 6}) {
		t.Errorf("the code is %+v", d.Code.Rows)
	}
	if d := p.Start(1, 2, func(int) bool { return true }); len(d.Code.Rows) != 2 {
		t.Errorf("with all of it folded, the code is %+v", d.Code.Rows)
	}
}

// TestNoTextInLog logs and prints everything that has text of a comment or of
// a file in it.
func TestNoTextInLog(t *testing.T) {
	st, set := Open(t.TempDir(), "/shop"), NewSet(clock())
	f := File{Path: "cart.go", Old: Text("SECRET old\n"), New: Text("SECRET new\n")}
	rows := rowsOf(f)
	page := set.Page(uncommitted, f, rows)
	it, _ := set.Save(page.Start(0, 1, nil), "SECRET")
	page = set.Page(uncommitted, f, rows)
	c, _ := set.Unsaved()
	r := save(t, set, st)
	places, err := Follow(t.Context(), set.List(nil), Now{uncommitted, []File{f}})
	if err != nil {
		t.Fatal(err)
	}
	draft := page.Start(0, 1, nil)
	for _, v := range []any{
		it, &it, it.Comment, it.Code, *it.Code, draft, page.Boxes[0], f.New, r, c, places, set, page, st,
		f, &f, Now{uncommitted, []File{f}}, set.Move(places),
		set.List(nil), page.Boxes, []Comment{it.Comment}, []*Code{it.Code}, []Draft{draft}, []File{f}, []Version{f.New},
		map[string]Item{"a": it}, struct{ I Item }{it},
	} {
		var b bytes.Buffer
		slog.New(slog.NewJSONHandler(&b, nil)).Info("x", "v", v)
		slog.New(slog.NewTextHandler(&b, nil)).Info("x", "v", v)
		if got := b.String(); strings.Contains(got, "SECRET") || strings.Contains(got, "PANIC") || strings.Contains(got, "!ERROR") {
			t.Errorf("a %T is logged as %s", v, got)
		}
	}
	for _, v := range []any{it, it.Code, draft, f, set.List(nil), page.Boxes, []File{f}} {
		if got := fmt.Sprintf("%v %+v %s", v, v, v); strings.Contains(got, "SECRET") {
			t.Errorf("a %T is printed as %s", v, got)
		}
	}
	if got := fmt.Sprint(it); !strings.Contains(got, it.ID) {
		t.Errorf("a comment is printed as %s", got)
	}
}
