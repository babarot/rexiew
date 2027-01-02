//go:build unix

package run

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/xdg"
)

func editing(dir, script string) Cmd {
	return Cmd{Name: "sh", Args: []string{"-c", script}, Dir: dir, What: "the editor",
		Env: xdg.Env{"PATH=/usr/bin:/bin", "TMPDIR=" + dir}}
}

func TestInTerminal(t *testing.T) {
	t.Parallel()
	p := InTerminal(t.Context(), editing(t.TempDir(), "cat; echo bad >&2; exit 3"))
	var out, er bytes.Buffer
	p.SetStdin(strings.NewReader("typed"))
	p.SetStdout(&out)
	p.SetStderr(&er)
	err := p.Run()
	if code, ok := ExitCode(err); out.String() != "typed" || er.String() != "bad\n" || code != 3 || !ok {
		t.Errorf("wrote %q and %q, and ended with %v", out.String(), er.String(), err)
	}
}

// An editor is told that its terminal is gone, by which it keeps what is
// unsaved.
func TestInTerminalHangsUp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx, end := context.WithCancel(t.Context())
	p := InTerminal(ctx, editing(dir, "trap 'echo kept > kept; exit 1' HUP; : > ready; while :; do sleep 0.05; done"))
	go func() {
		for t.Context().Err() == nil {
			if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		end()
	}()
	if err := p.Run(); !errors.Is(err, context.Canceled) {
		t.Errorf("it ended with %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "kept")); err != nil {
		t.Error("it was not told to end")
	}
}

func TestStart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := Start(t.Context(), editing(dir, "echo no such app >&2; exit 1"), time.Minute); err == nil || err.Error() != "the editor: no such app" {
		t.Errorf("one that fails at once gives %v", err)
	}
	if err := Start(t.Context(), editing(dir, "exit 0"), time.Minute); err != nil {
		t.Errorf("one that ends well gives %v", err)
	}
	if err := Start(t.Context(), Cmd{Name: "no-such-program", Env: xdg.Env{"PATH=/bin"}}, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Errorf("one that is not there gives %v", err)
	}
	// One that goes on is not waited for, and not ended with the context.
	ctx, end := context.WithCancel(t.Context())
	begun := time.Now()
	if err := Start(ctx, editing(dir, "echo a >&2; sleep 0.3; echo b >&2; : > done"), 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	end()
	if d := time.Since(begun); d > 250*time.Millisecond {
		t.Logf("it was waited for %s", d) // the machine can be busy
	}
	for until := time.Now().Add(patience); time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "done")); err == nil {
			return
		}
	}
	t.Error("it did not go on")
}
