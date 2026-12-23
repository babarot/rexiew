package changes

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/gittest"
)

func revParse(t *testing.T, dir, rev string) string {
	t.Helper()
	return strings.TrimSpace(gittest.Git(t, dir, "rev-parse", rev))
}

// brace is how git diff writes the name of a file that was renamed.
var brace = regexp.MustCompile(`\{.* => (.*)\}|^.* => `)

// numbers is what git diff says of the files, as path +added -deleted.
func numbers(t *testing.T, dir string, args ...string) string {
	t.Helper()
	var out []string
	args = append([]string{"-c", "core.quotePath=false", "diff", "--numstat", "--find-renames"}, args...)
	for l := range strings.Lines(gittest.Git(t, dir, args...)) {
		f := strings.SplitN(strings.TrimSuffix(l, "\n"), "\t", 3)
		out = append(out, brace.ReplaceAllString(f[2], "$1")+" +"+f[0]+" -"+f[1])
	}
	return strings.Join(out, "\n")
}

func read(t *testing.T, dir string, s Scope) Update {
	t.Helper()
	return next(t, NewReader(open(t, dir), s, quiet))
}

// wantAs compares what s has in dir with what git diff says with args.
func wantAs(t *testing.T, dir string, s Scope, args ...string) {
	t.Helper()
	u := read(t, dir, s)
	if u.Err != nil {
		t.Errorf("%+v: %v", s, u.Err)
		return
	}
	var got []string
	for l := range strings.SplitSeq(listed(u.State), "\n") {
		_, l, _ = strings.Cut(l, " ")
		got = append(got, l)
	}
	if got, want := strings.Join(got, "\n"), numbers(t, dir, args...); got != want {
		t.Errorf("%+v has\n%s\nand git diff %q\n%s", s, got, args, want)
	}
}

// shop has a branch that was left by feat, which is checked out and has two
// commits, and has gone on since.
func shop(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shop")
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a.txt", "1\n2\n3\n4\n5\n")
	gittest.Write(t, dir, "日本 語.txt", "1\n2\n3\n4\n5\n")
	gittest.Commit(t, dir, "one")
	gittest.Git(t, dir, "checkout", "-q", "-b", "feat")
	gittest.Write(t, dir, "a.txt", "1\n2\nthree\n4\n5\n")
	gittest.Commit(t, dir, "two")
	gittest.Git(t, dir, "mv", "日本 語.txt", "moved.txt")
	gittest.Write(t, dir, "b.txt", "b\n")
	gittest.Commit(t, dir, "three")
	gittest.Git(t, dir, "checkout", "-q", "main")
	gittest.Write(t, dir, "of main.txt", "m\n")
	gittest.Commit(t, dir, "four")
	gittest.Git(t, dir, "checkout", "-q", "feat")
	return dir
}

func TestBranchAsGitDiff(t *testing.T) {
	t.Parallel()
	dir := shop(t)
	wantAs(t, dir, Branch{"main"}, "main...HEAD")

	// What is not committed belongs to it, new files as well.
	gittest.Write(t, dir, "a.txt", "1\n2\nthree\n4\nfive\n")
	gittest.Write(t, dir, "new.txt", "n\n")
	r := NewReader(open(t, dir), Branch{"main"}, quiet)
	want := "M a.txt +2 -2\nA b.txt +1 -0\nR moved.txt +0 -0\nA new.txt +1 -0"
	if got := listed(next(t, r).State); got != want {
		t.Errorf("the files are\n%s\nwant\n%s", got, want)
	}
	gittest.Git(t, dir, "add", "-A")
	wantAs(t, dir, Branch{"main"}, "--cached", "--merge-base", "main")
	wantAs(t, dir, Branch{"HEAD~1"}, "--cached", "--merge-base", "HEAD~1")
	wantAs(t, dir, Branch{"HEAD"}, "--cached", "HEAD")
	gittest.Git(t, dir, "checkout", "-q", "--detach")
	wantAs(t, dir, Branch{"main"}, "--cached", "--merge-base", "main")
	gittest.Git(t, dir, "commit", "-q", "-m", "five")

	// A merge of the base moves the place it is compared with.
	gittest.Git(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "main")
	wantAs(t, dir, Branch{"main"}, "main...HEAD")
}

func TestCommitsAsGitDiff(t *testing.T) {
	t.Parallel()
	dir := shop(t)
	root, two, three := revParse(t, dir, "feat~2"), revParse(t, dir, "feat~1"), revParse(t, dir, "feat")
	gittest.Write(t, dir, "not committed.txt", "x\n") // is in none
	wantAs(t, dir, Commits{two, two}, two+"^", two)
	wantAs(t, dir, Commits{two, three}, two+"^", three)
	empty := strings.TrimSpace(gittest.GitInput(t, dir, "", "hash-object", "-t", "tree", "--stdin"))
	wantAs(t, dir, Commits{root, root}, empty, root)
	wantAs(t, dir, Commits{root, three}, empty, three)

	gittest.Git(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "main")
	merge := revParse(t, dir, "HEAD")
	wantAs(t, dir, Commits{merge, merge}, merge+"^1", merge)
	wantAs(t, dir, Commits{three, merge}, three+"^", merge)

	if u := read(t, dir, Commits{"nope", three}); u.Err == nil || u.State != nil {
		t.Errorf("of a commit that is not there: %+v", u)
	}
}

func TestBranchCannotBeRead(t *testing.T) {
	t.Parallel()
	dir := shop(t)
	want := func(s Scope, text string) {
		t.Helper()
		if u := read(t, dir, s); u.Err == nil || !strings.Contains(u.Err.Error(), text) {
			t.Errorf("%+v gave %v, want %q", s, u.Err, text)
		}
	}
	want(Branch{"nope"}, "nope")
	want(Branch{""}, "")
	gittest.Git(t, dir, "checkout", "-q", "--orphan", "other")
	want(Branch{"main"}, git.ErrNoCommits.Error())
	gittest.Commit(t, dir, "o")
	want(Branch{"main"}, "no commit in common")

	clone := filepath.Join(t.TempDir(), "clone")
	gittest.Git(t, dir, "clone", "-q", "--depth=1", "--no-single-branch", "--branch=feat", "file://"+dir, clone)
	want = func(s Scope, text string) {
		t.Helper()
		if u := read(t, clone, s); u.Err == nil || !strings.Contains(u.Err.Error(), text) {
			t.Errorf("%+v in a shallow clone gave %v, want %q", s, u.Err, text)
		}
	}
	want(Branch{"origin/main"}, "no commit in common")
	head := revParse(t, clone, "HEAD")
	want(Commits{head, head}, "shallow")
}

// TestBaseMoves has the base go on, vanish and come back, as a push, a fetch or
// another worktree does it, and waits for each to show on the real clock.
func TestBaseMoves(t *testing.T) {
	t.Parallel()
	dir := shop(t)
	r := NewReader(open(t, dir), Branch{"main"}, quiet)
	next(t, r)
	until := func(what string, ok func(Update) bool) {
		t.Helper()
		for start := time.Now(); ; {
			r.due = time.Time{} // the rest after a read is long on a busy machine
			u := next(t, r)
			if ok(u) {
				return
			}
			if time.Since(start) > 20*time.Second {
				t.Fatalf("%s: %+v", what, u)
			}
		}
	}
	gittest.Git(t, dir, "update-ref", "refs/heads/main", "feat~1")
	until("the base went on", func(u Update) bool { return u.Err == nil && len(u.State.Files) == 2 })
	gittest.Git(t, dir, "update-ref", "-d", "refs/heads/main")
	until("the base is gone", func(u Update) bool { return u.Err != nil && len(u.State.Files) == 2 })
	gittest.Git(t, dir, "update-ref", "refs/heads/main", "feat~2")
	until("the base is back", func(u Update) bool { return u.Err == nil && len(u.State.Files) == 3 })
}
