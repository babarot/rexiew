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

// panics is a reader that panics once the screen is there.
type panics struct{ *reader }

func (panics) Next(context.Context) (changes.Update, error) {
	time.Sleep(200 * time.Millisecond)
	panic("no luck")
}

// TestPanic runs this test once more in a terminal of its own, where the
// program panics: the terminal is given back, and Run returns.
func TestPanic(t *testing.T) {
	if path := os.Getenv(panicEnv); path != "" {
		log, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = log.Close() }()
		r := panics{&reader{}}
		err = Run(t.Context(), Options{Settings: config.Default(), Config: newConf(t, config.Default(), nil), Changes: r, Refs: newRefs(), PRs: newHub(func() time.Duration { return 0 }), Releases: newShelf(t, t.TempDir(), func() time.Duration { return 0 }), Files: preparer{}, Store: &store{}, Comments: comment.Open(t.TempDir(), "/shop"), Worktree: &tree{},
			Log: slog.New(slog.NewTextHandler(log, nil)), Out: os.Stdout, Env: os.Environ()})
		if err == nil || errors.Is(err, context.Canceled) {
			t.Fatalf("Run returned %v", err)
		}
		_, _ = io.WriteString(os.Stdout, "RETURNED")
		return
	}
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPanic$")
	path := filepath.Join(t.TempDir(), "log")
	cmd.Env = append(os.Environ(), panicEnv+"="+path, "TERM=xterm-256color")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 100, Rows: 20})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out bytes.Buffer
	_, _ = io.Copy(&out, f) // it ends with an error on Linux
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v:\n%q", err, out.String())
	}
	s := out.String()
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
	log := slog.New(slog.DiscardHandler)
	if dir := os.Getenv(draftEnv); dir != "" {
		err := Run(t.Context(), Options{Settings: config.Default(), Config: newConf(t, config.Default(), nil), Changes: panicsLater{&reader{}, dir, new(bool)}, Refs: newRefs(), PRs: newHub(func() time.Duration { return 0 }), Releases: newShelf(t, t.TempDir(), func() time.Duration { return 0 }),
			Files: changes.NewPreparer(highlight.New(), log), Store: &store{}, Comments: comment.Open(dir, "/shop"), Worktree: &tree{},
			Log: log, Out: os.Stdout, Env: os.Environ()})
		if err == nil || !strings.Contains(err.Error(), "a bug in rexiew") {
			t.Fatalf("Run returned %v", err)
		}
		return
	}
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	dir := t.TempDir()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPanicKeepsDraft$")
	cmd.Env = append(os.Environ(), draftEnv+"="+dir, "TERM=xterm-256color")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out bytes.Buffer
	until := func(s string) {
		t.Helper()
		b := make([]byte, 4096)
		for from := out.Len(); !bytes.Contains(out.Bytes()[from:], []byte(s)); {
			n, err := f.Read(b)
			out.Write(b[:n])
			if err != nil {
				t.Fatalf("no %q: %v\n%q", s, err, out.String())
			}
		}
	}
	until("README.md")
	_, _ = io.WriteString(f, "c")
	until("newline")
	_, _ = io.WriteString(f, "\x1b[200~unfinished\x1b[201~") // pasted, so drawn in one go
	until("unfinished")
	if err := os.WriteFile(filepath.Join(dir, "now"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(&out, f) // it ends with an error on Linux
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v:\n%q", err, out.String())
	}
	r, err := comment.Open(dir, "/shop").Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	set := comment.NewSet(time.Now)
	set.Take(r)
	if got := texts(set); len(got) != 1 || got[0] != "unfinished" {
		t.Errorf("after the panic the comments are %q", got)
	}
}
