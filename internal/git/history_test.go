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
	if got.Short != id || got.Subject != "a: é and more" || got.Author != "t" || got.Merge || err != nil {
		t.Errorf("HeadCommit = %+v, %v, want %s", got, err, id)
	}
	gittest.Write(t, dir, ".git/HEAD", "ref: refs/heads/../broken\n")
	if _, err := r.HeadCommit(t.Context()); err == nil || errors.Is(err, ErrNoCommits) {
		t.Errorf("with a broken HEAD, the error is %v", err)
	}
}

func history(t *testing.T, r *Repo, base string) (subjects string, h History) {
	t.Helper()
	h, err := r.History(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range h.Commits {
		s := c.Subject
		if c.Merge {
			s += "(merge)"
		}
		out = append(out, s)
	}
	return strings.Join(out, " "), h
}

func TestHistory(t *testing.T) {
	t.Parallel()
	r, dir := repo(t) // a on main, b on feat
	want := func(base, want string, since bool) {
		t.Helper()
		if got, h := history(t, r, base); got != want || h.Since != since || h.More {
			t.Errorf("History(%q) = %q, since %v, more %v; want %q, %v", base, got, h.Since, h.More, want, since)
		}
	}
	want("main", "b", true)
	for _, base := range []string{"", "nope", "HEAD", "feat", "--output=x"} {
		want(base, "b a", false)
	}

	// What a merge brought is not listed, only the merge.
	gittest.Git(t, dir, "checkout", "-q", "main")
	gittest.Commit(t, dir, "c")
	gittest.Git(t, dir, "checkout", "-q", "-b", "side")
	gittest.Commit(t, dir, "s")
	gittest.Git(t, dir, "checkout", "-q", "feat")
	gittest.Git(t, dir, "merge", "-q", "--no-ff", "-m", "m", "side")
	want("main", "m(merge) b", true)
	_, h := history(t, r, "main")
	if c := h.Commits[0]; c.ID != revParse(t, dir, "HEAD") || c.Short != strings.TrimSpace(gittest.Git(t, dir, "rev-parse", "--short", "HEAD")) ||
		c.Author != "t" || c.Time.IsZero() {
		t.Errorf("the merge is %+v", c)
	}

	gittest.Git(t, dir, "checkout", "-q", "--orphan", "other")
	gittest.Commit(t, dir, "o")
	want("main", "o", false)
	gittest.Git(t, dir, "checkout", "-q", "--detach", "feat")
	want("side", "m(merge) b", true)
}

func TestHistoryIsCut(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	who := "committer " + strings.TrimSpace(gittest.Git(t, dir, "var", "GIT_COMMITTER_IDENT")) + "\n"
	var in strings.Builder
	for i := range maxCommits + 5 {
		in.WriteString("commit refs/heads/long\n" + who + "data 1\nx\n")
		if i == 0 {
			in.WriteString("from refs/heads/main^0\n")
		}
	}
	gittest.GitInput(t, dir, in.String(), "fast-import", "--quiet")
	gittest.Git(t, dir, "checkout", "-q", "long")
	if _, h := history(t, r, "main"); len(h.Commits) != maxCommits || !h.More || !h.Since {
		t.Errorf("%d commits since main, more %v", len(h.Commits), h.More)
	}
	if _, h := history(t, r, ""); len(h.Commits) != lastCommits || !h.More || h.Since {
		t.Errorf("%d commits, more %v", len(h.Commits), h.More)
	}
}

func TestHistoryOddMessages(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	r := open(t, dir)
	if got, h := history(t, r, "main"); got != "" || h.Since {
		t.Errorf("before the first commit History = %q", got)
	}
	gittest.Git(t, dir, "config", "log.showSignature", "true")
	gittest.Commit(t, dir, "x")
	raw := gittest.Git(t, dir, "cat-file", "commit", "HEAD")
	for message, subject := range map[string]string{
		"\x1b[2J\x1f\x1e\ttab\n": "\x1b[2J\x1f\x1e\ttab",
		"":                       "",
		"one\ntwo\n\nthree\n":    "one two",
	} {
		id := strings.TrimSpace(gittest.GitInput(t, dir, strings.TrimSuffix(raw, "x\n")+message, "hash-object", "-w", "-t", "commit", "--stdin"))
		gittest.Git(t, dir, "update-ref", "refs/heads/main", id)
		if got, h := history(t, r, ""); got != subject || len(h.Commits) != 1 {
			t.Errorf("the subject of %q is %q, of %d commits", message, got, len(h.Commits))
		}
	}
}

func TestFindCommit(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Git(t, dir, "tag", "-a", "-m", "one", "v1.0", "main")
	main := revParse(t, dir, "main")
	for _, rev := range []string{"main", "HEAD~1", "@^", main, main[:8], "v1.0"} {
		if c, err := r.FindCommit(t.Context(), rev); c.ID != main || c.Subject != "a" || err != nil {
			t.Errorf("FindCommit(%q) = %+v, %v", rev, c, err)
		}
	}
	for _, rev := range []string{"", "nope", "HEAD~9", "HEAD:a.txt", "--all", "main..feat"} {
		if c, err := r.FindCommit(t.Context(), rev); err == nil {
			t.Errorf("FindCommit(%q) = %+v, want an error", rev, c)
		}
	}
}
