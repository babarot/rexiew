package git

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/run"
)

func revParse(t *testing.T, dir, rev string) string {
	t.Helper()
	return strings.TrimSpace(gittest.Git(t, dir, "rev-parse", rev))
}

func TestTrees(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	ctx := t.Context()
	gittest.Git(t, dir, "checkout", "-q", "main")
	gittest.Write(t, dir, "c.txt", "sea\n")
	gittest.Commit(t, dir, "c")
	gittest.Git(t, dir, "checkout", "-q", "feat")

	// main went on after feat left it, so its own tree is not the base.
	base, err := r.MergeBaseTree(ctx, "main")
	if want := revParse(t, dir, "main~1^{tree}"); string(base) != want || err != nil {
		t.Errorf("MergeBaseTree(main) = %s, %v; want %s", base, err, want)
	}
	tree, err := r.CommitTree(ctx, "main")
	if want := revParse(t, dir, "main^{tree}"); string(tree) != want || err != nil {
		t.Errorf("CommitTree(main) = %s, %v; want %s", tree, err, want)
	}
	parent, err := r.ParentTree(ctx, "feat")
	if err != nil {
		t.Fatal(err)
	}
	if got := names(diff(t, r, parent, head(t, r))); got != "Ab.txt" {
		t.Errorf("the last commit changes %q, want Ab.txt", got)
	}
	root, err := r.ParentTree(ctx, "feat~1")
	if err != nil {
		t.Fatal(err)
	}
	if got := names(diff(t, r, root, parent)); got != "Aa.txt" {
		t.Errorf("the first commit changes %q, want Aa.txt", got)
	}
}

func TestParentTreeOfAMerge(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Git(t, dir, "checkout", "-q", "main")
	gittest.Write(t, dir, "c.txt", "sea\n")
	gittest.Commit(t, dir, "c")
	gittest.Git(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "feat")
	got, err := r.ParentTree(t.Context(), "HEAD")
	if want := revParse(t, dir, "HEAD^1^{tree}"); string(got) != want || err != nil {
		t.Errorf("ParentTree of a merge = %s, %v; want the first parent %s", got, err, want)
	}
}

func TestNoCommits(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			gittest.Init(t, dir, "--object-format="+format)
			r := open(t, dir)
			wantUncommitted(t, r, "")
			gittest.Write(t, dir, "a.txt", "one\n")
			if f := uncommitted(t, r)["a.txt"]; f.Status != Added || f.New.Text != "one\n" {
				t.Errorf("a.txt is %+v, want it added", f)
			}
			if _, err := r.MergeBaseTree(t.Context(), "main"); !errors.Is(err, ErrNoCommits) {
				t.Errorf("MergeBaseTree = %v, want ErrNoCommits", err)
			}
			gittest.Commit(t, dir, "a")
			wantUncommitted(t, r, "")
			parent, err := r.ParentTree(t.Context(), "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			if got := names(diff(t, r, parent, head(t, r))); got != "Aa.txt" {
				t.Errorf("the first commit changes %q, want Aa.txt", got)
			}
		})
	}
}

func TestMergeBaseErrors(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	_, err := r.MergeBaseTree(t.Context(), "nope")
	if code, ok := run.ExitCode(err); !ok || code != 128 || err.Error() != "git merge-base: Not a valid object name nope" {
		t.Errorf("got %v, want what git says about nope", err)
	}
	gittest.Git(t, dir, "checkout", "-q", "--orphan", "other")
	gittest.Commit(t, dir, "other")
	if _, err := r.MergeBaseTree(t.Context(), "main"); err == nil || err.Error() != "main and HEAD have no commit in common" {
		t.Errorf("got %v, want that they have no commit in common", err)
	}
}

// Taking a commit that cannot be read for none would show every file as
// added.
func TestBrokenHistoryIsNotAnEmptyOne(t *testing.T) {
	t.Parallel()
	drop := func(t *testing.T, dir, rev string) {
		t.Helper()
		id := revParse(t, dir, rev)
		remove(t, filepath.Join(dir, ".git", "objects", id[:2], id[2:]))
	}
	t.Run("the parent is missing", func(t *testing.T) {
		t.Parallel()
		r, dir := repo(t)
		drop(t, dir, "HEAD^")
		if tree, err := r.ParentTree(t.Context(), "HEAD"); err == nil {
			t.Errorf("ParentTree = %s, want an error", tree)
		}
	})
	t.Run("the commit is missing", func(t *testing.T) {
		t.Parallel()
		r, dir := repo(t)
		drop(t, dir, "HEAD")
		if tree, err := r.HeadTree(t.Context()); err == nil {
			t.Errorf("HeadTree = %s, want an error", tree)
		}
	})
	t.Run("the branch is empty", func(t *testing.T) {
		t.Parallel()
		// As a crash can leave it.
		r, dir := repo(t)
		if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "feat"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if tree, err := r.HeadTree(t.Context()); err == nil {
			t.Errorf("HeadTree = %s, want an error", tree)
		}
	})
	t.Run("no such commit", func(t *testing.T) {
		t.Parallel()
		r, _ := repo(t)
		if tree, err := r.ParentTree(t.Context(), "nope"); err == nil || err.Error() != `no commit "nope" in this repository` {
			t.Errorf("ParentTree(nope) = %s, %v; want an error", tree, err)
		}
	})
}

func TestDetachedHead(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Git(t, dir, "checkout", "-q", "--detach", "main")
	gittest.Write(t, dir, "a.txt", "two\n")
	wantUncommitted(t, r, "Ma.txt")
}

// A branch can have any name in a repository that others write to, and git
// must not take one for an option, such as one that writes a file.
func TestRevIsNoOption(t *testing.T) {
	t.Parallel()
	r, _ := repo(t)
	ctx := t.Context()
	out := filepath.Join(t.TempDir(), "out")
	for _, rev := range []string{"--output=" + out, "--independent", "--all", "-h", "-", ""} {
		for name, f := range map[string]func() (Tree, error){
			"CommitTree":    func() (Tree, error) { return r.CommitTree(ctx, rev) },
			"ParentTree":    func() (Tree, error) { return r.ParentTree(ctx, rev) },
			"MergeBaseTree": func() (Tree, error) { return r.MergeBaseTree(ctx, rev) },
			"Diff":          func() (Tree, error) { _, err := r.Diff(ctx, Tree(rev), head(t, r)); return "", err },
		} {
			if tree, err := f(); err == nil {
				t.Errorf("%s(%q) = %q, want an error", name, rev, tree)
			}
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("git took a revision for --output and wrote the file")
	}
}

// A branch whose name starts with a dash can still be compared with.
func TestBranchWithADash(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Git(t, dir, "update-ref", "refs/heads/-x", "main")
	want := revParse(t, dir, "main^{tree}")
	if got, err := r.MergeBaseTree(t.Context(), "-x"); string(got) != want || err != nil {
		t.Errorf("MergeBaseTree(-x) = %s, %v; want %s", got, err, want)
	}
	if got, err := r.CommitTree(t.Context(), "-x"); string(got) != want || err != nil {
		t.Errorf("CommitTree(-x) = %s, %v; want %s", got, err, want)
	}
}

// Git shows the oldest commit of a shallow clone as one that added every file.
func TestShallowClone(t *testing.T) {
	t.Parallel()
	_, dir := repo(t)
	gittest.Write(t, dir, "c.txt", "sea\n")
	gittest.Commit(t, dir, "c")
	to := filepath.Join(t.TempDir(), "clone")
	gittest.Git(t, dir, "clone", "-q", "--depth=2", "--branch=feat", "file://"+filepath.ToSlash(dir), to)
	r := open(t, to)
	h, err := r.History(t.Context(), "origin/main")
	if err != nil || len(h.Commits) != 2 || h.Since {
		t.Fatalf("History = %+v, %v", h, err)
	}
	if _, err := r.ParentTree(t.Context(), h.Commits[0].ID); err != nil {
		t.Error(err)
	}
	if tree, err := r.ParentTree(t.Context(), h.Commits[1].ID); err == nil || !strings.Contains(err.Error(), "shallow") {
		t.Errorf("the tree before the oldest is %s, %v", tree, err)
	}
}
