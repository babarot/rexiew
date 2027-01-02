package git

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

func TestListing(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	for _, p := range []string{".gitignore", "a.txt", "gone.txt", "kept.log", "日本 語/x y.txt", "sparse.txt"} {
		gittest.Write(t, dir, p, "*.log\n")
	}
	gittest.Git(t, dir, "add", "-f", "kept.log")
	gittest.Commit(t, dir, "first")
	gittest.Git(t, dir, "update-index", "--skip-worktree", "sparse.txt")
	remove(t, filepath.Join(dir, "sparse.txt"))
	remove(t, filepath.Join(dir, "gone.txt"))
	odd := "new\nline.txt"
	if runtime.GOOS == "windows" {
		odd = "new line.txt" // no name has a new line in it
	}
	gittest.Write(t, dir, odd, "x\n")
	gittest.Write(t, dir, "ignored.log", "x\n")
	gittest.Init(t, filepath.Join(dir, "inner"))
	gittest.Write(t, dir, "inner/a.txt", "x\n")
	gittest.Commit(t, filepath.Join(dir, "inner"), "inner")
	if err := os.Symlink("a.txt", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	r := open(t, dir)

	want := []string{".gitignore", "a.txt", "inner", "kept.log", "link", odd, "日本 語/x y.txt"}
	l, err := r.Listing(t.Context(), 100)
	if err != nil || !slices.Equal(l.Paths, want) || l.Left != 0 {
		t.Errorf("Listing = %q, %d left, %v; want %q", l.Paths, l.Left, err, want)
	}
	l, err = r.Listing(t.Context(), 3)
	if err != nil || !slices.Equal(l.Paths, want[:3]) || l.Left != 4 {
		t.Errorf("Listing of at most 3 = %q, %d left, %v", l.Paths, l.Left, err)
	}

	for path, want := range map[string]Kind{"a.txt": Regular, "link": Link, "inner": Repository, "日本 語": Folder} {
		k, to, err := r.KindOf(path)
		if k != want || err != nil || (to == "a.txt") != (k == Link) {
			t.Errorf("KindOf(%q) = %v, %q, %v; want %v", path, k, to, err, want)
		}
	}
	if _, _, err := r.KindOf("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("KindOf of a file that is gone: %v", err)
	}
	if _, _, err := r.KindOf("../repo/a.txt"); err == nil {
		t.Error("KindOf looks outside of the repository")
	}
}

func TestListingInConflict(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a.txt", "one\n")
	gittest.Commit(t, dir, "one")
	gittest.Git(t, dir, "checkout", "-q", "-b", "other")
	gittest.Write(t, dir, "a.txt", "two\n")
	gittest.Commit(t, dir, "two")
	gittest.Git(t, dir, "checkout", "-q", "main")
	gittest.Write(t, dir, "a.txt", "three\n")
	gittest.Commit(t, dir, "three")
	blob := gittest.Git(t, dir, "rev-parse", "main:a.txt")[:40]
	gittest.GitInput(t, dir, "0 "+"0000000000000000000000000000000000000000"+"\ta.txt\n100644 "+blob+" 1\ta.txt\n100644 "+blob+" 2\ta.txt\n100644 "+blob+" 3\ta.txt\n",
		"update-index", "--index-info")
	l, err := open(t, dir).Listing(t.Context(), 100)
	if err != nil || !slices.Equal(l.Paths, []string{"a.txt"}) {
		t.Errorf("Listing = %q, %v", l.Paths, err)
	}
}

func TestIgnored(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	gittest.Write(t, dir, ".gitignore", "node_modules/\n*.log\n")
	gittest.Write(t, dir, "src/a.go", "package a\n")
	gittest.Commit(t, dir, "first")
	for _, p := range []string{"x.log", "src/y.log", "src/node_modules/z.js", "new/only/z.log", "node_modules/.bin/tool",
		"node_modules/b.js", "node_modules/日本 語/c.js", "node_modules/own/d.js"} {
		gittest.Write(t, dir, p, "x\n")
	}
	gittest.Init(t, filepath.Join(dir, "node_modules", "own"))
	secret := t.TempDir()
	gittest.Write(t, secret, "secret", "x\n")
	for name, to := range map[string]string{"out": secret, "back": ".."} {
		if err := os.Symlink(to, filepath.Join(dir, "node_modules", name)); err != nil {
			t.Fatal(err)
		}
	}
	r := open(t, dir)
	l, err := r.Listing(t.Context(), 100)
	want := []string{"new/only/z.log", "node_modules/", "src/node_modules/", "src/y.log", "x.log"}
	if err != nil || !slices.Equal(l.Ignored, want) || !slices.Equal(l.Paths, []string{".gitignore", "src/a.go"}) {
		t.Errorf("Listing = %+v, %v; want %q as ignored", l, err, want)
	}

	in := func(path string, want ...string) {
		t.Helper()
		if got, err := r.InFolder(path); err != nil || got.More || !slices.Equal(got.Paths, want) {
			t.Errorf("InFolder(%q) = %+v, %v; want %q", path, got, err, want)
		}
	}
	in("node_modules/", "node_modules/.bin/", "node_modules/b.js", "node_modules/back", "node_modules/out", "node_modules/own/", "node_modules/日本 語/")
	in("node_modules/own/", "node_modules/own/d.js")
	for _, bad := range []string{"node_modules/out/", "node_modules/back/", "node_modules/back/src/", "x.log", "../", "/"} {
		if got, err := r.InFolder(bad); err == nil {
			t.Errorf("InFolder(%q) = %+v", bad, got)
		}
	}
	if _, err := r.InFolder("gone/"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("of one that is gone: %v", err)
	}
	for i := range MaxInFolder + 1 {
		if err := os.Mkdir(filepath.Join(dir, "src", "node_modules", fmt.Sprint(i)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := r.InFolder("src/node_modules/"); err != nil || !got.More || len(got.Paths) != MaxInFolder {
		t.Errorf("of a large one: %d, more %v, %v", len(got.Paths), got.More, err)
	}
}
