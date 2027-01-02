package comment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/diff"
)

// codeOf follows the comments of s and gives the code of the first.
func codeOf(t *testing.T, s *Set, v View, files ...File) string {
	t.Helper()
	follow(t, s, v, files...)
	code, err := CodeNow(t.Context(), s.List(nil), Now{View: v, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range code[0] {
		out = append(out, []string{" ", "-", "+"}[l.Kind]+l.Text)
	}
	return strings.Join(out, "|")
}

func TestCodeNow(t *testing.T) {
	was := File{Path: "a", Old: Text("a\nb\nc\nd\ne\nf\n"), New: Text("a\nB\nc\nd\ne\nf\n")}
	rows := rowsOf(was) // a -b +B c d e f
	all := func(int) bool { return false }
	for _, c := range []struct {
		name     string
		from, to int
		folded   func(int) bool
		view     View
		now      File
		want     string
	}{
		{"as it was", 0, 6, all, uncommitted, was, " a|-b|+B| c| d| e| f"},
		{"folded lines stay out, new ones do not", 1, 6, func(n int) bool { return n == 4 }, uncommitted,
			File{Path: "a", Old: was.Old, New: Text("0\na\nB\nc\nd\nnew\r\ne\nf\n")}, "-b|+B| c|+new| e| f"},
		{"committed", 1, 3, all, uncommitted, File{Path: "a", Old: was.New, New: was.New}, " B| c"},
		{"in another view the marks are as they were", 1, 3, all, wholeFiles,
			File{Path: "a", Old: Text("a\nB\nx\nc\n"), New: Text("a\nB\nx\nc\n")}, "-b|+B|+x| c"},
		{"stale", 2, 3, all, uncommitted, File{Path: "a", Old: was.Old, New: Text("a\nBB\nc\nd\n")}, "+B| c"},
		{"deleted lines", 1, 1, all, uncommitted, File{Path: "a", Old: Text("0\na\nb\nc\n"), New: Text("a\n")}, "-b"},
		{"not told of", 2, 2, all, uncommitted, shop("other"), "+B"},
	} {
		s := NewSet(clock())
		s.Save(s.Page(uncommitted, was, rows).Start(c.from, c.to, c.folded), "hm")
		if got := codeOf(t, s, c.view, c.now); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// Without a last newline, and with the versions of commits.
	s, f := NewSet(clock()), File{Path: "a", Old: Text(""), New: Text("x")}
	s.Save(s.Page(commits, f, rowsOf(f)).Start(0, 0, nil), "hm")
	if got := codeOf(t, s, uncommitted, f); got != "+x" {
		t.Errorf("of commits: %q", got)
	}
}

// TestCodeNowRandom compares the code of whole ranges with what a diff shows.
func TestCodeNowRandom(t *testing.T) {
	for n := range 500 {
		word := func(k int) string { return string(rune('a' + (n*7+k*k*31+n*k)%5)) }
		var a, b []string
		for k := range 12 {
			a = append(a, word(k)+"\n")
			if (n>>(k%11))&1 == 0 {
				b = append(b, word(k)+"\n")
			}
			if (n*5>>(k%13))&3 == 3 {
				b = append(b, "new\n")
			}
		}
		if len(b) == 0 {
			continue
		}
		f := File{Path: "a", Old: Text(strings.Join(a, "")), New: Text(strings.Join(a, ""))}
		s := NewSet(clock())
		s.Save(s.Page(uncommitted, f, rowsOf(f)).Start(n%6, n%6+n%7, nil), "hm")
		now := File{Path: "a", Old: f.Old, New: Text(strings.Join(b, ""))}
		got := codeOf(t, s, uncommitted, now)
		i := s.List(nil)[0]
		if i.Place.Stale {
			continue
		}
		var want []string
		for _, r := range rowsOf(now) {
			if r.Kind != diff.Deleted && i.Place.New.has(r.New) {
				want = append(want, []string{" ", "-", "+"}[r.Kind]+r.Text)
			}
		}
		if got != strings.Join(want, "|") {
			t.Fatalf("%d: %q, want %q", n, got, want)
		}
	}
}

func TestNoCodeInLog(t *testing.T) {
	l := CodeLine{Text: "SECRET"}
	j, _ := json.Marshal([]CodeLine{l})
	var b bytes.Buffer
	slog.New(slog.NewTextHandler(&b, nil)).Info("x", "one", l, "all", []CodeLine{l})
	if got := fmt.Sprintf("%s %s %v %+v", &b, j, l, []CodeLine{l}); strings.Contains(got, "SECRET") {
		t.Errorf("it is told as %s", got)
	}
}

func TestCopy(t *testing.T) {
	s := NewSet(clock())
	one, two := add(s, "cart.go", 1, "one"), add(s, "cart.go", 2, "two")
	c := s.Copy()
	c.Delete(one.ID)
	d, _ := s.Edit(two.ID)
	s.Save(d, "zwei")
	if a, b := texts(s.List(nil)), texts(c.List(nil)); a != "one|zwei" || b != "two" {
		t.Errorf("one has %q and its copy %q", a, b)
	}
	c.DeleteUnchanged([]Comment{two.Comment})
	s.DeleteUnchanged([]Comment{one.Comment, two.Comment})
	if a, b := texts(s.List(nil)), texts(c.List(nil)); a != "zwei" || b != "" {
		t.Errorf("after deleting what is unchanged, one has %q and its copy %q", a, b)
	}

	// What one writes for both is not written again by the other, when it is
	// gone from the file by then.
	st := Open(t.TempDir(), "/shop")
	s = NewSet(clock())
	one = add(s, "cart.go", 1, "one")
	c = s.Copy()
	save(t, s, st)
	other := load(t, st)
	other.Delete(one.ID)
	save(t, other, st)
	save(t, c, st)
	if got := texts(load(t, st).List(nil)); got != "" || c.Len() != 0 {
		t.Errorf("the file has %q again, and the copy %d comments", got, c.Len())
	}
}

func TestLockSend(t *testing.T) {
	dir := t.TempDir()
	a, b := Open(dir, "/shop"), Open(dir, "/shop")
	unlock, err := a.LockSend()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Store{a, b} {
		if _, err := s.LockSend(); !errors.Is(err, ErrSending) {
			t.Errorf("got %v", err)
		}
	}
	other, err := Open(dir, "/other").LockSend()
	if err != nil {
		t.Fatalf("another worktree: %v", err)
	}
	other()
	unlock()
	// On Windows the files stay, as one cannot be removed while it is open.
	if left := names(t, dir); len(left) != 0 && runtime.GOOS != "windows" {
		t.Errorf("left behind: %q", left)
	}
	// One that was killed leaves the file.
	if err := os.WriteFile(b.path()+sendMark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if unlock, err = b.LockSend(); err != nil {
		t.Fatal(err)
	}
	unlock()

	// The file comes and goes, and still only one has the lock at a time.
	var in, got atomic.Int32
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			s := Open(dir, "/shop")
			for range 150 {
				unlock, err := s.LockSend()
				if errors.Is(err, ErrSending) {
					continue
				}
				if err != nil {
					t.Error(err)
					return
				}
				if in.Add(1) != 1 {
					t.Error("two have the lock")
				}
				got.Add(1)
				time.Sleep(10 * time.Microsecond)
				in.Add(-1)
				unlock()
			}
		})
	}
	all.Wait()
	if got.Load() == 0 {
		t.Error("nobody got the lock")
	}
}
