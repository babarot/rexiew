package git

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

func TestFileAt(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "-x/日本 語.txt", "first\n")
	gittest.Write(t, dir, "bin", "a\x00b")
	gittest.Write(t, dir, "large", strings.Repeat("x", MaxFileBytes+1))
	gittest.Git(t, dir, "add", "-A")
	gittest.Commit(t, dir, "then")
	then := strings.TrimSpace(gittest.Git(t, dir, "rev-parse", "HEAD"))
	gittest.Write(t, dir, "-x/日本 語.txt", "second\n")
	gittest.Git(t, dir, "add", "-A")
	gittest.Commit(t, dir, "now")

	for _, tt := range []struct {
		path, text string
		skip       Skip
	}{{"-x/日本 語.txt", "first\n", NotSkipped}, {"bin", "", Binary}, {"large", "", TooManyBytes}} {
		c, skip, err := r.FileAt(t.Context(), then, tt.path)
		if c.Text != tt.text || skip != tt.skip || err != nil {
			t.Errorf("%s is %.20q, %v, %v", tt.path, c.Text, skip, err)
		}
	}
	if _, _, err := r.FileAt(t.Context(), then, "none"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file that is not there gives %v", err)
	}
	for _, path := range []string{"-x", "../a"} {
		if _, _, err := r.FileAt(t.Context(), then, path); err == nil {
			t.Errorf("%s is a file", path)
		}
	}
}

// TestFileAtFetchesNothing asks a partial clone for a file it does not have.
func TestFileAtFetchesNothing(t *testing.T) {
	t.Parallel()
	_, dir := repo(t)
	gittest.Git(t, dir, "config", "uploadpack.allowFilter", "true")
	gittest.Git(t, dir, "config", "uploadpack.allowAnySHA1InWant", "true")
	clone := t.TempDir()
	gittest.Git(t, clone, "clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+dir, "part")
	r := openEnv(t, clone+"/part", gittest.Env(t))
	if c, _, err := r.FileAt(t.Context(), "HEAD", "a.txt"); err == nil {
		t.Errorf("%q was fetched", c.Text)
	}
}

func TestPushFiles(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Git(t, dir, "switch", "-qc", "a/b")
	remotes := filepath.Join(dir, ".git", "refs", "remotes")
	inRepo := func() (out []string) {
		for _, f := range r.PushFiles() {
			out = append(out, filepath.ToSlash(f[strings.LastIndex(f, "refs"):]))
		}
		return out
	}
	if got, want := inRepo(), []string{"refs/remotes"}; !slices.Equal(got, want) {
		t.Errorf("without a remote they are %q, want %q", got, want)
	}
	if err := os.MkdirAll(filepath.Join(remotes, "origin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := inRepo(), []string{"refs/remotes", "refs/remotes/origin", "refs/remotes/origin/a/b"}; !slices.Equal(got, want) {
		t.Errorf("they are %q, want %q", got, want)
	}
}
