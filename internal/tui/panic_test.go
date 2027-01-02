package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/highlight"
)

const panicEnv = "REXIEW_TEST_PANIC"

// panics is a reader that panics once there is a file called now in dir.
type panics struct {
	*reader
	dir string
}

func (p panics) Next(context.Context) (changes.Update, error) {
	for {
		if _, err := os.Stat(filepath.Join(p.dir, "now")); err == nil {
			panic("no luck")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// itself runs one test of this binary once more, in a terminal of its own.
type itself struct {
	t   *testing.T
	cmd *exec.Cmd
	pty *os.File
	out bytes.Buffer
}

// runItself is not for a parallel test, and Setenv sees to that. Until the new
// process runs its program it has the open files of this one, and so keeps the
// lock of a file that another test closes meanwhile. A test in a bubble would
// wait for that lock by a fake clock, and be past its limit in no time.
func runItself(t *testing.T, test string, rows uint16, env, value string) *itself {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the terminal of this test is one of Unix; the tests of the app have one")
	}
	t.Setenv(env, value)
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(stop)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+test+"$")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 100, Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return &itself{t: t, cmd: cmd, pty: f}
}

// until reads until all of parts are written from now on, in any order.
func (i *itself) until(parts ...string) {
	i.t.Helper()
	b := make([]byte, 4096)
	from := i.out.Len()
	missing := func(s string) bool { return !bytes.Contains(i.out.Bytes()[from:], []byte(s)) }
	for slices.ContainsFunc(parts, missing) {
		n, err := i.pty.Read(b)
		i.out.Write(b[:n])
		if err != nil {
			i.t.Fatalf("not all of %q: %v\n%q", parts, err, i.out.String())
		}
	}
}

// ends reads to the end, and gives all that was written.
func (i *itself) ends() string {
	i.t.Helper()
	_, _ = io.Copy(&i.out, i.pty) // it ends with an error on Linux
	if err := i.cmd.Wait(); err != nil {
		i.t.Fatalf("%v:\n%q", err, i.out.String())
	}
	return i.out.String()
}

// TestPanic runs this test once more in a terminal of its own, where the
// program panics: the terminal is given back, and Run returns.
func TestPanic(t *testing.T) {
	// Not parallel: the process it starts would keep locks from the tests that go
	// by a fake clock, as runItself tells.
	if path := os.Getenv(panicEnv); path != "" {
		log, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = log.Close() }()
		r := panics{&reader{}, filepath.Dir(path)}
		err = Run(t.Context(), Options{Settings: config.Default(), Config: newConf(t, config.Default(), nil), Changes: r, Refs: newRefs(), PRs: newHub(func() time.Duration { return 0 }), Releases: newShelf(t, t.TempDir(), func() time.Duration { return 0 }), Files: preparer{}, Store: &store{}, Comments: comment.Open(t.TempDir(), "/shop"), Sent: comment.OpenSent(t.TempDir(), "/shop", time.Now), Worktree: &tree{},
			Log: slog.New(slog.NewTextHandler(log, nil)), Out: os.Stdout, Env: os.Environ()})
		if err == nil || errors.Is(err, context.Canceled) {
			t.Fatalf("Run returned %v", err)
		}
		_, _ = io.WriteString(os.Stdout, "RETURNED")
		return
	}
	path := filepath.Join(t.TempDir(), "log")
	i := runItself(t, "TestPanic", 20, panicEnv, path)
	// The screen is there, and the terminal was asked for all that is to be
	// taken back. The colors are asked for apart from the screen.
	i.until("rexiew", askScheme)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "now"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := i.ends()
	if !strings.Contains(s, "RETURNED") {
		t.Errorf("Run did not return: %q", s)
	}
	log, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if l := string(log); !strings.Contains(l, "msg=panic what=string") || !strings.Contains(l, "panics.Next") || strings.Contains(l, "no luck") {
		t.Errorf("the log is %q", l)
	}
	for _, mode := range []string{"1049", "1002", "2031"} {
		on, off := strings.LastIndex(s, "\x1b[?"+mode+"h"), strings.LastIndex(s, "\x1b[?"+mode+"l")
		if on < 0 || off < on {
			t.Errorf("mode %s is set at %d and reset at %d", mode, on, off)
		}
	}
}

const draftEnv = "REXIEW_TEST_DRAFT"

// panicsLater gives one file, and panics once there is a file called now in
// dir.
type panicsLater struct {
	*reader
	dir   string
	given *bool
}

func (p panicsLater) Next(context.Context) (changes.Update, error) {
	if !*p.given {
		*p.given = true
		return changes.Update{State: &changes.State{Files: shop()[:1]}, Scope: changes.Uncommitted{}, Changed: true}, nil
	}
	for {
		if _, err := os.Stat(filepath.Join(p.dir, "now")); err == nil {
			panic("no luck")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestPanicKeepsDraft runs this test once more in a terminal of its own, where
// the program panics while a comment is written.
func TestPanicKeepsDraft(t *testing.T) {
	// Not parallel: the process it starts would keep locks from the tests that go
	// by a fake clock, as runItself tells.
	log := slog.New(slog.DiscardHandler)
	if dir := os.Getenv(draftEnv); dir != "" {
		err := Run(t.Context(), Options{Settings: config.Default(), Config: newConf(t, config.Default(), nil), Changes: panicsLater{&reader{}, dir, new(bool)}, Refs: newRefs(), PRs: newHub(func() time.Duration { return 0 }), Releases: newShelf(t, t.TempDir(), func() time.Duration { return 0 }),
			Files: changes.NewPreparer(highlight.New(), log), Store: &store{}, Comments: comment.Open(dir, "/shop"), Sent: comment.OpenSent(dir, "/shop", time.Now), Worktree: &tree{},
			Log: log, Out: os.Stdout, Env: os.Environ()})
		if err == nil || !strings.Contains(err.Error(), "a bug in rexiew") {
			t.Fatalf("Run returned %v", err)
		}
		return
	}
	dir := t.TempDir()
	i := runItself(t, "TestPanicKeepsDraft", 30, draftEnv, dir)
	i.until("README.md")
	_, _ = io.WriteString(i.pty, "c")
	i.until("newline")
	_, _ = io.WriteString(i.pty, "\x1b[200~unfinished\x1b[201~") // pasted, so drawn in one go
	i.until("unfinished")
	if err := os.WriteFile(filepath.Join(dir, "now"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	i.ends()
	r, err := comment.Open(dir, "/shop").Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	set := comment.NewSet(time.Now)
	set.Take(r)
	if got := texts(set); len(got) != 1 || got[0] != "unfinished" {
		t.Errorf("after the panic the comments are %q", got)
	}
}
