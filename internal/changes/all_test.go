package changes

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/highlight"
)

// tree is a working tree with files of the names 1, 2 and so on, as many as the
// world has lines.
type tree struct {
	*world
	lists int
}

func (w *tree) Listing(ctx context.Context, most int) (git.Listing, error) {
	w.lists++
	lines, took, fail := w.now()
	if err := sleepUntil(ctx, time.Now().Add(took)); err != nil {
		return git.Listing{}, err
	}
	if w.onSnapshot != nil {
		w.onSnapshot()
	}
	l := git.Listing{Left: max(lines-most, 0)}
	for i := range min(lines, most) {
		l.Paths = append(l.Paths, fmt.Sprint(i+1))
	}
	return l, fail
}

func (w *tree) InFolder(string) (git.Inside, error) { return git.Inside{}, nil }

func (w *tree) KindOf(string) (git.Kind, string, error) { return git.Regular, "", nil }

func (w *tree) ReadFile(string) (git.Content, git.Skip, error) {
	return git.Content{}, git.NotSkipped, nil
}

func inTree(t *testing.T, test func(t *testing.T, w *tree, next func(d time.Duration) (AllUpdate, error), a *All)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := &tree{world: &world{took: 10 * time.Millisecond}}
		w.write(1)
		a := newAll(w, func() watcher { return &worldWatch{w: w.world} }, quiet)
		test(t, w, func(d time.Duration) (AllUpdate, error) {
			ctx, stop := context.WithTimeoutCause(t.Context(), d, errQuiet)
			defer stop()
			return a.Next(ctx)
		}, a)
	})
}

func TestAll(t *testing.T) {
	inTree(t, func(t *testing.T, w *tree, next func(time.Duration) (AllUpdate, error), a *All) {
		want := func(what string, n int) *git.Listing {
			t.Helper()
			u, err := next(time.Minute)
			if err != nil || u.Err != nil || u.Files == nil || len(u.Files.Paths) != n {
				t.Fatalf("%s: %+v, %v, want %d files", what, u, err, n)
			}
			return u.Files
		}
		quiet := func(what string) {
			t.Helper()
			if u, err := next(time.Hour); !errors.Is(err, errQuiet) {
				t.Fatalf("%s: %+v, %v", what, u, err)
			}
		}
		first := want("at first", 1)
		quiet("nothing happens")
		if w.lists != 1 {
			t.Errorf("%d listings", w.lists)
		}
		w.write(1)
		if again := want("a file was written", 1); again != first {
			t.Error("the same files are another listing")
		}
		w.onSnapshot = func() { // one is made when git has gone by already
			w.onSnapshot = nil
			w.write(3)
		}
		w.write(2)
		want("another file", 2)
		want("one made during the listing", 3)
		quiet("all is told")

		a.Refresh()
		a.Refresh()
		want("asked for", 3)
		quiet("asked for once")

		w.set(0, errors.New("no git"))
		w.write(4)
		for range 3 {
			if u, err := next(time.Minute); err != nil || u.Err == nil || u.Files == nil || len(u.Files.Paths) != 3 {
				t.Fatalf("a failure: %+v, %v", u, err)
			}
		}
		w.set(0, nil)
		want("back", 4)
	})
}

// TestAllLeft ends a Next at any moment: the next one has what is new.
func TestAllLeft(t *testing.T) {
	for ms := range 30 {
		inTree(t, func(t *testing.T, w *tree, next func(time.Duration) (AllUpdate, error), a *All) {
			if _, err := next(time.Minute); err != nil {
				t.Fatal(err)
			}
			w.write(2)
			a.Refresh()
			if u, err := next(time.Duration(ms) * time.Millisecond); err == nil {
				if len(u.Files.Paths) != 2 {
					t.Fatalf("%v", u.Files)
				}
				return
			}
			if u, err := next(time.Minute); err != nil || len(u.Files.Paths) != 2 {
				t.Fatalf("after %d ms: %+v, %v", ms, u, err)
			}
		})
	}
}

func TestAllRests(t *testing.T) {
	inTree(t, func(t *testing.T, w *tree, next func(time.Duration) (AllUpdate, error), _ *All) {
		w.set(time.Second, nil)
		start := time.Now()
		for range 5 {
			w.write(1)
			if _, err := next(time.Minute); err != nil {
				t.Fatal(err)
			}
		}
		if took := time.Since(start); took < 80*time.Second {
			t.Errorf("5 listings of a second in %v", took)
		}
	})
}

func TestAllRead(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a.go", "package a\n\nvar x = 1\n")
	gittest.Write(t, dir, "bin", "a\x00b")
	gittest.Write(t, dir, "long", strings.Repeat("\n", git.MaxFileLines+1))
	gittest.Write(t, dir, "empty", "")
	gittest.Write(t, dir, "folder/a", "x\n")
	gittest.Write(t, dir, ".gitignore", "*.log\n")
	for name, to := range map[string]string{"link": "a.go", "out": "../../secret", "broken": "nothing"} {
		if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	a := NewAll(open(t, dir), quiet)
	u, err := a.Next(t.Context())
	want := []string{".gitignore", "a.go", "bin", "broken", "empty", "folder/a", "link", "long", "out"}
	if err != nil || u.Err != nil || !slices.Equal(u.Files.Paths, want) {
		t.Fatalf("Next = %+v, %v", u, err)
	}
	for path, want := range map[string]Entry{
		"a.go":   {},
		"empty":  {},
		"bin":    {File: File{File: git.File{Skip: git.Binary}}},
		"long":   {File: File{File: git.File{Skip: git.TooManyLines}}},
		"link":   {Kind: git.Link, To: "a.go"},
		"out":    {Kind: git.Link, To: filepath.FromSlash("../../secret")},
		"broken": {Kind: git.Link, To: "nothing"},
		"folder": {Kind: git.Folder},
		"gone":   {Gone: true},
		"a.go/x": {Gone: true},
	} {
		e, err := a.Read(t.Context(), path)
		if err != nil || e.Kind != want.Kind || e.To != want.To || e.Gone != want.Gone || e.Skip != want.Skip || e.Path != path {
			t.Errorf("Read(%q) = %+v, %v", path, e, err)
		}
	}
	if _, err := a.Read(t.Context(), "../secret"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file outside: %v", err)
	}

	e, err := a.Read(t.Context(), "a.go")
	if err != nil {
		t.Fatal(err)
	}
	p := NewPreparer(highlight.New(), quiet)
	text, err := p.Text(t.Context(), e.File)
	if err != nil || len(text.Rows) != 3 || text.Added+text.Deleted != 0 || text.Rows[2].New != 3 || text.Rows[2].Old != 3 {
		t.Errorf("Text = %+v, %v", text, err)
	}
	c, err := p.Colors(t.Context(), e.File)
	if err != nil || len(c.Row(text.Rows[0])) == 0 {
		t.Errorf("Colors = %+v, %v", c, err)
	}
}
