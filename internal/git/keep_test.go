package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

func wantBase(t *testing.T, r *Repo, want string) {
	t.Helper()
	if got, err := r.SavedBase(t.Context()); got != want || err != nil {
		t.Errorf("SavedBase = %q, %v; want %q", got, err, want)
	}
}

func saveBase(t *testing.T, r *Repo, name string) {
	t.Helper()
	if err := r.SaveBase(t.Context(), name); err != nil {
		t.Fatal(err)
	}
}

// linked is another worktree of the repository in dir.
func linked(t *testing.T, dir string) (*Repo, string) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	gittest.Git(t, dir, "worktree", "add", "-q", other, "main")
	return open(t, other), other
}

func TestSavedBase(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	wantBase(t, r, "")
	saveBase(t, r, "main")
	saveBase(t, r, "origin/日本語")
	wantBase(t, r, "origin/日本語")
	wantBase(t, open(t, dir), "origin/日本語")

	r2, _ := linked(t, dir)
	wantBase(t, r2, "") // each worktree has its own
	saveBase(t, r2, "-x")
	wantBase(t, r2, "-x")
	wantBase(t, r, "origin/日本語")

	files, err := os.ReadDir(filepath.Join(dir, ".git", keepDir))
	if err != nil || len(files) != 1 || files[0].Name() != baseName {
		t.Errorf("what is kept is %v, %v", files, err)
	}
	gittest.Git(t, dir, "worktree", "remove", "--force", r2.Root())
	if left, _ := filepath.Glob(filepath.Join(dir, ".git", "worktrees", "*")); len(left) > 0 {
		t.Errorf("the worktree is gone and left %v", left)
	}
}

// TestKeptByOthers finds something else where the base is kept.
func TestKeptByOthers(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	saveBase(t, r, "main")
	path := filepath.Join(dir, ".git", keepDir, baseName)
	for _, bad := range []string{"", "\n", "a b", "a\nb", "a\x1b[2J", strings.Repeat("x", 5000), strings.Repeat("x", 2*smallFile)} {
		if err := r.SaveBase(t.Context(), bad); err == nil {
			t.Errorf("SaveBase(%.20q) is taken", bad)
		}
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		wantBase(t, r, "")
	}
	remove(t, path)
	if err := os.Mkdir(path, 0o750); err != nil {
		t.Fatal(err)
	}
	if got, err := r.SavedBase(t.Context()); got != "" || err == nil {
		t.Errorf("a folder in its place gave %q, %v", got, err)
	}
	if err := r.SaveBase(t.Context(), "main"); err == nil {
		t.Error("a folder in its place was replaced")
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Errorf("a save that failed left %v, %v", files, err)
	}
}

// TestKeptThroughLinks has a link that leads to a file of someone else, in
// place of the file and of its folder.
func TestKeptThroughLinks(t *testing.T) {
	t.Parallel()
	for _, link := range []string{keepDir, keepDir + "/" + baseName} {
		t.Run(link, func(t *testing.T) {
			t.Parallel()
			r, dir := repo(t)
			saveBase(t, r, "main")
			other := t.TempDir()
			secret := filepath.Join(other, baseName)
			if err := os.WriteFile(secret, []byte("secret\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			path, to := filepath.Join(dir, ".git", link), other
			if link != keepDir {
				to = secret
			}
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(to, path); err != nil {
				t.Fatal(err)
			}
			if got, err := r.SavedBase(t.Context()); got != "" || err == nil {
				t.Errorf("read %q through it, %v", got, err)
			}
			_ = r.SaveBase(t.Context(), "feat") // a link in place of the file is replaced
			if b, err := os.ReadFile(secret); err != nil || string(b) != "secret\n" {
				t.Errorf("the file it leads to has %q, %v", b, err)
			}
			if link != keepDir {
				wantBase(t, r, "feat")
			}
			if files, err := os.ReadDir(other); err != nil || len(files) != 1 {
				t.Errorf("beside the file it leads to are %v, %v", files, err)
			}
		})
	}
}

// TestSavedBaseWithGitDir has the variables of git say where the repository is,
// as they do in a hook, or for files that are kept apart from their repository.
func TestSavedBaseWithGitDir(t *testing.T) {
	t.Parallel()
	_, dir := repo(t)
	work := t.TempDir()
	gitDir := filepath.Join(dir, ".git")
	apart := openEnv(t, work, append(gittest.Env(t), "GIT_DIR="+gitDir, "GIT_WORK_TREE="+work))
	saveBase(t, apart, "feat")
	wantBase(t, apart, "feat")
	wantBase(t, open(t, dir), "feat")

	// The folder of git goes away while it is used.
	if err := os.Rename(gitDir, gitDir+".gone"); err != nil {
		t.Fatal(err)
	}
	if got, err := apart.SavedBase(t.Context()); got != "" || err == nil {
		t.Errorf("without a repository SavedBase = %q, %v", got, err)
	}
	if err := apart.SaveBase(t.Context(), "main"); err == nil {
		t.Error("without a repository the base is saved")
	}
	if _, err := os.Stat(gitDir); err == nil {
		t.Error("a folder was made where git had its own")
	}
}

// TestKeptThroughMaintenance cleans up in each worktree and looks at the other:
// git has to work there, and what is kept has to be there still.
func TestKeptThroughMaintenance(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	r2, other := linked(t, dir)
	refs := func() string { return gittest.Git(t, dir, "for-each-ref") + gittest.Git(t, other, "for-each-ref") }
	before := refs()
	saveBase(t, r, "main")
	saveBase(t, r2, "feat")
	for _, at := range [][2]string{{other, dir}, {dir, other}} {
		gittest.Git(t, at[0], "gc", "-q", "--prune=now")
		for _, args := range [][]string{{"log", "--all", "--oneline"}, {"gc", "-q"}, {"fsck", "--strict"}, {"for-each-ref"}} {
			gittest.Git(t, at[1], args...)
		}
	}
	wantBase(t, r, "main")
	wantBase(t, r2, "feat")
	if after := refs(); after != before {
		t.Errorf("the refs were\n%sand are\n%s", before, after)
	}
	mirror := filepath.Join(t.TempDir(), "mirror")
	gittest.Git(t, dir, "init", "-q", "--bare", mirror)
	gittest.Git(t, dir, "push", "-q", "--mirror", mirror)
	if got := gittest.Git(t, mirror, "for-each-ref"); strings.Contains(got, "rexiew") {
		t.Errorf("a mirror was sent\n%s", got)
	}
}
