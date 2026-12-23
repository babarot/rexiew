package comment

import (
	"fmt"
	"slices"
	"testing"

	"github.com/babarot/rexiew/internal/diff"
)

// TestSeveralViews has comments from several views, whose deleted lines are
// each in another version, and follows them in all the orders the views can
// come in. No comment is stale only because of the view that comes first.
func TestSeveralViews(t *testing.T) {
	const now = "one\ntwo\nthree\nfour\n"
	inHead := File{Path: "a", Old: Text("one\nhead\nthree\nfour\n"), New: Text(now)}
	inMain := File{Path: "a", Old: Text("one\nmain\nthree\n"), New: Text(now)}
	s := NewSet(clock())
	write := func(v View, f File, k diff.Kind, first, last string) {
		t.Helper()
		rows := rowsOf(f)
		from := rowWith(t, rows, k, first)
		to := slices.IndexFunc(rows, func(r diff.Row) bool { return r.Text == last })
		s.Save(s.Page(v, f, rows).Start(from, to, nil), fmt.Sprint(v.Scope, " ", first, "-", last))
	}
	write(uncommitted, inHead, diff.Deleted, "head", "head")
	write(uncommitted, inHead, diff.Deleted, "head", "two")
	write(branch, inMain, diff.Deleted, "main", "main")
	write(branch, inMain, diff.Added, "four", "four")
	write(commits, inMain, diff.Deleted, "main", "main")

	// All of it moves down by a line, in the old versions as well.
	moved := func(f File) File {
		return File{Path: f.Path, Old: Text("zero\n" + f.Old.Text), New: Text("zero\n" + f.New.Text)}
	}
	head, main := Now{uncommitted, []File{moved(inHead)}}, Now{branch, []File{moved(inMain)}}
	for _, nows := range [][]Now{{head, main}, {main, head}} {
		c := s.Copy()
		p, err := Follow(t.Context(), c.List(nil), nows...)
		if err != nil {
			t.Fatal(err)
		}
		c.Move(p)
		code, err := CodeNow(t.Context(), c.List(nil), nows...)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for n, i := range c.List(nil) {
			lines := ""
			for _, l := range code[n] {
				lines += " " + []string{" ", "-", "+"}[l.Kind] + l.Text
			}
			got[i.Text] = fmt.Sprint(i.Place.Old, i.Place.New, i.Place.Stale, lines)
		}
		for says, want := range map[string]string{
			"uncommitted head-head": "{3 3} {0 0} false -head",
			"uncommitted head-two":  "{3 3} {3 3} false -head +two",
			"branch main-main":      "{3 3} {0 0} false -main",
			"branch four-four":      "{0 0} {5 5} false +four",
			"commits main-main":     "{2 2} {0 0} false -main",
		} {
			if got[says] != want {
				t.Errorf("%s first: %q is %s, want %s", nows[0].View.Scope, says, got[says], want)
			}
		}
	}

	// With its own view not known, one on deleted lines stays where it was, and
	// one on lines of the file as it is now goes along.
	follow(t, s, uncommitted, moved(inHead))
	for _, i := range s.List(nil) {
		at := i.Place
		switch i.Text {
		case "branch main-main":
			if at.Old != (Lines{2, 2}) || at.Stale {
				t.Errorf("without its view it is at %+v", at)
			}
		case "branch four-four":
			if at.New != (Lines{5, 5}) || at.Stale {
				t.Errorf("the line that is there is at %+v", at)
			}
		}
	}
	if m := follow(t, s, commits, inMain); m.Files != nil || m.Again {
		t.Errorf("the versions of commits moved %+v", m)
	}
}
