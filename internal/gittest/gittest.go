// Package gittest helps tests that need a Git repository. The git it runs
// has none of the settings, hooks and templates of the user, so a test gives
// the same result everywhere.
package gittest

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

// Env is an environment that has git in its PATH and nothing of the user's.
// The test is skipped when there is no git.
func Env(tb testing.TB) xdg.Env {
	tb.Helper()
	// As main does, a test starts from the environment of the process.
	git, err := run.LookPath(os.Environ(), "git")
	if err != nil {
		tb.Skip("git is not installed")
	}
	return xdg.Env{
		"PATH=" + strings.Join([]string{filepath.Dir(git), "/usr/bin", "/bin"}, string(filepath.ListSeparator)),
		"TMPDIR=" + os.TempDir(),
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_TEMPLATE_DIR=",
		// The repositories of the tests are thrown away, so their commits
		// are by no one.
		"GIT_AUTHOR_NAME=t",
		"GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t",
		"GIT_COMMITTER_EMAIL=t@example.com",
		// Maintenance in the background would write to the repository while a
		// test reads it.
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0",
	}
}

// Git runs git in dir and returns its stdout.
func Git(tb testing.TB, dir string, args ...string) string {
	tb.Helper()
	return GitInput(tb, dir, "", args...)
}

// GitInput is Git with in on stdin.
func GitInput(tb testing.TB, dir, in string, args ...string) string {
	tb.Helper()
	out, err := run.Output(tb.Context(), run.Cmd{
		Name: "git", Args: args, Dir: dir, Env: Env(tb), Stdin: strings.NewReader(in),
	})
	if err != nil {
		tb.Fatalf("git %q: %v\n%s", args, err, run.Stderr(err))
	}
	return string(out)
}

// Init makes dir a repository with the branch main and no commit. args are
// more options of git init.
func Init(tb testing.TB, dir string, args ...string) {
	tb.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		tb.Fatal(err)
	}
	Git(tb, dir, append([]string{"init", "-q", "-b", "main"}, args...)...)
}

// Commit commits everything in the working tree of dir, even when nothing
// changed.
func Commit(tb testing.TB, dir, message string) {
	tb.Helper()
	Git(tb, dir, "add", "-A")
	Git(tb, dir, "commit", "-q", "--allow-empty", "-m", message)
}

// Write writes the file name in dir, making the folders it is in.
func Write(tb testing.TB, dir, name, content string) {
	tb.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		tb.Fatal(err)
	}
}

// Program writes a program of a test to path. No other process begins
// meanwhile: it would have the file open until it is a program of its own, and
// Linux runs none that somebody can write to.
func Program(tb testing.TB, path, script string) {
	tb.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		tb.Fatal(err)
	}
}
