package git

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
)

func TestSavedTurn(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	began := time.Now()
	sure := began.Add(time.Hour)
	saved := func(r *Repo, want Tree) {
		t.Helper()
		got, err := r.SavedTurn(t.Context())
		if got.Tree != want || err != nil {
			t.Errorf("SavedTurn = %q, %v; want %q", got, err, want)
		}
		if known := want != ""; known && (!got.Began.Equal(began) || !got.Sure.Equal(sure)) || !known && got != (Turn{}) {
			t.Errorf("SavedTurn has the times %v and %v, want %v and %v", got.Began, got.Sure, began, sure)
		}
	}
	saved(r, "")
	gittest.Write(t, dir, "new.txt", "new\n")
	tree, err := r.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SaveTurn(t.Context(), Turn{tree, began, sure}); err != nil {
		t.Fatal(err)
	}
	saved(open(t, dir), tree)
	other, _ := linked(t, dir)
	saved(other, "") // each worktree has its own

	for _, bad := range []string{"main", "--all", string(tree)[:39], string(tree) + "\nx", "\x1b[2J"} {
		if err := r.SaveTurn(t.Context(), Turn{Tree: Tree(bad)}); err == nil {
			t.Errorf("SaveTurn(%q) is taken", bad)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git", "rexiew", "turn"), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		saved(r, "")
	}
	// One without its times, or with half of them, has none.
	began, sure = time.Time{}, time.Time{}
	for _, line := range []string{string(tree), string(tree) + " 2030-01-02T03:04:05Z", string(tree) + " x y"} {
		if err := os.WriteFile(filepath.Join(dir, ".git", "rexiew", "turn"), []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		saved(r, tree)
	}
	if err := r.SaveTurn(t.Context(), Turn{}); err != nil {
		t.Fatal(err)
	}
	saved(r, "")
}

func TestWholeTree(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "new/file.txt", "never committed\n")
	tree, err := r.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.WholeTree(t.Context(), tree); got != tree || err != nil {
		t.Errorf("WholeTree = %q, %v", got, err)
	}
	// The tree itself is still there when only a file of it went.
	blob := gittest.Git(t, dir, "rev-parse", string(tree)+":new/file.txt")
	remove(t, filepath.Join(dir, ".git", "objects", blob[:2], blob[2:40]))
	if _, err := r.WholeTree(t.Context(), tree); !errors.Is(err, ErrTreeGone) {
		t.Errorf("without a file of it: %v", err)
	}
	gittest.Git(t, dir, "prune", "--expire=now")
	for _, gone := range []Tree{tree, "", "--all"} {
		if _, err := r.WholeTree(t.Context(), gone); !errors.Is(err, ErrTreeGone) {
			t.Errorf("WholeTree(%q) of one that is gone: %v", gone, err)
		}
	}
}
