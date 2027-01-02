package watch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

// The tests of Next run in synctest, whose clock jumps ahead when all wait. So
// a second costs nothing, and that nothing comes is known, not guessed.

var both = Change{Files: true, Refs: true}

var errNothing = errors.New("nothing changed")

// next is what Next gives, or no Change when nothing comes for two minutes,
// which is longer than Next ever waits between two checks.
func next(t *testing.T, w *Watcher) Change {
	t.Helper()
	ctx, cancel := context.WithTimeoutCause(t.Context(), 2*time.Minute, errNothing)
	defer cancel()
	ch, err := w.Next(ctx)
	if err != nil && !errors.Is(err, errNothing) {
		t.Fatal(err)
	}
	return ch
}

func want(t *testing.T, w *Watcher, what string, want Change) {
	t.Helper()
	if got := next(t, w); got != want {
		t.Errorf("%s: Next = %+v, want %+v", what, got, want)
	}
}

func open(t *testing.T, dir string, env xdg.Env) *git.Repo {
	t.Helper()
	r, err := git.Open(t.Context(), env, slog.New(slog.DiscardHandler), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// started is a Watcher that knows how dir is now.
func started(t *testing.T, r *git.Repo) *Watcher {
	t.Helper()
	w := New(r, slog.New(slog.DiscardHandler))
	want(t, w, "the first call", both)
	want(t, w, "the second call", Change{})
	return w
}

// fill makes a repository in dir with a commit on main and another on feat,
// which is checked out, and things that git leaves out.
func fill(t *testing.T, dir string, args ...string) {
	t.Helper()
	gittest.Init(t, dir, args...)
	gittest.Write(t, dir, ".gitignore", "build/\n*.log\n")
	gittest.Write(t, dir, "a.txt", "one\n")
	gittest.Write(t, dir, "src/b.txt", "bee\n")
	gittest.Commit(t, dir, "a")
	gittest.Git(t, dir, "checkout", "-q", "-b", "feat")
	gittest.Write(t, dir, "a.txt", "one\ntwo\n")
	gittest.Commit(t, dir, "b")
	gittest.Git(t, dir, "branch", "other", "main")
}

// clutter adds what is not committed.
func clutter(t *testing.T, dir string) {
	t.Helper()
	gittest.Write(t, dir, "build/out", "x\n")
	gittest.Write(t, dir, "logs/a.log", "x\n")
	for _, d := range []string{"empty/below", "logs/build"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// layouts are the ways a repository keeps its refs, by name. Each gives the
// working tree of a new repository.
type layouts map[string]func(t *testing.T) string

// allLayouts makes one repository of each format, and the layouts copy it:
// making each from nothing would run git ten times as often.
func allLayouts(t *testing.T) layouts {
	t.Helper()
	made := t.TempDir()
	fill(t, filepath.Join(made, "files"))
	formats := map[string]string{"": "files"}
	if hasReftable(t) {
		fill(t, filepath.Join(made, "reftable"), "--ref-format=reftable")
		formats[", reftable"] = "reftable"
	}
	all := layouts{}
	for name, from := range formats {
		repo := func(t *testing.T) string {
			t.Helper()
			dir := filepath.Join(t.TempDir(), "repo")
			if err := os.CopyFS(dir, os.DirFS(filepath.Join(made, from))); err != nil {
				t.Fatal(err)
			}
			return dir
		}
		if from == "files" { // with tables, the linked worktree has all there is
			all["plain"] = repo
		}
		all["linked worktree"+name] = func(t *testing.T) string {
			t.Helper()
			dir := repo(t)
			gittest.Git(t, dir, "checkout", "-q", "main")
			wt := filepath.Join(filepath.Dir(dir), "wt")
			gittest.Git(t, dir, "worktree", "add", "-q", wt, "feat")
			return wt
		}
	}
	return all
}

func plain(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	fill(t, dir)
	return dir
}

func hasReftable(t *testing.T) bool {
	t.Helper()
	_, err := run.Output(t.Context(), run.Cmd{
		Name: "git", Args: []string{"init", "-q", "--ref-format=reftable", t.TempDir()}, Env: gittest.Env(t),
	})
	if err != nil {
		t.Logf("not tested, as this git has no reftable: %v", err)
	}
	return err == nil
}

func write(name, text string) func(*testing.T, string) {
	return func(t *testing.T, dir string) { gittest.Write(t, dir, name, text) }
}

func gitCmd(args ...string) func(*testing.T, string) {
	return func(t *testing.T, dir string) { gittest.Git(t, dir, args...) }
}

func do(steps ...func(*testing.T, string)) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		for _, step := range steps {
			step(t, dir)
		}
	}
}

func remove(name string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}

// replace is how many editors save: they write a new file and move it over the
// old one. This one also keeps the size and the time, so that only the file
// itself is another.
func replace(t *testing.T, dir string) {
	old, tmp := filepath.Join(dir, "a.txt"), filepath.Join(dir, "a.log")
	fi, err := os.Stat(old)
	if err != nil {
		t.Fatal(err)
	}
	gittest.Write(t, dir, "a.log", strings.Repeat("x", int(fi.Size())))
	if err := errors.Join(os.Chtimes(tmp, fi.ModTime(), fi.ModTime()), os.Rename(tmp, old)); err != nil {
		t.Fatal(err)
	}
}

func many(t *testing.T, dir string) {
	for i := range 50 {
		gittest.Write(t, dir, fmt.Sprintf("many/%d/f%d", i%5, i), "x\n")
	}
}

func TestNext(t *testing.T) {
	t.Parallel()
	files, refs := Change{Files: true}, Change{Refs: true}
	all := allLayouts(t)
	for _, tt := range []struct {
		name         string
		before, edit func(*testing.T, string)
		want         Change
	}{
		{"nothing", nil, do(), Change{}},
		{"edit", nil, write("src/b.txt", "longer\n"), files},
		{"edit an untracked file", write("new", "n\n"), write("new", "more\n"), files},
		{"new file", nil, write("src/new", "n\n"), files},
		{"new file in new folders", nil, write("x/y/z", "n\n"), files},
		{"new file in an empty folder", nil, write("empty/below/new", "n\n"), files},
		{"new file beside ignored ones", nil, write("logs/new", "n\n"), files},
		{"delete", nil, remove("src/b.txt"), files},
		{"save by moving", nil, replace, files},
		{"many files", nil, many, files},
		{"ignored file", nil, write("src/x.log", "x\n"), Change{}},
		{"ignored folder", nil, write("build/more/x", "x\n"), Change{}},
		{"ignored folder in an untracked one", nil, write("logs/build/x", "x\n"), Change{}},
		{"stop ignoring", nil, write(".gitignore", "build/\n"), files},
		{"commit", write("a.txt", "three\n"), gitCmd("commit", "-qam", "c"), both},
		{"empty commit", nil, gitCmd("commit", "-q", "--allow-empty", "-m", "c"), refs},
		{"commit without a log", gitCmd("config", "core.logAllRefUpdates", "false"),
			gitCmd("commit", "-q", "--allow-empty", "-m", "c"), refs},
		{"commit on a detached HEAD", gitCmd("checkout", "-q", "--detach"),
			gitCmd("commit", "-q", "--allow-empty", "-m", "c"), refs},
		{"other branch", nil, gitCmd("checkout", "-q", "other"), both},
		{"other branch at the same commit", nil, gitCmd("symbolic-ref", "HEAD", "refs/heads/new"), refs},
		{"add", write("a.txt", "three\n"), gitCmd("add", "a.txt"), files},
		{"stash", write("a.txt", "three\n"), gitCmd("stash", "-q"), both},
		{"rebase", do(gitCmd("checkout", "-q", "other"), write("c.txt", "c\n"), gitCmd("add", "."),
			gitCmd("commit", "-qm", "c")), gitCmd("rebase", "-q", "feat"), both},
		{"gc", nil, gitCmd("gc", "-q"), refs},
		{"fetch", nil, gitCmd("fetch", "-q", ".", "main"), refs},
		{"setting", nil, gitCmd("config", "remote.origin.url", "https://example.com/x"), refs},
	} {
		for layout, repo := range all {
			// Where git keeps the refs makes no difference to the files.
			if !tt.want.Refs && layout != "plain" {
				continue
			}
			t.Run(tt.name+"/"+layout, func(t *testing.T) {
				t.Parallel()
				if tt.name == "save by moving" && runtime.GOOS == "windows" {
					t.Skip("another file of the same size and time is not told apart")
				}
				synctest.Test(t, func(t *testing.T) {
					dir := repo(t)
					clutter(t, dir)
					if tt.before != nil {
						tt.before(t, dir)
					}
					w := started(t, open(t, dir, gittest.Env(t)))
					tt.edit(t, dir)
					// Which files git writes besides what is asked for is up to it,
					// so more than asked for is fine, but not for a plain edit.
					got := next(t, w)
					if tt.want.Refs && got.Refs {
						got.Files = tt.want.Files
					}
					if got != tt.want {
						t.Errorf("Next = %+v, want %+v", got, tt.want)
					}
					want(t, w, "with nothing new", Change{})
				})
			})
		}
	}
}

// What is in a folder that came later is watched as well.
func TestNextInANewFolder(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		w := started(t, open(t, dir, gittest.Env(t)))
		if err := os.MkdirAll(filepath.Join(dir, "x/y"), 0o755); err != nil {
			t.Fatal(err)
		}
		want(t, w, "an empty folder", Change{})
		gittest.Write(t, dir, "x/y/f", "1\n")
		want(t, w, "a file in it", Change{Files: true})
		gittest.Write(t, dir, "x/y/f", "longer\n")
		want(t, w, "an edit of the file", Change{Files: true})
	})
}

func TestNextAfterAnIgnoredFileCounts(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		gittest.Write(t, dir, "x.log", "x\n")
		// This list is ignored by itself, so git does not show it.
		gittest.Write(t, dir, "venv/.gitignore", "*\n")
		gittest.Write(t, dir, "venv/f", "f\n")
		w := started(t, open(t, dir, gittest.Env(t)))
		gittest.Write(t, dir, ".gitignore", "build/\n")
		want(t, w, "an edit of .gitignore", Change{Files: true})
		gittest.Write(t, dir, "x.log", "longer\n")
		want(t, w, "an edit of the file", Change{Files: true})
		gittest.Write(t, dir, "venv/.gitignore", "nothing\n")
		want(t, w, "an edit of an ignored .gitignore", Change{Files: true})
		gittest.Write(t, dir, "venv/f", "longer\n")
		want(t, w, "an edit of a file it ignored", Change{Files: true})
		gittest.Write(t, dir, ".git/info/exclude", "venv/\n")
		want(t, w, "an edit of info/exclude", Change{Files: true})
	})
}

// A snapshot adds objects to the repository. Taken for a change, it would make
// the screen read again without end.
func TestNextIgnoresASnapshot(t *testing.T) {
	t.Parallel()
	for name, repo := range allLayouts(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dir := repo(t)
				addNested(t, dir, "submodule")
				gittest.Write(t, dir, "inner/f", "not committed\n")
				gittest.Write(t, dir, "a.txt", "edit\n")
				gittest.Write(t, dir, "x/new", "new\n")
				r := open(t, dir, gittest.Env(t))
				w := started(t, r)
				tree, err := r.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				head, err := r.HeadTree(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if _, err := r.Diff(t.Context(), head, tree); err != nil {
					t.Fatal(err)
				}
				want(t, w, "after a snapshot", Change{})
			})
		})
	}
}

// addNested puts a repository at inner in dir, in one of the ways there are.
func addNested(t *testing.T, dir, how string) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	gittest.Init(t, other)
	gittest.Write(t, other, "f", "1\n")
	gittest.Commit(t, other, "1")
	switch how {
	case "clone":
		gittest.Git(t, dir, "clone", "-q", other, "inner")
	case "submodule":
		gittest.Git(t, dir, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", other, "inner")
	case "worktree":
		gittest.Git(t, dir, "worktree", "add", "-q", "-b", "inner", "inner")
	case "worktree of another":
		gittest.Git(t, other, "worktree", "add", "-q", "-b", "inner", filepath.Join(dir, "inner"))
	}
}

func TestNextWithANestedRepository(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"clone", "submodule", "worktree", "worktree of another"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dir := plain(t)
				addNested(t, dir, how)
				// Without a log, only the file of the branch shows a commit.
				inner := filepath.Join(dir, "inner")
				gittest.Git(t, inner, "config", "core.logAllRefUpdates", "false")
				w := started(t, open(t, dir, gittest.Env(t)))
				gittest.Git(t, inner, "commit", "-q", "--allow-empty", "-m", "2")
				if got := next(t, w); !got.Files {
					t.Errorf("a commit in it: Next = %+v, want Files", got)
				}
				want(t, w, "after it", Change{})
			})
		})
	}
}

// A link is a file of its own: what it leads to can be anywhere.
func TestNextDoesNotFollowLinks(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		out := t.TempDir()
		gittest.Write(t, out, "f", "1\n")
		link := filepath.Join(dir, "link")
		if err := os.Symlink(filepath.Join(out, "f"), link); err != nil {
			t.Fatal(err)
		}
		w := started(t, open(t, dir, gittest.Env(t)))
		gittest.Write(t, out, "f", "longer\n")
		want(t, w, "an edit behind a link", Change{})
		if err := errors.Join(os.Remove(link), os.Symlink(filepath.Join(out, "other"), link)); err != nil {
			t.Fatal(err)
		}
		want(t, w, "a link to another file", Change{Files: true})
	})
}

func TestNextRunsNoGitWhenNothingChanges(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("a program is not found through a link, which this takes away")
	}
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		clutter(t, dir)
		env := gittest.Env(t)
		bin := t.TempDir()
		link := filepath.Join(bin, "git")
		real, err := run.LookPath(env, "git")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		w := started(t, open(t, dir, append(env, "PATH="+bin)))
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		want(t, w, "with no git to run", Change{})
		// The test is worth nothing if git was not needed at all.
		gittest.Write(t, dir, "a.txt", "longer than it was\n")
		if got := next(t, w); !errors.Is(got.Err, run.ErrNotFound) {
			t.Errorf("Next = %+v, want the error of the missing git", got)
		}
	})
}

// fake is a repository of made-up files, for the tests of the time.
type fake struct {
	places  git.Places
	err     error
	listing time.Duration
	lists   int
}

func (f *fake) RefFiles(...string) []string { return nil }

func (f *fake) Places(context.Context) (git.Places, error) {
	f.lists++
	time.Sleep(f.listing)
	return f.places, f.err
}

func TestNextRests(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ check, every time.Duration }{
		{0, time.Second},
		{5 * time.Millisecond, time.Second},
		{20 * time.Millisecond, 2 * time.Second},
		{200 * time.Millisecond, 20 * time.Second},
		{time.Second, 30 * time.Second},
	} {
		t.Run(tt.check.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := &fake{places: git.Places{Files: []string{"/f"}}, listing: time.Minute}
				w := newWatcher(f, slog.New(slog.DiscardHandler))
				var looks []time.Time
				w.stat = func(string, bool) (fs.FileInfo, error) {
					looks = append(looks, time.Now())
					time.Sleep(tt.check)
					return nil, fs.ErrNotExist
				}
				want(t, w, "the first call", both)
				listed := time.Now()
				want(t, w, "the second call", Change{})
				if f.lists != 2 {
					t.Errorf("listed %d times, want 2", f.lists)
				}
				// The minute it took to list does not count.
				if got := looks[1].Sub(listed); got != tt.every {
					t.Errorf("the check after a listing came after %v, want %v", got, tt.every)
				}
				for range 5 {
					want(t, w, "a later call", Change{})
				}
				if len(looks) < 10 {
					t.Fatalf("only %d checks", len(looks))
				}
				for i := 3; i < len(looks); i++ {
					if got := looks[i].Sub(looks[i-1]); got != tt.check+tt.every {
						t.Fatalf("check %d came %v after the start of the last, want %v", i, got, tt.check+tt.every)
					}
				}
			})
		})
	}
}

func TestNextAfterFailures(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		boom := errors.New("boom")
		f := &fake{err: boom}
		w := newWatcher(f, slog.New(slog.DiscardHandler))
		for i := range 2 {
			start := time.Now()
			for j, wait := range []time.Duration{0, 1, 2, 4, 8, 16, 32, 60, 60} {
				if i > 0 && j == 0 {
					wait = 1 // the check itself, at its usual time
				}
				want(t, w, "a check that fails", Change{Files: true, Refs: true, Err: boom})
				if got := time.Since(start); got != wait*time.Second {
					t.Fatalf("round %d: failure %d came after %v, want %v", i, j, got, wait*time.Second)
				}
				start = time.Now()
			}
			// What the failure hid is found by the next check that works, and
			// the waits start over.
			f.err = nil
			f.places.Dirs = append(f.places.Dirs, fmt.Sprint("/new", i))
			f.places.Files = append(f.places.Files, fmt.Sprint("/new/f", i))
			if got := next(t, w); !got.Files || got.Err != nil {
				t.Errorf("Next = %+v, want Files", got)
			}
			f.err = boom // the list is asked for again, since it had something new
		}
	})
}

// A file made while git lists the files can be missing from the list, and
// nothing about its folder changes after that.
func TestNextFindsAFileMadeDuringTheListing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		r := open(t, dir, gittest.Env(t))
		late := &lateRepo{Repo: r, after: func() { gittest.Write(t, dir, "x/late", "1\n") }}
		if err := os.Mkdir(filepath.Join(dir, "x"), 0o755); err != nil {
			t.Fatal(err)
		}
		w := newWatcher(late, slog.New(slog.DiscardHandler))
		want(t, w, "the first call", both)
		want(t, w, "the second call", Change{Files: true})
		want(t, w, "the third call", Change{})
	})
}

// lateRepo runs after when git has made its first list.
type lateRepo struct {
	*git.Repo
	after func()
}

func (r *lateRepo) Places(ctx context.Context) (git.Places, error) {
	p, err := r.Repo.Places(ctx)
	if r.after != nil {
		r.after()
		r.after = nil
	}
	return p, err
}

// synctest fails when a goroutine is left.
func TestNextStops(t *testing.T) {
	t.Parallel()
	stop := errors.New("stop")
	for name, during := range map[string]func(w *Watcher, f *fake){
		"before the first check": nil,
		"in a wait":              func(*Watcher, *fake) {},
		"in a listing":           func(_ *Watcher, f *fake) { f.listing = time.Hour },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := &fake{places: git.Places{Files: []string{"/f"}}}
				w := newWatcher(f, slog.New(slog.DiscardHandler))
				ctx, cancel := context.WithCancelCause(t.Context())
				if during == nil {
					cancel(stop)
				} else {
					want(t, w, "the first call", both)
					during(w, f)
					time.AfterFunc(5*time.Second, func() { cancel(stop) })
				}
				if ch, err := w.Next(ctx); !errors.Is(err, stop) || ch != (Change{}) {
					t.Errorf("Next = %+v, %v; want the cause of the stop", ch, err)
				}
			})
		})
	}
}

// A stop loses nothing: the next call gives what the stopped one would have.
func TestNextAfterAStop(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		w := started(t, open(t, dir, gittest.Env(t)))
		gittest.Write(t, dir, "a.txt", "longer than it was\n")
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := w.Next(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("Next = %v, want canceled", err)
		}
		want(t, w, "after the stop", Change{Files: true})
	})
}

// What a check found is given even when the stop comes before it is done, as
// the next check compares with it.
func TestNextStoppedAtTheEndOfACheck(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		w := started(t, open(t, dir, gittest.Env(t)))
		gittest.Git(t, dir, "fetch", "-q", ".", "main")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w.stat = func(path string, follow bool) (fs.FileInfo, error) {
			if strings.HasSuffix(filepath.ToSlash(path), "src/b.txt") {
				cancel()
			}
			return statPath(path, follow)
		}
		if got, err := w.Next(ctx); got != (Change{Refs: true}) || err != nil {
			t.Errorf("Next = %+v, %v; want the refs", got, err)
		}
		if _, err := w.Next(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("Next = %v, want canceled", err)
		}
	})
}

func TestNextWhenTheRepositoryIsGone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		w := started(t, open(t, dir, gittest.Env(t)))
		if err := os.Rename(dir, dir+"x"); err != nil {
			t.Fatal(err)
		}
		if got := next(t, w); got.Err == nil || !got.Files || !got.Refs {
			t.Errorf("Next = %+v, want an error with both", got)
		}
		if err := os.Rename(dir+"x", dir); err != nil {
			t.Fatal(err)
		}
		// All is as it was, so there is nothing to tell.
		want(t, w, "after it is back", Change{})
	})
}

func TestWritten(t *testing.T) {
	t.Parallel()
	dir := plain(t)
	// Files made before have the time of now, so the times are in the future.
	at := func(d time.Duration) time.Time { return time.Now().Truncate(time.Hour).Add(1000*time.Hour + d) }
	from, to := at(0), at(time.Minute)
	touch := func(name string, when time.Time) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(dir, name), when, when); err != nil {
			t.Fatal(err)
		}
	}
	gittest.Write(t, dir, "x.log", "ignored\n")
	w := New(open(t, dir, gittest.Env(t)), slog.New(slog.DiscardHandler))
	if _, err := w.Written(t.Context(), from, to); !errors.Is(err, ErrNotReady) {
		t.Errorf("before the first check: %v, want ErrNotReady", err)
	}
	if _, err := w.Next(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.last.at = from.Add(time.Second)
	check := func(what string, want bool) {
		t.Helper()
		if got, err := w.Written(t.Context(), from, to); got != want || err != nil {
			t.Errorf("%s: Written = %v, %v; want %v", what, got, err, want)
		}
	}
	check("nothing", false)
	touch("x.log", at(time.Second))
	check("an ignored file", false)
	touch("a.txt", at(2*time.Minute))
	check("a file written later", false)
	touch("a.txt", at(-time.Second))
	check("a file written earlier", false)
	touch("a.txt", from)
	check("a file", true)
	touch("a.txt", at(-time.Second))
	touch("src", to)
	check("a folder", true)

	// A folder made after the last check and before from is not known, so
	// that it was made at all must be enough.
	touch("src", at(-2*time.Minute))
	touch("a.txt", at(-2*time.Minute))
	w.last.at = at(-time.Minute)
	check("nothing since an early check", false)
	gittest.Write(t, dir, "new/f", "x\n")
	touch("new/f", at(time.Second))
	touch("new", at(-time.Second))
	touch(".", at(-time.Second))
	check("a file in a new folder", true)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := w.Written(ctx, from, to); !errors.Is(err, context.Canceled) {
		t.Errorf("Written with a canceled context = %v", err)
	}
}

// TestLooked wants a look that began after a time, sooner than the rest between
// two.
func TestLooked(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := &fake{places: git.Places{Files: []string{"/f"}}}
		w := newWatcher(f, slog.New(slog.DiscardHandler))
		w.stat = func(string, bool) (fs.FileInfo, error) {
			time.Sleep(time.Second)
			return nil, fs.ErrNotExist
		}
		ctx, stop := context.WithCancel(t.Context())
		var next sync.WaitGroup
		next.Go(func() {
			for ctx.Err() == nil {
				_, _ = w.Next(ctx)
			}
		})
		time.Sleep(5 * time.Minute) // it rests half a minute between looks now
		for _, wait := range []time.Duration{0, time.Second / 2, 10 * time.Second, 25 * time.Second} {
			time.Sleep(wait)
			at := time.Now()
			if err := w.Looked(ctx, at); err != nil {
				t.Fatal(err)
			}
			if took := time.Since(at); took > 3*time.Second {
				t.Errorf("it took %v", took)
			}
			if w.last.at.Before(at) {
				t.Errorf("the look began %v before", at.Sub(w.last.at))
			}
		}
		stop()
		next.Wait()
		if err := w.Looked(ctx, time.Now()); !errors.Is(err, context.Canceled) {
			t.Errorf("with no one in Next: %v", err)
		}
	})
}

// The commit is made now, long before the time asked about, so only the
// commit itself can tell.
func TestWrittenByACommitInANestedRepository(t *testing.T) {
	t.Parallel()
	dir := plain(t)
	nested := filepath.Join(dir, "nested")
	gittest.Init(t, nested)
	gittest.Commit(t, nested, "one")
	w := New(open(t, dir, gittest.Env(t)), slog.New(slog.DiscardHandler))
	if _, err := w.Next(t.Context()); err != nil {
		t.Fatal(err)
	}
	from := time.Now().Add(time.Hour)
	w.last.at = from
	for _, want := range []bool{false, true} {
		if got, err := w.Written(t.Context(), from, from); got != want || err != nil {
			t.Errorf("Written = %v, %v; want %v", got, err, want)
		}
		gittest.Commit(t, nested, "two")
	}
}

// This one is for the race detector.
func TestWrittenDuringNext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		w := started(t, open(t, dir, gittest.Env(t)))
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			for ctx.Err() == nil {
				if _, err := w.Written(ctx, time.Now(), time.Now()); err != nil && ctx.Err() == nil {
					t.Error(err)
				}
			}
		}()
		for i := range 8 {
			gittest.Write(t, dir, fmt.Sprint("new/", i), "x\n")
			// The other goroutine never waits, so the clock stands still.
			w.due = time.Time{}
			want(t, w, "a new file", Change{Files: true})
		}
		stop()
		<-done
	})
}

// BenchmarkCheck is one check when nothing changed, which is what a Watcher
// does nearly all the time.
func BenchmarkCheck(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(fmt.Sprint(n, " files"), func(b *testing.B) {
			dir := b.TempDir()
			gittest.Init(b, dir)
			for i := range n {
				gittest.Write(b, dir, fmt.Sprintf("d%d/f%d", i/10, i), "x\n")
			}
			gittest.Commit(b, dir, "all")
			r, err := git.Open(b.Context(), gittest.Env(b), slog.New(slog.DiscardHandler), dir)
			if err != nil {
				b.Fatal(err)
			}
			defer func() { _ = r.Close() }()
			w := New(r, slog.New(slog.DiscardHandler))
			for range 2 { // the first two ask git
				if _, _, err := w.check(b.Context()); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				if ch, listing, err := w.check(b.Context()); ch != (Change{}) || listing != 0 || err != nil {
					b.Fatal(ch, listing, err)
				}
			}
		})
	}
}

// No one is in Next here, so an answer that waits for a check never comes.
func TestWrittenSince(t *testing.T) {
	t.Parallel()
	dir := plain(t)
	now := time.Now()
	touch := func(name string, when time.Time) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(dir, name), when, when); err != nil {
			t.Fatal(err)
		}
	}
	touch("a.txt", now.Add(1000*time.Hour))
	looking := func() *Watcher {
		t.Helper()
		w := New(open(t, dir, gittest.Env(t)), slog.New(slog.DiscardHandler))
		for range 2 { // the first knows of nothing to compare with
			if _, _, err := w.check(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		return w
	}
	w := looking()
	from := time.Now()
	check := func(what string, want bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		if got, err := w.WrittenSince(ctx, from); got != want || err != nil {
			t.Errorf("%s: WrittenSince = %v, %v; want %v", what, got, err, want)
		}
	}
	check("nothing, and a file from the future", false)
	gittest.Write(t, dir, "x.log", "ignored\n")
	touch(".", now.Add(-time.Hour))
	w = looking()
	gittest.Write(t, dir, "x.log", "ignored once more\n")
	check("an ignored file", false)
	for _, name := range []string{"a.txt", "src", "src/b.txt"} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		touch(name, from)
		check(name, true)
		touch(name, time.Now())
		check(name+" once more", true)
		touch(name, fi.ModTime())
	}
	check("all as it was", false)

	// What was made since the last look is found without another one.
	gittest.Write(t, dir, "made/deep/f", "x\n")
	for _, name := range []string{"x.log", "made/deep/f", "made/deep", "made", "."} {
		touch(name, now.Add(-time.Hour+time.Second))
	}
	check("a folder made before", false)
	touch("made/deep/f", time.Now())
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if wrote, err := w.WrittenSince(ctx, from); wrote || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a file in it: %v, %v without a look that tells whether it is ignored", wrote, err)
	}
}

// TestWrittenSinceInANewFolder has a folder that no check knows of. A write to
// a file in it does not show in any folder that is known.
func TestWrittenSinceInANewFolder(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := plain(t)
		w := started(t, open(t, dir, gittest.Env(t)))
		old, from := time.Now().Add(-time.Hour), time.Now()
		add := func(name string, when time.Time) {
			t.Helper()
			old = old.Add(time.Minute) // each time the folder above is another
			gittest.Write(t, dir, name+"/f", "x\n")
			for path, at := range map[string]time.Time{name + "/f": when, name: old, ".": old} {
				if err := os.Chtimes(filepath.Join(dir, path), at, at); err != nil {
					t.Fatal(err)
				}
			}
		}
		ctx, stop := context.WithCancel(t.Context())
		var next sync.WaitGroup
		next.Go(func() {
			for ctx.Err() == nil {
				_, _ = w.Next(ctx)
			}
		})
		gittest.Write(t, dir, "new.log", "ignored\n")
		for path, at := range map[string]time.Time{"new.log": from, ".": old} {
			if err := os.Chtimes(filepath.Join(dir, path), at, at); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(10 * time.Millisecond)
		if got, err := w.WrittenSince(ctx, from); got || err != nil {
			t.Errorf("a new file that is ignored: %v, %v", got, err)
		}
		for _, want := range []bool{false, true} {
			name, when := "before", old
			if want {
				name, when = "since", from
			}
			time.Sleep(10 * time.Millisecond) // the clock stands still during a check
			add(name, when)
			if got, err := w.WrittenSince(ctx, from); got != want || err != nil {
				t.Errorf("a new folder with a file from %s: %v, %v", name, got, err)
			}
			if err := w.Looked(ctx, time.Now()); err != nil {
				t.Error(err)
			}
		}
		stop()
		next.Wait()
	})
}
