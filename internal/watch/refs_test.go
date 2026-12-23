package watch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
)

// TestRefs is told of what can bring another pull request, or another state of
// it, and of nothing else.
func TestRefs(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "shop")
	remote := filepath.Join(t.TempDir(), "remote.git")
	for _, d := range []string{dir, remote} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gittest.Init(t, remote, "--bare")
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a", "a\n")
	gittest.Git(t, dir, "add", "-A")
	gittest.Commit(t, dir, "one")
	gittest.Git(t, dir, "remote", "add", "origin", remote)
	gittest.Git(t, dir, "push", "-q", "origin", "HEAD:refs/heads/main")
	r := open(t, dir, gittest.Env(t))
	refs := NewRefs(func() []string { return append(r.RefFiles(), r.PushFiles()...) })
	next := func(what string, limit time.Duration, want bool) {
		t.Helper()
		ctx, done := context.WithTimeout(t.Context(), limit)
		defer done()
		if err := refs.Next(ctx); (err == nil) != want {
			t.Errorf("%s: %v", what, err)
		}
	}
	next("the first look", 10*time.Second, true)
	gittest.Write(t, dir, "a", "b\n")
	next("a file was written", 1200*time.Millisecond, false)
	for _, s := range []struct {
		what string
		args []string
	}{
		{"another branch", []string{"switch", "-q", "-c", "fix/total"}},
		{"a commit", []string{"commit", "-q", "-am", "two"}},
		{"a push", []string{"push", "-q", "origin", "HEAD"}},
		{"a push under another name", []string{"push", "-q", "origin", "HEAD:other"}},
		{"another remote", []string{"remote", "set-url", "origin", "https://example.com/x"}},
	} {
		gittest.Git(t, dir, s.args...)
		next(s.what, 10*time.Second, true)
	}
}
