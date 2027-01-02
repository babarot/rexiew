package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/xdg"
)

// replying is a worktree with a comment on a.go that was sent to block b1.
type replying struct {
	dir, state string
	env        xdg.Env
	ref        string
}

func newReplying(t *testing.T) replying {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := replying{dir: dir, state: t.TempDir()}
	gittest.Init(t, dir)
	gittest.Write(t, dir, "sub/b.go", "package sub\n")
	r.env = append(gittest.Env(t), "XDG_STATE_HOME="+r.state, "REX_BLOCK=b1")

	v := comment.View{Scope: comment.Files}
	f := comment.File{Path: "a.go", New: comment.Text("package a\n\nfunc a() {}\n")}
	set := comment.NewSet(time.Now)
	page := set.Page(v, f, diff.Compare("", f.New.Text).Rows)
	set.Save(page.Start(2, 2, nil), "why?")
	const send = "K7QM2XRABCDEFGHIJKLMNOPQRS"
	sent := comment.NewSet(time.Now)
	for _, c := range comment.Records(set.List(nil), comment.Sent{Send: send, At: time.Now(), To: "claude", Block: "b1"}) {
		sent.Add(c)
	}
	c, _ := sent.Unsaved()
	if _, err := r.store().Save(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	r.ref = comment.Ref(send, 1)
	return r
}

func (r replying) store() *comment.Store {
	return comment.OpenSent(filepath.Join(r.state, "rexiew"), r.dir, time.Now)
}

// said are the replies in the file.
func (r replying) said(t *testing.T) string {
	t.Helper()
	got, err := r.store().Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	set := comment.NewSet(time.Now)
	set.Take(got)
	var out []string
	for _, i := range set.List(nil) {
		for _, a := range i.Sent.Replies {
			out = append(out, a.Text)
		}
	}
	return strings.Join(out, "|")
}

func TestReply(t *testing.T) {
	r := newReplying(t)
	elsewhere := t.TempDir()
	other := t.TempDir()
	gittest.Init(t, other)
	noBlock := append(gittest.Env(t), "XDG_STATE_HOME="+r.state)
	for _, tt := range []struct {
		name           string
		args           []string
		in             string
		dir            string
		env            xdg.Env
		code           int
		stdout, stderr string
		said           string // what is saved by it
	}{
		{name: "help", args: []string{"--help"}, stderr: "rexiew reply --file <path> <ID>"},
		{name: "no ID", in: "x", code: 2, stderr: "needs the ID"},
		{name: "a number alone", args: []string{"1"}, in: "x", code: 2, stderr: "K7QM2XRA.2"},
		{name: "the text as an argument", args: []string{r.ref, "SECRET"}, in: "x", code: 2, stderr: "only the ID"},
		{name: "an unknown flag", args: []string{"--nope", r.ref}, in: "x", code: 2, stderr: "-nope"},
		{name: "empty", args: []string{r.ref}, code: 2, stderr: "empty"},
		{name: "nothing to see", args: []string{r.ref}, in: " \n\x1b\n", code: 2, stderr: "empty"},
		{name: "too long", args: []string{r.ref}, in: strings.Repeat("x", comment.MaxReplyBytes+1), code: 2, stderr: "8192"},
		{name: "far too long", args: []string{r.ref}, in: strings.Repeat("\x1b", 1<<20), code: 2, stderr: "8192"},
		{name: "another comment", args: []string{"K7QM2XRA.2"}, in: "SECRET", code: 1, stderr: "in this conversation"},
		{name: "another pane", args: []string{r.ref}, in: "SECRET", env: append(noBlock, "REX_BLOCK=b2"), code: 1, stderr: "in this conversation"},
		{name: "no pane", args: []string{r.ref}, in: "SECRET", env: noBlock, code: 1, stderr: "REX_BLOCK"},
		{name: "no repository", args: []string{r.ref}, in: "SECRET", dir: elsewhere, code: 1, stderr: "Worktree:"},
		{name: "another repository", args: []string{r.ref}, in: "SECRET", dir: other, code: 1, stderr: "Worktree:"},
		{name: "no home", args: []string{r.ref}, in: "x", env: append(gittest.Env(t), "REX_BLOCK=b1"), code: 1, stderr: homeName},
		{name: "saved", args: []string{r.ref}, in: "\n  Yes: `x` costs $1.\r\n\n\x1b[31mred\x1b[0m \u202e\xff\n\n", stdout: "saved the reply to " + r.ref + ", which is on a.go:3\n", said: "  Yes: `x` costs $1.\n\n[31mred[0m \ufffd"},
		{name: "in a folder", args: []string{r.ref}, in: "done", dir: filepath.Join(r.dir, "sub"), stdout: "saved", said: "done"},
		{name: "as long as can be", args: []string{r.ref}, in: strings.Repeat("y", comment.MaxReplyBytes) + "\n", stdout: "saved", said: strings.Repeat("y", comment.MaxReplyBytes)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.dir == "" {
				tt.dir = r.dir
			}
			if tt.env == nil {
				tt.env = r.env
			}
			want := r.said(t)
			if tt.said != "" {
				want = strings.TrimPrefix(want+"|"+tt.said, "|")
			}
			var stdout, stderr bytes.Buffer
			if code := runReply(tt.args, tt.env, tt.dir, strings.NewReader(tt.in), &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), tt.stdout)
			check(t, "stderr", stderr.String(), tt.stderr)
			if tt.code != 0 {
				check(t, "stderr", stderr.String(), "nothing was saved")
			}
			if strings.Contains(stderr.String(), "SECRET") {
				t.Error("it tells the reply")
			}
			if got := r.said(t); got != want {
				t.Errorf("the file has %q, want %q", got, want)
			}
		})
	}
	if files, err := filepath.Glob(filepath.Join(r.state, "rexiew", "*")); err != nil || len(files) != 1 {
		t.Errorf("it left %v, %v", files, err)
	}
}

// An agent that forgot the text has a pipe that never ends.
func TestReplyWithoutText(t *testing.T) {
	r := newReplying(t)
	in, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = w.Close(), in.Close() }()
	if s, err := readReply(in, 10*time.Millisecond); err == nil {
		t.Errorf("got %q", s)
	}
	if s, err := readReply(io.MultiReader(strings.NewReader("a"), strings.NewReader("b")), time.Minute); err != nil || s != "ab" {
		t.Errorf("got %q, %v", s, err)
	}
	if got := r.said(t); got != "" {
		t.Errorf("the file has %q", got)
	}
}

// The command is reached from the command line.
func TestReplyIsACommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"reply", "--help"}, allowed, &stdout, &stderr); code != 0 {
		t.Errorf("exit code %d", code)
	}
	check(t, "stderr", stderr.String(), "rexiew reply --file <path> <ID>")
}

func TestReplyFile(t *testing.T) {
	r := newReplying(t)
	tmp := t.TempDir()
	put := func(name, content string) string {
		gittest.Write(t, tmp, name, content)
		return filepath.Join(tmp, name)
	}
	gittest.Write(t, r.dir, "here.md", "from here\n")
	for _, tt := range []struct {
		name   string
		args   []string
		stderr string
		said   string
	}{
		{"before the ID", []string{"--file", put("a 日本.md", "\ufeffはい: `x` & %PATH%\r\nb\r\n"), r.ref}, "", "はい: `x` & %PATH%\nb"},
		{"after the ID", []string{r.ref, "--file", put("b", "after")}, "", "after"},
		{"in the folder", []string{"--file=here.md", r.ref}, "", "from here"},
		{"not there", []string{"--file", "none", r.ref}, "cannot be read", ""},
		{"a folder", []string{"--file", tmp, r.ref}, "not a regular file", ""},
		{"UTF-16", []string{"--file", put("c", "\xff\xfeS\x00E\x00"), r.ref}, "Write it again as UTF-8", ""},
		{"Shift_JIS", []string{"--file", put("d", "\x82\xcd\x82\xa2"), r.ref}, "Write it again as UTF-8", ""},
		{"empty", []string{"--file", put("e", ""), r.ref}, "empty", ""},
		{"too long", []string{"--file", put("f", strings.Repeat("x", comment.MaxReplyBytes+1)), r.ref}, "8192", ""},
		{"far too long", []string{"--file", put("g", strings.Repeat("x", 1<<20)), r.ref}, "8192", ""},
		{"no ID", []string{"--file", put("h", "x")}, "needs the ID", ""},
		{"more than the ID", []string{r.ref, "--file", put("i", "x"), "SECRET"}, "only the ID", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want, code := r.said(t), 2
			if tt.said != "" {
				want, code = strings.TrimPrefix(want+"|"+tt.said, "|"), 0
			}
			var stdout, stderr bytes.Buffer
			if got := runReply(tt.args, r.env, r.dir, strings.NewReader("not this"), &stdout, &stderr); got != code {
				t.Errorf("exit code %d, want %d: %s", got, code, stderr.String())
			}
			check(t, "stderr", stderr.String(), tt.stderr)
			if got := r.said(t); got != want {
				t.Errorf("said is %q, want %q", got, want)
			}
		})
	}
}
