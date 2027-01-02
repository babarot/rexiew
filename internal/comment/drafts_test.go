package comment

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// keeping is a rexiew on /shop that keeps drafts.
func keeping(dir string) (*Store, *Drafts) {
	st := Open(dir, "/shop")
	return st, st.Drafts(OpenSent(dir, "/shop", time.Now))
}

// keepNow has what set has not saved in the file.
func keepNow(t *testing.T, d *Drafts, n int, set *Set) {
	t.Helper()
	c, _ := set.Unsaved()
	if err := d.Keep(n, c); err != nil {
		t.Fatal(err)
	}
}

// die has the system let go of what d has, as when its program is killed.
func die(d *Drafts) { _ = d.lock.Close() }

func draftFiles(t *testing.T, dir string) []string {
	t.Helper()
	if !exists(filepath.Join(dir, "comments")) {
		return nil
	}
	return slices.DeleteFunc(names(t, dir), func(n string) bool { return !strings.Contains(n, draftMark) })
}

// TestTakeIn goes through what can have become of a comment after it was kept.
// Each is taken in twice, as when the one who takes it in is killed halfway.
func TestTakeIn(t *testing.T) {
	begin := func(set *Set) Draft {
		f := shop("cart.go")
		return set.Page(uncommitted, f, rowsOf(f)).Start(0, 0, nil)
	}
	for _, tt := range []struct {
		name string
		// write is what the rexiew did that is ended after that, and then what
		// others did since.
		write func(t *testing.T, st *Store, set *Set)
		then  func(t *testing.T, st *Store, set *Set)
		want  string
	}{
		{"new", func(_ *testing.T, _ *Store, set *Set) { set.Save(begin(set), "a") }, nil, "a"},
		{"new and saved", func(_ *testing.T, _ *Store, set *Set) { set.Save(begin(set), "a") },
			func(t *testing.T, st *Store, set *Set) { save(t, set, st) }, "a"},
		{"new, saved and changed", func(_ *testing.T, _ *Store, set *Set) { set.Save(begin(set), "a") },
			func(t *testing.T, st *Store, set *Set) {
				save(t, set, st)
				d, _ := set.Edit(set.List(nil)[0].ID)
				set.Save(d, "b")
				save(t, set, st)
			}, "b"},
		{"new, saved and sent", func(_ *testing.T, _ *Store, set *Set) { set.Save(begin(set), "a") },
			func(t *testing.T, st *Store, set *Set) { save(t, set, st); sendThem(t, st, set) }, ""},
		{"rewritten", func(t *testing.T, st *Store, set *Set) { rewriteSaved(t, st, set, begin(set)) }, nil, "b"},
		{"rewritten and saved", func(t *testing.T, st *Store, set *Set) { rewriteSaved(t, st, set, begin(set)) },
			func(t *testing.T, st *Store, set *Set) { save(t, set, st) }, "b"},
		{"rewritten, saved and sent", func(t *testing.T, st *Store, set *Set) { rewriteSaved(t, st, set, begin(set)) },
			func(t *testing.T, st *Store, set *Set) { save(t, set, st); sendThem(t, st, set) }, ""},
		{"rewritten, and sent as it was", func(t *testing.T, st *Store, set *Set) { rewriteSaved(t, st, set, begin(set)) },
			func(t *testing.T, st *Store, _ *Set) { sendThem(t, st, load(t, st)) }, "b"},
		{"rewritten, and deleted elsewhere", func(t *testing.T, st *Store, set *Set) { rewriteSaved(t, st, set, begin(set)) },
			func(t *testing.T, st *Store, _ *Set) { other := load(t, st); other.Clear(); save(t, other, st) }, "b"},
		{"rewritten in both", func(t *testing.T, st *Store, set *Set) { rewriteSaved(t, st, set, begin(set)) },
			func(t *testing.T, st *Store, _ *Set) {
				other := load(t, st)
				d, _ := other.Edit(other.List(nil)[0].ID)
				other.Save(d, "c")
				save(t, other, st)
			}, "b|c"},
		{"rewritten before it was saved", func(_ *testing.T, _ *Store, set *Set) {
			it, _ := set.Save(begin(set), "a")
			d, _ := set.Edit(it.ID)
			set.Save(d, "b")
		}, nil, "b"},
		{"deleted", func(t *testing.T, st *Store, set *Set) {
			set.Save(begin(set), "a")
			save(t, set, st)
			set.Clear()
		}, nil, "a"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			st, d := keeping(dir)
			set := NewSet(clock())
			tt.write(t, st, set)
			keepNow(t, d, 1, set)
			var kept []byte
			if d.filled {
				kept, _ = os.ReadFile(st.draft(d.id))
			}
			if tt.then != nil {
				tt.then(t, st, set)
			}
			if d.lock != nil {
				die(d)
			}
			for range 2 {
				next, nd := keeping(dir)
				got := load(t, next)
				list := strings.Split(texts(got.List(nil)), "|")
				slices.Sort(list)
				if strings.Join(list, "|") != tt.want {
					t.Errorf("there is %q, want %q", list, tt.want)
				}
				if left := draftFiles(t, dir); len(left) > 0 {
					t.Errorf("left are %q", left)
				}
				nd.Close()
				if kept != nil { // as if it was not emptied
					write(t, st.draft(d.id), kept)
				}
			}
		})
	}
}

func rewriteSaved(t *testing.T, st *Store, set *Set, d Draft) {
	t.Helper()
	it, _ := set.Save(d, "a")
	save(t, set, st)
	d, _ = set.Edit(it.ID)
	set.Save(d, "b")
}

// sendThem has the comments of set sent.
func sendThem(t *testing.T, st *Store, set *Set) {
	t.Helper()
	sent, sst := NewSet(time.Now), OpenSent(filepath.Dir(st.dir), "/shop", time.Now)
	for _, c := range Records(set.List(nil), Sent{Send: "s", At: time.Now(), To: "claude"}) {
		sent.Add(c)
	}
	save(t, sent, sst)
	set.Clear()
	save(t, set, st)
}

// TestDraftsOfOthers leaves those of a rexiew that runs alone, and has Next tell of
// them once it ended.
func TestDraftsOfOthers(t *testing.T) {
	dir := t.TempDir()
	_, a := keeping(dir)
	set := NewSet(clock())
	add(set, "cart.go", 1, "half a wo")
	keepNow(t, a, 2, set)
	add(set, "cart.go", 2, "older")
	keepNow(t, a, 1, set) // comes late

	st, b := keeping(dir)
	st.every = time.Millisecond
	if got := load(t, st); got.Len() != 0 {
		t.Fatalf("it took %q from one that runs", texts(got.List(nil)))
	}
	time.AfterFunc(30*time.Millisecond, func() { die(a) })
	r, err := st.Next(t.Context())
	if err != nil || r.Len() != 1 || r.comments[0].Text != "half a wo" {
		t.Errorf("got %+v, %v", r.comments, err)
	}
	b.Close()
	if left := draftFiles(t, dir); len(left) > 0 {
		t.Errorf("left are %q", left)
	}
}

// TestDraftsEmptied leaves nothing of what was saved or dropped, and keeps at the
// end what was not.
func TestDraftsEmptied(t *testing.T) {
	dir := t.TempDir()
	st, d := keeping(dir)
	set := NewSet(clock())
	keepNow(t, d, 1, set)
	if left := draftFiles(t, dir); len(left) > 0 {
		t.Errorf("nothing to keep makes %q", left)
	}
	for n := range 3 {
		add(set, "cart.go", 1+n, "a")
		keepNow(t, d, 10+2*n, set)
		save(t, set, st)
		keepNow(t, d, 11+2*n, set)
		if exists(st.draft(d.id)) {
			t.Fatal("it is there still")
		}
	}
	add(set, "cart.go", 5, "last")
	keepNow(t, d, 20, set)
	d.Close()
	d.Close()
	keepNow(t, d, 21, NewSet(clock()))
	st, d = keeping(dir)
	if got := load(t, st); got.Len() != 4 {
		t.Errorf("there are %d", got.Len())
	}
	d.Close()
	if left := draftFiles(t, dir); len(left) > 0 {
		t.Errorf("left are %q", left)
	}
}

// TestDraftsOnce has many rexiew begin at the same time, and what was left is
// there once.
func TestDraftsOnce(t *testing.T) {
	for range 20 {
		dir := t.TempDir()
		_, d := keeping(dir)
		set := NewSet(clock())
		add(set, "cart.go", 1, "one")
		keepNow(t, d, 1, set)
		die(d)
		var all sync.WaitGroup
		for range 6 {
			all.Go(func() {
				st, own := keeping(dir)
				if _, err := st.Load(t.Context()); err != nil {
					t.Error(err)
				}
				mine := NewSet(clock())
				add(mine, "cart.go", 2, "own")
				c, _ := mine.Unsaved()
				if err := own.Keep(1, c); err != nil {
					t.Error(err)
				}
				if err := own.Keep(2, Changes{}); err != nil {
					t.Error(err)
				}
				own.Close()
			})
		}
		all.Wait()
		if got := texts(load(t, Open(dir, "/shop")).List(nil)); got != "one" {
			t.Fatalf("there is %q", got)
		}
	}
}

// TestDraftsKilled has a rexiew killed while it writes: what it had kept is there.
func TestDraftsKilled(t *testing.T) {
	for range 5 {
		dir := t.TempDir()
		c := run(t, "draft", dir)
		there := func(name string) bool {
			return !strings.HasSuffix(name, draftLock) && !strings.HasSuffix(name, draftNew)
		}
		for until := time.Now().Add(20 * time.Second); !slices.ContainsFunc(draftFiles(t, dir), there); time.Sleep(time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal("it keeps nothing")
			}
		}
		time.Sleep(20 * time.Millisecond)
		_ = c.Process.Kill()
		_ = c.Wait()
		st, d := keeping(dir)
		got := texts(load(t, st).List(nil))
		if got == "" || strings.Trim(got, "x") != "" {
			t.Errorf("there is %q", got)
		}
		d.Close()
		if left := draftFiles(t, dir); len(left) > 0 {
			t.Errorf("left are %q", left)
		}
	}
}

// TestDraftsUnreadable leaves a file that is not understood, tells of it once, and
// goes on.
func TestDraftsUnreadable(t *testing.T) {
	for name, content := range map[string]string{"garbage": "SECRET", "newer": `{"format":99,"comments":{"x":1}}`} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			st, d := keeping(dir)
			st.every = time.Millisecond
			write(t, st.draft("X"), []byte(content))
			set := load(t, st)
			if _, err := st.Next(t.Context()); err == nil || strings.Contains(err.Error(), "SECRET") {
				t.Errorf("Next tells %v", err)
			}
			add(set, "cart.go", 1, "one")
			save(t, set, st)
			ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer stop()
			if r, err := st.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("then it tells %+v, %v", r, err)
			}
			if b, _ := os.ReadFile(st.draft("X")); string(b) != content {
				t.Errorf("it has %q now", b)
			}
			d.Close()
		})
	}
	// The comments cannot be read yet: it stays until they can.
	dir := t.TempDir()
	_, d := keeping(dir)
	set := NewSet(clock())
	add(set, "cart.go", 1, "one")
	keepNow(t, d, 1, set)
	die(d)
	st, _ := keeping(dir)
	st.every = time.Millisecond
	write(t, st.path(), []byte(`{"format":99}`))
	if _, err := st.Load(t.Context()); !errors.Is(err, ErrNewer) {
		t.Errorf("got %v", err)
	}
	if err := os.Remove(st.path()); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if r, err := st.Next(t.Context()); err == nil && r.Len() == 1 {
			return
		}
	}
	t.Error("it was not taken in")
}

func TestCleanDrafts(t *testing.T) {
	dir, here := t.TempDir(), t.TempDir()
	now := time.Now()
	for _, worktree := range []string{"/gone", here} {
		st := Open(dir, worktree)
		d := st.Drafts(OpenSent(dir, worktree, time.Now))
		set := NewSet(clock())
		add(set, "cart.go", 1, "one")
		keepNow(t, d, 1, set)
		die(d)
	}
	st, _ := keeping(dir)
	for _, tt := range []struct {
		at   time.Time
		want int
	}{{now, 4}, {now.Add(keepFor + time.Hour), 2}} {
		if err := st.Clean(t.Context(), tt.at); err != nil {
			t.Error(err)
		}
		if left := draftFiles(t, dir); len(left) != tt.want {
			t.Errorf("left are %q", left)
		}
	}
}
