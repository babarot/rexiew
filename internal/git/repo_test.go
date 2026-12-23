package git

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

func TestOpenOutsideARepository(t *testing.T) {
	t.Parallel()
	_, err := Open(t.Context(), gittest.Env(t), slog.New(slog.DiscardHandler), t.TempDir())
	if err == nil || !strings.HasPrefix(err.Error(), "git rev-parse: not a git repository") || strings.Contains(err.Error(), "\n") {
		t.Errorf("got %v, want one line that says it is not a repository", err)
	}
}

func TestOpenRoot(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"repo", "a\nb", "end\n", " spaces ", "-dash"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tmp := t.TempDir()
			dir := filepath.Join(tmp, name)
			gittest.Init(t, dir)
			gittest.Write(t, dir, "sub/a.txt", "one\n")
			symlink(t, dir, filepath.Join(tmp, "link"))
			want, err := filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			// From a folder in it, and through a link.
			r := open(t, filepath.Join(tmp, "link", "sub"))
			if r.Root() != want {
				t.Errorf("Root = %q, want %q", r.Root(), want)
			}
			wantUncommitted(t, r, "Asub/a.txt")
		})
	}
}

func TestContainsAndOwns(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "sub/x", "x\n")
	gittest.Init(t, filepath.Join(dir, "nested"))
	gittest.Write(t, dir, "nested/sub/x", "x\n")
	gittest.Git(t, dir, "worktree", "add", "-q", filepath.Join(dir, "wt"), "main")
	tmp := filepath.Dir(dir)
	symlink(t, filepath.Join(dir, "sub"), filepath.Join(tmp, "into"))
	symlink(t, tmp, filepath.Join(dir, "out"))
	if err := os.Mkdir(dir+"x", 0o755); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		dir            string
		contains, owns bool
	}{
		{dir, true, true},
		{filepath.Join(dir, "sub"), true, true},
		{filepath.Join(tmp, "into"), true, true},
		{filepath.Join(dir, "nested"), true, false},
		{filepath.Join(dir, "nested", "sub"), true, false},
		{filepath.Join(dir, "wt"), true, false},
		{filepath.Join(dir, ".git"), true, false},
		{filepath.Join(dir, "gone"), true, false},
		{filepath.Join(dir, "out"), false, false},
		{dir + "x", false, false}, // only the name starts the same
		{tmp, false, false},
		{"sub", false, false},
		{"", false, false},
	} {
		if got := r.Contains(tt.dir); got != tt.contains {
			t.Errorf("Contains(%q) = %v, want %v", tt.dir, got, tt.contains)
		}
		if got, err := r.Owns(t.Context(), tt.dir); got != tt.owns || err != nil {
			t.Errorf("Owns(%q) = %v, %v; want %v", tt.dir, got, err, tt.owns)
		}
	}
}

// An alias or a hook of git starts programs with GIT_DIR set, and git then
// gives the same answer in every folder.
func TestOwnsWithGitDirSet(t *testing.T) {
	t.Parallel()
	_, dir := repo(t)
	nested := filepath.Join(dir, "nested")
	gittest.Init(t, nested)
	r := openEnv(t, dir, append(gittest.Env(t), "GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir))
	if got, err := r.Owns(t.Context(), nested); got || err != nil {
		t.Errorf("Owns(a nested repository) = %v, %v; want false", got, err)
	}
	if got, err := r.Owns(t.Context(), dir); !got || err != nil {
		t.Errorf("Owns(the root) = %v, %v; want true", got, err)
	}
}

// When git cannot be asked, the answer is not known, which is not a no.
func TestOwnsUnknown(t *testing.T) {
	t.Parallel()
	env, bin := fakeGit(t, `[ -e "$D/broken" ] && kill -9 $$; exec "$GIT" "$@"`)
	r, dir := repoEnv(t, env)
	gittest.Write(t, bin, "broken", "")
	if _, err := r.Owns(t.Context(), dir); err == nil {
		t.Error("Owns with a git that dies gives no error")
	}
	if got, err := r.Owns(t.Context(), filepath.Dir(dir)); got || err != nil {
		t.Errorf("Owns(outside) = %v, %v; want false without asking git", got, err)
	}
}

func TestWorktreeRoot(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "sub/x", "x\n")
	nested := filepath.Join(dir, "nested")
	gittest.Init(t, nested)
	link := filepath.Join(filepath.Dir(dir), "link")
	symlink(t, dir, link)
	env := append(gittest.Env(t), "GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir)
	for _, tt := range []struct{ dir, want string }{
		{dir, r.Root()},
		{filepath.Join(link, "sub"), r.Root()},
		{nested, filepath.Join(r.Root(), "nested")},
		{filepath.Dir(dir), ""},
		{filepath.Join(dir, "gone"), ""},
	} {
		if got, err := WorktreeRoot(t.Context(), env, tt.dir); got != tt.want || err != nil {
			t.Errorf("WorktreeRoot(%q) = %q, %v; want %q", tt.dir, got, err, tt.want)
		}
	}
	broken, _ := fakeGit(t, `kill -9 $$`)
	if got, err := WorktreeRoot(t.Context(), broken, dir); got != "" || err == nil {
		t.Errorf("with a git that dies it is %q, %v; want an error", got, err)
	}
}
