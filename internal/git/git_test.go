package git

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/xdg"
)

func open(t *testing.T, dir string) *Repo {
	t.Helper()
	return openEnv(t, dir, gittest.Env(t))
}

func openEnv(t *testing.T, dir string, env xdg.Env) *Repo {
	t.Helper()
	r, err := Open(t.Context(), env, slog.New(slog.DiscardHandler), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return r
}

// repo has a.txt on main, and b.txt committed after it on feat, which is
// checked out. Its name ends with a space, which must not get lost.
func repo(t *testing.T) (*Repo, string) {
	t.Helper()
	return repoEnv(t, gittest.Env(t))
}

// oddName is a name that a folder can have and that is cut off where it is not
// taken whole.
var oddName = func() string {
	if runtime.GOOS == "windows" {
		return " a repo" // the end of a name is cut off there
	}
	return "a repo "
}()

// magic is how a name begins that git could take for more than a name.
var magic = func() string {
	if runtime.GOOS == "windows" {
		return "!(" // a name has no colon there
	}
	return ":("
}()

func repoEnv(t *testing.T, env xdg.Env) (*Repo, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), oddName)
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a.txt", "one\n")
	gittest.Commit(t, dir, "a")
	gittest.Git(t, dir, "checkout", "-q", "-b", "feat")
	gittest.Write(t, dir, "b.txt", "bee\n")
	gittest.Commit(t, dir, "b")
	return openEnv(t, dir, env), dir
}

func snapshot(t *testing.T, r *Repo) Tree {
	t.Helper()
	tree, err := r.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func head(t *testing.T, r *Repo) Tree {
	t.Helper()
	tree, err := r.HeadTree(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func diff(t *testing.T, r *Repo, from, to Tree) []File {
	t.Helper()
	files, err := r.Diff(t.Context(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// uncommitted is what the working tree changes, by path.
func uncommitted(t *testing.T, r *Repo) map[string]File {
	t.Helper()
	m := map[string]File{}
	for _, f := range diff(t, r, head(t, r), snapshot(t, r)) {
		m[f.Path] = f
	}
	return m
}

// names is files in one line, such as "Aa.txt Mb.txt".
func names(files []File) string {
	var s []string
	for _, f := range files {
		s = append(s, f.Status.String()+f.Path)
	}
	return strings.Join(s, " ")
}

func wantUncommitted(t *testing.T, r *Repo, want string) {
	t.Helper()
	if got := names(diff(t, r, head(t, r), snapshot(t, r))); got != want {
		t.Errorf("uncommitted changes are %q, want %q", got, want)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// fakeGit is an environment whose git is the script body, which can run the
// real one as "$GIT". Files the script needs go next to it, in $D.
func fakeGit(t *testing.T, body string) (env xdg.Env, dir string) {
	t.Helper()
	env = gittest.Env(t)
	dir = t.TempDir()
	path := env.Get("PATH")
	script := "#!/bin/sh\nD='" + dir + "'\nGIT='" + filepath.Join(filepath.SplitList(path)[0], "git") + "'\n" + body
	gittest.Program(t, filepath.Join(dir, "git"), script)
	return append(env, "PATH="+dir+string(filepath.ListSeparator)+path), dir
}
