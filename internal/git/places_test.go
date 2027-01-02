package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

func places(t *testing.T, r *Repo) Places {
	t.Helper()
	p, err := r.Places(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// under is paths below root, relative to it and sorted, in one string.
func under(t *testing.T, root string, paths []string) string {
	t.Helper()
	var out []string
	for _, p := range paths {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestPlaces(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	for name, text := range map[string]string{
		".gitignore":      "*.log\n/build/\n",
		"src/deep/x.go":   "x\n",
		"new/n.txt":       "n\n",
		"build/out/y":     "y\n",
		"logs/a.log":      "a\n",
		"venv/.gitignore": "*\n",
		"venv/lib/z":      "z\n",
	} {
		gittest.Write(t, dir, name, text)
	}
	gittest.Git(t, dir, "add", "src")
	for _, d := range []string{"empty/below", "src/hollow", magic + "x/e", "logs/build", "fake/.git", "fake/e"} {
		mkdir(t, filepath.Join(dir, d))
	}
	gittest.Init(t, filepath.Join(dir, "nested"))
	gittest.Write(t, dir, "nested/sub/in.txt", "in\n")
	gittest.Commit(t, filepath.Join(dir, "nested"), "in")

	p := places(t, r)
	if got, want := under(t, r.Root(), p.Files), ".gitignore a.txt b.txt nested new/n.txt src/deep/x.go"; got != want {
		t.Errorf("Files = %q, want %q", got, want)
	}
	wantDirs := strings.Fields(". " + magic + "x " + magic + "x/e empty empty/below fake fake/e logs logs/build nested new src src/deep src/hollow venv")
	slices.Sort(wantDirs)
	if got, want := under(t, r.Root(), p.Dirs), strings.Join(wantDirs, " "); got != want {
		t.Errorf("Dirs = %q, want %q", got, want)
	}
	if got, want := under(t, r.Root(), p.Rules), ".git/index .git/info/exclude venv/.gitignore"; got != want {
		t.Errorf("Rules = %q, want %q", got, want)
	}
}

func TestPlacesListAConflictOnce(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "a.txt", "ours\n")
	gittest.Commit(t, dir, "ours")
	gittest.Git(t, dir, "checkout", "-q", "main")
	gittest.Write(t, dir, "a.txt", "theirs\n")
	gittest.Commit(t, dir, "theirs")
	if _, err := r.git(t.Context(), "merge", "-q", "feat"); err == nil {
		t.Fatal("the merge has no conflict")
	}
	if got := under(t, r.Root(), places(t, r).Files); got != "a.txt b.txt" {
		t.Errorf("Files = %q, want each once", got)
	}
}

func TestPlacesOfAnEmptyRepository(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	r := open(t, dir)
	if p := places(t, r); len(p.Files) != 0 || under(t, r.Root(), p.Dirs) != "." {
		t.Errorf("got %+v, want no files and only the root", p)
	}
}

// In a linked worktree, some files are its own and some those of the main one.
func TestRefFilesOfALinkedWorktree(t *testing.T) {
	t.Parallel()
	_, dir := repo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gittest.Git(t, dir, "worktree", "add", "-q", "-b", "topic", wt)
	r := open(t, wt)
	main, err := filepath.EvalSymlinks(filepath.Join(dir, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	got := r.RefFiles()
	for _, name := range []string{
		"worktrees/wt/HEAD", "worktrees/wt/logs/HEAD", "worktrees/wt/FETCH_HEAD", "worktrees/wt/reftable/tables.list",
		"refs/heads/topic", "packed-refs", "config", "FETCH_HEAD", "reftable/tables.list",
	} {
		if !slices.Contains(got, filepath.Join(main, name)) {
			t.Errorf("RefFiles has no %s: %q", name, got)
		}
	}
	if rules := under(t, main, places(t, r).Rules); rules != "info/exclude worktrees/wt/index" {
		t.Errorf("Rules = %q, want the index of the worktree and the shared exclude", rules)
	}
}

func TestNestedRefFiles(t *testing.T) {
	t.Parallel()
	_, dir := repo(t)
	wt := filepath.Join(dir, "wt")
	gittest.Git(t, dir, "worktree", "add", "-q", "-b", "topic", wt)
	for _, tt := range []struct{ dir, want string }{
		{dir, filepath.Join(dir, ".git/refs/heads/feat")},
		{wt, filepath.Join(dir, ".git/refs/heads/topic")},
	} {
		got := NestedRefFiles(tt.dir)
		// Git writes real paths, and the temporary folder can be behind a link.
		if !slices.ContainsFunc(got, func(p string) bool { return sameFile(p, tt.want) }) {
			t.Errorf("NestedRefFiles(%q) = %q, want %q in it", tt.dir, got, tt.want)
		}
	}

	// Files that say something else than git would write.
	for name, text := range map[string]string{"none": "", "text": "hello\n", "gone": "gitdir: ../nowhere\n"} {
		bad := filepath.Join(t.TempDir(), name)
		mkdir(t, bad)
		if text != "" {
			gittest.Write(t, bad, ".git", text)
		}
		for _, p := range NestedRefFiles(bad) {
			if _, err := os.Stat(p); err == nil {
				t.Errorf("%s: NestedRefFiles gives %q", name, p)
			}
		}
	}
	out := t.TempDir()
	gittest.Write(t, out, ".git/HEAD", "ref: ../../secret\n")
	for _, p := range NestedRefFiles(out) {
		if !strings.HasPrefix(p, filepath.Join(out, ".git")) {
			t.Errorf("a branch name leads to %q, outside the repository", p)
		}
	}
}

func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// A branch that another worktree or a push moves has a file among these that
// changes with it.
func TestRefFilesOfOtherBranches(t *testing.T) {
	r, _ := repo(t)
	common := filepath.Join(r.Root(), ".git")
	for rev, want := range map[string]string{
		"main":            "refs/heads/main",
		"main~2":          "refs/heads/main",
		"origin/main":     "refs/remotes/origin/main",
		"refs/heads/main": "refs/heads/main",
		"v1^{commit}":     "refs/tags/v1",
		"heads/main@{1}":  "refs/heads/main",
	} {
		if got := r.RefFiles(rev); !slices.Contains(got, filepath.Join(common, want)) {
			t.Errorf("RefFiles(%q) = %q, without %s", rev, got, want)
		}
	}
	for _, rev := range []string{"", "@", "../../x", "/etc/hosts"} {
		for _, p := range r.RefFiles(rev) {
			if !strings.HasPrefix(p, common) {
				t.Errorf("RefFiles(%q) has %s", rev, p)
			}
		}
	}
}
