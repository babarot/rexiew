//go:build unix

package run

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/xdg"
)

var sh = xdg.Env{"PATH=/usr/bin:/bin"}

func script(s string) Cmd { return Cmd{Name: "sh", Args: []string{"-c", s}, Env: sh} }

func TestOutput(t *testing.T) {
	t.Parallel()
	c := script(`cat; echo "$A $PWD"`)
	c.Env = xdg.Env{"PATH=/usr/bin:/bin", "A=1", "A=2"}
	c.Stdin = strings.NewReader("in\n")
	c.Dir = "/usr"
	out, err := Output(t.Context(), c)
	if want := "in\n2 /usr\n"; string(out) != want || err != nil {
		t.Errorf("got %q, %v; want %q", out, err, want)
	}
}

// The environment of this process must not reach the program, not even when
// the one given is empty.
func TestOutputEnvIsOnlyTheOneGiven(t *testing.T) {
	t.Setenv("REXIEW_TEST_LEAK", "1")
	out, err := Output(t.Context(), Cmd{Name: "/usr/bin/env"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "REXIEW_TEST_LEAK") {
		t.Errorf("the program got the environment of this process: %q", out)
	}
}

func TestErrorIsOneLine(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, stderr, want string }{
		{"fatal after a warning", "warning: w\nfatal: bad thing\nhint: h\n", "work: bad thing"},
		{"fatal after an error", "error: e\nfatal: f\n", "work: f"},
		{"an error and a hint", "error: e\nhint: h\n", "work: e"},
		{"no mark", "\n one\ntwo \n\n", "work: two"},
		{"progress", "10%\r20%\rfatal: f\r\n", "work: f"},
		{"nothing", " \n", "work: exit status 3"},
		{"long", "fatal: " + strings.Repeat("é", 400) + "\n", "work: " + strings.Repeat("é", 150) + "…"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := script(`cat >&2; exit 3`)
			c.What = "work"
			c.Stdin = strings.NewReader(tt.stderr)
			_, err := Output(t.Context(), c)
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if got := Stderr(err); got != tt.stderr {
				t.Errorf("Stderr = %q, want all of %q", got, tt.stderr)
			}
			if code, ok := ExitCode(err); code != 3 || !ok {
				t.Errorf("ExitCode = %d, %v; want 3, true", code, ok)
			}
		})
	}
}

// What a program says last is why it ended, so a flood keeps its end.
func TestStderrIsLimited(t *testing.T) {
	t.Parallel()
	c := script(`cat >&2; echo "fatal: the end" >&2; exit 1`)
	c.Stdin = strings.NewReader(strings.Repeat("noise\n", 100_000))
	_, err := Output(t.Context(), c)
	if got := Stderr(err); len(got) > maxStderr+10 || !strings.HasPrefix(got, "[cut] ") {
		t.Errorf("Stderr has %d bytes and starts with %.10q, want at most %d and the mark of a cut", len(got), got, maxStderr)
	}
	if err == nil || err.Error() != "sh: the end" {
		t.Errorf("got %v, want the last line", err)
	}
}

func TestErrorTellsWhyItStopped(t *testing.T) {
	t.Parallel()
	errScope := errors.New("the scope changed")
	for _, tt := range []struct {
		name  string
		limit time.Duration
		ctx   func(context.Context) context.Context
		want  string
		is    []error
	}{
		{"its own limit", 100 * time.Millisecond, func(ctx context.Context) context.Context { return ctx },
			"work: timed out after 100ms", []error{context.DeadlineExceeded}},
		{"canceled", 0, func(ctx context.Context) context.Context {
			ctx, cancel := context.WithCancel(ctx)
			time.AfterFunc(50*time.Millisecond, cancel)
			return ctx
		}, "work: canceled", []error{context.Canceled}},
		{"canceled with a cause", 0, func(ctx context.Context) context.Context {
			ctx, cancel := context.WithCancelCause(ctx)
			time.AfterFunc(50*time.Millisecond, func() { cancel(errScope) })
			return ctx
		}, "work: stopped: the scope changed", []error{errScope, context.Canceled}},
		{"canceled before the start", 0, func(ctx context.Context) context.Context {
			ctx, cancel := context.WithCancelCause(ctx)
			cancel(errScope)
			return ctx
		}, "work: stopped: the scope changed", []error{errScope, context.Canceled}},
	} {
		c := script(`trap 'exit 1' TERM; while :; do sleep 0.01; done`)
		c.What, c.Timeout = "work", tt.limit
		for how, do := range map[string]func(context.Context) error{
			"Output": func(ctx context.Context) error { _, err := Output(ctx, c); return err },
			"Stream": func(ctx context.Context) error {
				return Stream(ctx, c, func(r io.Reader) error { _, err := io.ReadAll(r); return err })
			},
		} {
			t.Run(tt.name+"/"+how, func(t *testing.T) {
				t.Parallel()
				err := do(tt.ctx(t.Context()))
				if err == nil || err.Error() != tt.want {
					t.Errorf("got %v, want %q", err, tt.want)
				}
				for _, is := range tt.is {
					if !errors.Is(err, is) {
						t.Errorf("%v does not wrap %v", err, is)
					}
				}
				// The exit code 1 came from the stop and answers nothing.
				if code, ok := ExitCode(err); ok {
					t.Errorf("ExitCode = %d, true; want none after a stop", code)
				}
			})
		}
	}
}

// patience is how long a stop gets, which takes a second or two when the computer
// is not busy. What is to be stopped goes on for longer by itself.
const patience = 15 * time.Second

// A program gets the chance to clean up, and one that does not take it is
// killed.
func TestStop(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, onTerm string }{
		{"cleans up", `echo cleaned > done; exit 0`},
		{"does not stop", ``},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			c := script(`trap '` + tt.onTerm + `' TERM; echo ready; while :; do sleep 0.01; done`)
			c.Dir = dir
			start := time.Now()
			err := Stream(ctx, c, func(r io.Reader) error {
				br := bufio.NewReader(r)
				line, err := br.ReadString('\n')
				if err != nil || line != "ready\n" {
					t.Errorf("first line %q, %v", line, err)
				}
				start = time.Now()
				cancel()
				_, err = io.ReadAll(br)
				return err
			})
			if !errors.Is(err, context.Canceled) {
				t.Errorf("got %v, want a cancel", err)
			}
			if d := time.Since(start); d > patience {
				t.Errorf("took %v to stop", d)
			}
			if tt.onTerm != "" {
				if _, err := os.Stat(filepath.Join(dir, "done")); err != nil {
					t.Errorf("the program could not clean up: %v", err)
				}
			}
		})
	}
}

// TestOwnGroup has a stop end all that the program started, with what does not
// listen to it too, and nothing of it when the program ends by itself.
func TestOwnGroup(t *testing.T) {
	t.Parallel()
	gone := func(pid int) bool {
		for until := time.Now().Add(patience); time.Now().Before(until); {
			if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}
	for name, start := range map[string]string{
		"listens":  `sleep 30 & echo $!; wait`,
		"deaf":     `(trap '' TERM; while :; do sleep 0.1; done) & echo $!; wait`,
		"all deaf": `trap '' TERM; (while :; do sleep 0.1; done) & echo $!; while :; do sleep 0.1; done`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := script(start)
			c.OwnGroup = true
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			var pid int
			began := time.Now()
			err := Stream(ctx, c, func(r io.Reader) error {
				if _, err := fmt.Fscan(r, &pid); err != nil {
					return err
				}
				if group, err := syscall.Getpgid(pid); err != nil || group == syscall.Getpgrp() {
					t.Errorf("the group is %d, %v, which is that of the test", group, err)
				}
				began = time.Now()
				stop() // as the time limit does
				_, err := io.ReadAll(r)
				return err
			})
			if !errors.Is(err, context.Canceled) || time.Since(began) > patience {
				t.Errorf("got %v after %v", err, time.Since(began))
			}
			if pid == 0 || !gone(pid) {
				t.Errorf("%d is still there", pid)
				if pid != 0 {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		})
	}
	t.Run("by itself", func(t *testing.T) {
		t.Parallel()
		c := script(`sleep 30 >/dev/null 2>&1 & echo $!`)
		c.OwnGroup = true
		out, err := Output(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond) // a killed one is there for a moment
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Errorf("what it left was stopped: %v", err)
		}
	})
}

// A program can leave another behind that keeps its output open. That must
// neither hang the read nor turn a success into a failure.
func TestLeftBehind(t *testing.T) {
	t.Parallel()
	t.Run("Output", func(t *testing.T) {
		t.Parallel()
		out, err := Output(t.Context(), script(`sleep 20 & echo hi`))
		if string(out) != "hi\n" || err != nil {
			t.Errorf("got %q, %v; want hi", out, err)
		}
	})
	t.Run("Stream", func(t *testing.T) {
		t.Parallel()
		c := script(`sleep 20 & echo hi`)
		c.Timeout = 200 * time.Millisecond
		start := time.Now()
		err := Stream(t.Context(), c, func(r io.Reader) error { _, err := io.ReadAll(r); return err })
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > patience {
			t.Errorf("got %v after %v, want the time limit to end it", err, time.Since(start))
		}
	})
}

func TestStreamReadFails(t *testing.T) {
	t.Parallel()
	errBad := errors.New("bad output")
	fail := func(io.Reader) error { return errBad }
	for _, tt := range []struct{ name, script, want string }{
		{"the program is fine", `echo x`, "sh: bad output"},
		{"the program hangs", `while :; do sleep 0.01; done`, "sh: bad output"},
		{"the program failed too", `echo "fatal: no object" >&2; exit 128`, "sh: no object"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := Stream(t.Context(), script(tt.script), fail)
			if err == nil || err.Error() != tt.want || !errors.Is(err, errBad) {
				t.Errorf("got %v, want %q that wraps the error of the read", err, tt.want)
			}
		})
	}
}

func TestStreamExitCode(t *testing.T) {
	t.Parallel()
	err := Stream(t.Context(), script(`echo x; exit 1`), func(r io.Reader) error { _, err := io.ReadAll(r); return err })
	if code, ok := ExitCode(err); code != 1 || !ok {
		t.Errorf("ExitCode(%v) = %d, %v; want 1, true", err, code, ok)
	}
}

func TestExitCodeOfNoProgram(t *testing.T) {
	t.Parallel()
	_, killed := Output(t.Context(), script(`kill -9 $$`))
	_, missing := Output(t.Context(), Cmd{Name: "no-such-program", Env: sh})
	for _, err := range []error{nil, io.EOF, killed, missing} {
		if code, ok := ExitCode(err); ok {
			t.Errorf("ExitCode(%v) = %d, true; want none", err, code)
		}
	}
	if !errors.Is(missing, ErrNotFound) || missing.Error() != "no-such-program: no-such-program is not installed" {
		t.Errorf("got %v, want a not found error", missing)
	}
}

// The first program in PATH that can run is taken, and a name with a slash is
// not looked for.
func TestLookPath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for name, mode := range map[string]os.FileMode{
		"a/tool": 0o755, "b/tool": 0o755, "a/notes": 0o644, "b/notes": 0o755, "a/folder/x": 0o644,
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	env := xdg.Env{"PATH=" + root + "/missing:" + root + "/a:" + root + "/b"}

	for name, want := range map[string]string{
		"tool": "/a/tool", "notes": "/b/notes", root + "/b/tool": "/b/tool",
	} {
		if got, err := LookPath(env, name); got != root+want || err != nil {
			t.Errorf("LookPath(%q) = %q, %v; want %q", name, got, err, root+want)
		}
	}
	for _, name := range []string{"folder", "absent", "", root + "/a/notes", "a/tool", "./tool"} {
		if got, err := LookPath(env, name); !errors.Is(err, ErrNotFound) {
			t.Errorf("LookPath(%q) = %q, %v; want not found", name, got, err)
		}
	}
}

// Nor must a program that the program runs, as git runs filters.
func TestRelativePathEntryIsNotPassedOn(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		".:/usr/bin::/bin:bin": "/usr/bin:/bin",
		"/usr/bin":             "/usr/bin",
		".":                    os.DevNull,
	} {
		out, err := Output(t.Context(), Cmd{
			Name: "/bin/sh", Args: []string{"-c", `echo "$PATH"`}, Env: xdg.Env{"PATH=" + path},
		})
		if string(out) != want+"\n" || err != nil {
			t.Errorf("PATH=%q: the program has %q, %v; want %q", path, out, err, want)
		}
	}
}

// A program planted in the repository under review must not run because PATH
// has a relative entry.
func TestRelativePathEntryRunsNothing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\necho planted\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, path := range []string{".", "", "./", ":", "bin:."} {
		out, err := Output(t.Context(), Cmd{Name: "git", Dir: dir, Env: xdg.Env{"PATH=" + path}})
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("PATH=%q: got %q, %v; want not found", path, out, err)
		}
	}
}

// TestStartOutlives runs a process that starts a program for the user and then
// ends with all that is in its group, as when a terminal closes. The program goes
// on, and can still write.
func TestStartOutlives(t *testing.T) {
	t.Parallel()
	if os.Getenv("REXIEW_TEST_START") != "" { // the process that ends
		c := script(`n=0; while [ ! -e go ] && [ $n -lt 1000 ]; do sleep 0.02; n=$((n+1)); done; echo words >&2; echo words; touch over`)
		c.Dir = os.Getenv("REXIEW_TEST_START")
		if err := Start(t.Context(), c, 50*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		_ = syscall.Kill(0, syscall.SIGKILL)
		// The signal can take a moment. The test must not go on meanwhile: it
		// would start a program that nobody ends.
		select {}
	}
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := Cmd{Name: self, Args: []string{"-test.run=^TestStartOutlives$"}, Env: xdg.Env{"PATH=/usr/bin:/bin", "REXIEW_TEST_START=" + dir}, OwnGroup: true}
	if _, err := Output(t.Context(), c); err == nil || !strings.Contains(err.Error(), "killed") {
		t.Fatalf("the process did not end as it should: %v, %s", err, Stderr(err))
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "over")); err == nil {
			break
		}
		if time.Now().After(until) {
			t.Fatal("the program ended with the process that started it")
		}
	}
}
