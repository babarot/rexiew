package git

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/logging"
)

func TestSnapshotIgnoredAndUntracked(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, ".gitignore", "*.log\nbuild/\n")
	gittest.Write(t, dir, "x.log", "x\n")
	gittest.Write(t, dir, "build/out", "x\n")
	gittest.Write(t, dir, "new/deep.txt", "new\n")
	gittest.Write(t, dir, "a.txt", "one\ntwo\n")
	remove(t, filepath.Join(dir, "b.txt"))
	wantUncommitted(t, r, "A.gitignore Ma.txt Db.txt Anew/deep.txt")
}

// gitDir is every file under the .git folder dir with its content, and the
// time of the index. The objects are left out, since a snapshot does add some.
func gitDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == "objects" {
			return fs.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		fi, serr := d.Info()
		if err := errors.Join(err, serr); err != nil {
			return err
		}
		files[path] = string(b)
		if d.Name() == "index" {
			files[path] += fi.ModTime().String()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// Taking a snapshot must change nothing the user can see: not the index, not
// anything else in .git, and no hook may run. The index is one with staged,
// changed and untracked files, whole or split in two files.
func TestSnapshotLeavesTheRepositoryAlone(t *testing.T) {
	t.Parallel()
	for _, split := range []string{"false", "true"} {
		t.Run("splitIndex="+split, func(t *testing.T) {
			t.Parallel()
			r, dir := repo(t)
			gittest.Git(t, dir, "config", "core.splitIndex", split)
			gittest.Write(t, dir, "staged.txt", "s\n")
			gittest.Git(t, dir, "add", "staged.txt")
			gittest.Write(t, dir, "staged.txt", "s\nmore\n")
			gittest.Write(t, dir, "a.txt", "two\n")
			gittest.Write(t, dir, "new.txt", "new\n")
			status := gittest.Git(t, dir, "status", "--porcelain")
			ran := filepath.Join(t.TempDir(), "ran")
			gittest.Write(t, dir, ".git/hooks/post-index-change", "#!/bin/sh\necho ran >> '"+ran+"'\n")
			if err := os.Chmod(filepath.Join(dir, ".git/hooks/post-index-change"), 0o755); err != nil {
				t.Fatal(err)
			}

			before := gitDir(t, filepath.Join(dir, ".git"))
			for range 2 {
				wantUncommitted(t, r, "Ma.txt Anew.txt Astaged.txt")
			}
			gittest.Write(t, dir, ".gitignore", "new.txt\n")
			wantUncommitted(t, r, "A.gitignore Ma.txt Astaged.txt")
			after := gitDir(t, filepath.Join(dir, ".git"))

			for path := range after {
				if after[path] != before[path] {
					t.Errorf("the snapshot changed %s", path)
				}
			}
			for path := range before {
				if _, ok := after[path]; !ok {
					t.Errorf("the snapshot removed %s", path)
				}
			}
			if _, err := os.Stat(ran); err == nil {
				t.Error("the snapshot ran the user's hook")
			}
			remove(t, filepath.Join(dir, ".gitignore"))
			if got := gittest.Git(t, dir, "status", "--porcelain"); got != status {
				t.Errorf("git status = %q, want %q as before", got, status)
			}
		})
	}
}

// Git finds a file that changed in the same instant the index was written by
// the time of the index, so the copy must have the same.
func TestSnapshotRacyEdit(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Git(t, dir, "config", "core.trustctime", "false")
	then := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	touch := func(name string) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(dir, name), then, then); err != nil {
			t.Fatal(err)
		}
	}
	touch("b.txt")
	gittest.Git(t, dir, "update-index", "--really-refresh")
	touch(".git/index")
	// The same size and the same time as in the index.
	gittest.Write(t, dir, "b.txt", "BEE\n")
	touch("b.txt")
	wantUncommitted(t, r, "Mb.txt")
}

func TestSnapshotFollowsTheIndex(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "x.log", "x\n")
	gittest.Write(t, dir, "keep.env", "k\n")
	wantUncommitted(t, r, "Akeep.env Ax.log")
	// Both come to be ignored, and git add -f keeps one all the same.
	gittest.Write(t, dir, ".gitignore", "*.log\n*.env\n")
	gittest.Git(t, dir, "add", "-f", ".gitignore", "keep.env")
	wantUncommitted(t, r, "A.gitignore Akeep.env")
	gittest.Git(t, dir, "commit", "-q", "-m", "ignore")
	wantUncommitted(t, r, "")
	gittest.Git(t, dir, "rm", "-q", "--cached", "keep.env")
	wantUncommitted(t, r, "Dkeep.env")
	// One that was ignored all along, which only the real index has.
	gittest.Write(t, dir, "late.env", "l\n")
	wantUncommitted(t, r, "Dkeep.env")
	gittest.Git(t, dir, "add", "-f", "late.env")
	wantUncommitted(t, r, "Dkeep.env Alate.env")
	gittest.Git(t, dir, "rm", "-q", "--cached", "late.env")
	remove(t, filepath.Join(dir, "late.env"))
	// main ignores nothing.
	gittest.Git(t, dir, "checkout", "-q", "main", "--force")
	wantUncommitted(t, r, "Akeep.env Ax.log")
}

// The copy has the old text of new.txt when new.txt comes to be ignored.
func TestSnapshotEditedThenIgnored(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "new.txt", "new\n")
	wantUncommitted(t, r, "Anew.txt")
	gittest.Write(t, dir, "new.txt", "edited\n")
	gittest.Write(t, dir, ".gitignore", "new.txt\n")
	wantUncommitted(t, r, "A.gitignore")
}

// A name is not a pattern: an ignored file called [n]ew.txt must not take the
// others out with it.
func TestSnapshotIgnoredNameLikeAPattern(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"[n]ew.txt", "*.txt"} {
		if runtime.GOOS == "windows" && strings.Contains(name, "*") {
			continue // no name has one there
		}
		r, dir := repo(t)
		gittest.Write(t, dir, name, "a name\n")
		gittest.Write(t, dir, "new.txt", "new\n")
		wantUncommitted(t, r, "A"+name+" Anew.txt")
		gittest.Write(t, dir, ".gitignore", "\\"+name+"\n")
		wantUncommitted(t, r, "A.gitignore Anew.txt")
	}
}

// Git cannot add a repository with no commit, nor a file it may not read. The
// rest must still be seen, and the log tells what is not, once.
func TestSnapshotGoesOnWithoutWhatFails(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	dir := t.TempDir()
	gittest.Init(t, dir)
	r, err := Open(t.Context(), gittest.Env(t), logging.New(&log, nil), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	gittest.Init(t, filepath.Join(dir, "empty"))
	gittest.Write(t, dir, "empty/x", "x\n")
	gittest.Write(t, dir, "secret", "s\n")
	if err := os.Chmod(filepath.Join(dir, "secret"), 0); err != nil {
		t.Fatal(err)
	}
	gittest.Write(t, dir, "z.txt", "z\n")
	want := "Az.txt"
	if os.Geteuid() == 0 || runtime.GOOS == "windows" { // it can be read
		want = "Asecret Az.txt"
	}
	wantUncommitted(t, r, want)
	wantUncommitted(t, r, want)
	if n := strings.Count(log.String(), "\n"); n != 1 || !strings.Contains(log.String(), "empty") {
		t.Errorf("the log has %d lines, want one that names empty:\n%s", n, &log)
	}
}

func TestSnapshotNestedRepository(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	nested := filepath.Join(dir, "nested")
	gittest.Init(t, nested)
	gittest.Write(t, nested, "y", "y\n")
	gittest.Commit(t, nested, "y")
	f := uncommitted(t, r)["nested"]
	if want := "Subproject commit " + revParse(t, nested, "HEAD") + "\n"; f.New.Text != want || f.Status != Added {
		t.Errorf("nested is %+v, want it added with %q", f, want)
	}
}

func TestSnapshotConflict(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "a.txt", "feat\n")
	gittest.Commit(t, dir, "feat")
	gittest.Git(t, dir, "checkout", "-q", "main")
	gittest.Write(t, dir, "a.txt", "main\n")
	gittest.Commit(t, dir, "main")
	gittest.Git(t, dir, "checkout", "-q", "feat")
	if _, err := r.git(t.Context(), "merge", "main"); !exitedWith(err, 1) {
		t.Fatalf("the merge ends with %v, want a conflict", err)
	}
	f := uncommitted(t, r)["a.txt"]
	if f.Status != Modified || !strings.Contains(f.New.Text, "<<<<<<<") {
		t.Errorf("a.txt is %+v, want it with the marks of the conflict", f)
	}
	if got := gittest.Git(t, dir, "ls-files", "-u"); got == "" {
		t.Error("the snapshot resolved the conflict in the real index")
	}
}

func TestSnapshotIntentToAdd(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "new.txt", "new\n")
	gittest.Git(t, dir, "add", "-N", "new.txt")
	if f := uncommitted(t, r)["new.txt"]; f.Status != Added || f.New.Text != "new\n" {
		t.Errorf("new.txt is %+v, want it added with its text", f)
	}
}

// A linked worktree has an index and a HEAD of its own.
func TestSnapshotInAWorktree(t *testing.T) {
	t.Parallel()
	_, dir := repo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gittest.Git(t, dir, "worktree", "add", "-q", "-b", "other", wt, "main")
	gittest.Write(t, dir, "in-main.txt", "m\n")
	gittest.Write(t, wt, "a.txt", "changed\n")
	gittest.Write(t, wt, "staged.txt", "s\n")
	gittest.Git(t, wt, "add", "staged.txt")
	r := open(t, wt)
	wantUncommitted(t, r, "Ma.txt Astaged.txt")
	if got, want := gittest.Git(t, wt, "status", "--porcelain"), " M a.txt\nA  staged.txt\n"; got != want {
		t.Errorf("git status = %q, want %q", got, want)
	}
	gittest.Git(t, wt, "commit", "-q", "-m", "staged")
	wantUncommitted(t, r, "Ma.txt")
	gittest.Git(t, wt, "checkout", "-q", "--detach", "feat")
	wantUncommitted(t, r, "Ma.txt")
}

// Settings of the user that make git refuse, or answer in another way.
func TestUserSettings(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "old.txt", strings.Repeat("some text to find again\n", 5))
	sub := strings.Repeat("1", 40)
	gittest.Git(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+sub+",sub")
	gittest.Git(t, dir, "add", "old.txt")
	gittest.Git(t, dir, "commit", "-q", "-m", "old")
	from := head(t, r)
	gittest.Git(t, dir, "update-index", "--cacheinfo", "160000,"+strings.Repeat("2", 40)+",sub")
	gittest.Git(t, dir, "mv", "old.txt", "new.txt")
	gittest.Git(t, dir, "commit", "-q", "-m", "new")
	for _, kv := range [][2]string{
		{"core.autocrlf", "true"},
		{"core.safecrlf", "true"},
		{"core.quotePath", "true"},
		{"color.ui", "always"},
		{"diff.renames", "false"},
		{"diff.ignoreSubmodules", "all"},
		{"diff.external", "false"},
		{"diff.relative", "true"},
		{"diff.noprefix", "true"},
	} {
		gittest.Git(t, dir, "config", kv[0], kv[1])
	}
	if got := names(diff(t, r, from, head(t, r))); got != "Rnew.txt Msub" {
		t.Errorf("the commit changes %q, want Rnew.txt Msub", got)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil { // the submodule, not checked out
		t.Fatal(err)
	}
	gittest.Write(t, dir, "ü.txt", "lf\n")
	wantUncommitted(t, r, "Aü.txt")
}

// Only an index that is not there is an empty one.
func TestSnapshotBadIndex(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	index := filepath.Join(dir, ".git", "index")
	remove(t, index)
	symlink(t, "index", index) // to itself
	if tree, err := r.Snapshot(t.Context()); err == nil {
		t.Errorf("Snapshot = %s, want an error", tree)
	}
}

// The copy of the index must not show up as a change.
func TestSnapshotTemporaryFolderInTheWorkingTree(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "tmp/a.txt", "a\n")
	gittest.Commit(t, dir, "one")
	r := openEnv(t, dir, append(gittest.Env(t), "TMPDIR="+filepath.Join(dir, "tmp"), "TMP="+filepath.Join(dir, "tmp")))
	wantUncommitted(t, r, "")
}

// Files left in the temporary folder must not outlive the Repo, nor must
// something that cleans it up break the next snapshot.
func TestSnapshotTemporaryFiles(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	r, dir := repoEnv(t, append(gittest.Env(t), "TMPDIR="+tmp, "TMP="+tmp))
	copies := func() []string {
		t.Helper()
		m, err := filepath.Glob(filepath.Join(tmp, "*", "index"))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	// Ignored and tracked: lost if git started from an index with nothing.
	gittest.Write(t, dir, ".gitignore", "a.txt\n")
	wantUncommitted(t, r, "A.gitignore")
	if n := len(copies()); n != 1 {
		t.Fatalf("%d copies of the index in TMPDIR, want 1", n)
	}
	remove(t, copies()[0])
	wantUncommitted(t, r, "A.gitignore")

	// What a killed git leaves. The snapshot that meets it can fail, and the
	// one after it must not.
	gittest.Write(t, filepath.Dir(copies()[0]), "index.lock", "")
	if _, err := r.Snapshot(t.Context()); err == nil {
		t.Error("Snapshot with a lock file gives no error, so the test tests nothing")
	}
	wantUncommitted(t, r, "A.gitignore")

	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(tmp); len(left) != 0 || err != nil {
		t.Errorf("Close leaves %v, %v", left, err)
	}
	if _, err := r.Snapshot(t.Context()); !errors.Is(err, errClosed) {
		t.Errorf("Snapshot after Close = %v, want errClosed", err)
	}
	if left, err := os.ReadDir(tmp); len(left) != 0 || err != nil {
		t.Errorf("Snapshot after Close leaves %v, %v", left, err)
	}
}

// blockedSnapshot starts a snapshot of r whose git hangs, and returns once it
// does.
func blockedSnapshot(ctx context.Context, t *testing.T, r *Repo, bin string) <-chan error {
	t.Helper()
	// Open for both, before git starts: a reader that comes to open the pipe as
	// git closes it would miss what git wrote, and wait forever.
	pipe, err := os.OpenFile(filepath.Join(bin, "started"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pipe.Close() })
	started := make(chan error, 1)
	go func() {
		_, err := pipe.Read(make([]byte, 1))
		started <- err
	}()
	done := make(chan error, 1)
	go func() {
		_, err := r.Snapshot(ctx)
		done <- err
	}()
	// Nothing comes through the pipe when the snapshot ends before its git add.
	select {
	case err := <-started:
		if err != nil {
			t.Fatal(err)
		}
	case err := <-done:
		t.Fatalf("the snapshot ends before its git hangs: %v", err)
	}
	return done
}

// hangingAdd is a git whose add writes to the pipe started, and hangs.
func hangingAdd(t *testing.T) (*Repo, string) {
	t.Helper()
	env, bin := fakeGit(t, `case "$*" in *"add -A"*) echo > "$D/started"; exec sleep 20 ;; esac
exec "$GIT" "$@"
`)
	gittest.Pipe(t, filepath.Join(bin, "started"))
	r, _ := repoEnv(t, env)
	return r, bin
}

func TestSnapshotWaitCanBeCanceled(t *testing.T) {
	t.Parallel()
	r, bin := hangingAdd(t)
	errFirst := errors.New("the first is not needed")
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	first := blockedSnapshot(ctx, t, r, bin)

	ctx2, cancel2 := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel2()
	if _, err := r.Snapshot(ctx2); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the one that waits ends with %v, want its deadline", err)
	}
	cancel(errFirst)
	if err := <-first; !errors.Is(err, errFirst) || err.Error() != "snapshot: git add: stopped: the first is not needed" {
		t.Errorf("the one that runs ends with %v, want why it was stopped", err)
	}
}

func TestCloseStopsASnapshot(t *testing.T) {
	t.Parallel()
	r, bin := hangingAdd(t)
	running := blockedSnapshot(t.Context(), t, r, bin)
	start := time.Now()
	if err := r.Close(); err != nil {
		t.Error(err)
	}
	if err := <-running; !errors.Is(err, errClosed) {
		t.Errorf("the snapshot ends with %v, want errClosed", err)
	}
	if d := time.Since(start); d > 15*time.Second { // by itself it ends after 20
		t.Errorf("Close took %v", d)
	}
}

// Git looks into a submodule during a snapshot. That must not write there.
func TestSnapshotLeavesTheIndexOfASubmodule(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	inner := filepath.Join(t.TempDir(), "inner")
	gittest.Init(t, inner)
	gittest.Write(t, inner, "f", "1\n")
	gittest.Commit(t, inner, "1")
	gittest.Git(t, dir, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", inner, "inner")
	gittest.Commit(t, dir, "submodule")
	index := filepath.Join(dir, ".git/modules/inner/index")
	// The same text with another time makes git want to save the new time.
	old := filepath.Join(dir, "inner", "f")
	before, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	later := before.ModTime().Add(-3600e9)
	if err := os.Chtimes(old, later, later); err != nil {
		t.Fatal(err)
	}
	snapshot(t, r)
	after, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if !sameIndex(before, after) {
		t.Error("the snapshot wrote the index of the submodule")
	}
}
