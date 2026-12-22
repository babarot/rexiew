package git

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

func TestHeadCommit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	r := open(t, dir)
	if _, err := r.HeadCommit(t.Context()); !errors.Is(err, ErrNoCommits) {
		t.Errorf("with no commit, the error is %v, want ErrNoCommits", err)
	}
	gittest.Git(t, dir, "config", "log.showSignature", "true")
	gittest.Git(t, dir, "config", "i18n.logOutputEncoding", "ISO-8859-1")
	gittest.Commit(t, dir, "a: é and more\n\nThe body.")
	id := strings.TrimSpace(gittest.Git(t, dir, "rev-parse", "--short", "HEAD"))
	got, err := r.HeadCommit(t.Context())
	if want := (Commit{ID: id, Subject: "a: é and more"}); got != want || err != nil {
		t.Errorf("HeadCommit = %+v, %v, want %+v", got, err, want)
	}
	gittest.Write(t, dir, ".git/HEAD", "ref: refs/heads/../broken\n")
	if _, err := r.HeadCommit(t.Context()); err == nil || errors.Is(err, ErrNoCommits) {
		t.Errorf("with a broken HEAD, the error is %v", err)
	}
}
