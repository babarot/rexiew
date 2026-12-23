package rex

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/text"
)

func executable(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestNew(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	own := executable(t, filepath.Join(dir, "own", "rex"))
	inPath := executable(t, filepath.Join(dir, "bin", "rex"))
	home := filepath.Join(dir, "home")
	app := executable(t, filepath.Join(home, "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"))
	path, block := "PATH="+filepath.Dir(inPath), "REX_BLOCK=b1"
	for _, tt := range []struct {
		name         string
		env          []string
		bin, session string
		err          error
	}{
		{"outside Rex", []string{path}, "", "", ErrNotInRex},
		{"empty variables", []string{path, "REX_BLOCK=", "REX_SESSION="}, "", "", ErrNotInRex},
		{"the rex of this Rex", []string{path, block, "REX_BIN_DIR=" + filepath.Dir(own), "HOME=" + home}, own, "b1", nil},
		{"a folder without rex", []string{path, block, "REX_BIN_DIR=" + dir}, inPath, "b1", nil},
		{"only a session", []string{path, "REX_SESSION=s1"}, inPath, "s1", nil},
		{"a block and a session", []string{path, "REX_SESSION=s1", block}, inPath, "b1", nil},
		{"the app", []string{"PATH=" + dir, block, "HOME=" + home}, app, "b1", nil},
		{"a relative PATH", []string{"PATH=.:bin", block, "REX_BIN_DIR=bin"}, "", "", ErrNoProgram},
	} {
		c, err := New(tt.env, slog.New(slog.DiscardHandler), nil)
		if !errors.Is(err, tt.err) || err == nil && (c.bin != tt.bin || c.session != tt.session) {
			t.Errorf("%s: got %+v, %v; want %q for %q, %v", tt.name, c, err, tt.bin, tt.session, tt.err)
		}
	}
}

func TestAgents(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.view(
		tab("w1", "Window w1", "b1:shell", "b2:reviewer", "b3:shell"),
		tab("w21234abcd", "Window 1234abcd", "b4:shell", "b5:", "b6:shell", "b7:shell", "b8:shell:"+away, "b9:shell", "b10:shell", "b11:shell", "b12:shell"),
	)
	f.agent("b1", "claude-code", "working", "/shop/sub/x")
	f.agent("b2", "pi", "blocked", "/none/x")
	f.write("program_status.b3", `{"records":[]}`) // a shell
	f.agent("b4", "codex", "dancing", "/broken/x")
	f.agent("b5", "rexiew", "idle", "/shop")
	f.agent("b6", "rexdiff", "idle", "/shop")
	f.agent("b7", "one-agent", "idle", "")
	f.agent("b8", "two-agent", "done", "/shop")
	// A program that ended and left its status: the shell is back.
	f.agent("b9", "claude-code", "idle", "/shop")
	f.write("process.b9", front("zsh", "/shop"))
	// Only subagents, and they are not asked about.
	f.write("program_status.b10", `{"records":[{"id":"x","state":"working","app":"sub","effective_app":"sub"}]}`)
	// b11 has closed since the view.
	f.agent("b12", "three-agent", "error", "")
	f.write("process.b12", `{"foreground":{"pid":7,"name":"three-agent"},
		"ancestors":[{"pid":3,"name":"zsh","cwd":"file:///shop/a%20b/sub"},{"pid":2,"name":"login"}],"child":{"pid":2,"name":"login"}}`)

	got, err := f.Agents(t.Context())
	want := strings.Join([]string{
		"b1 claude-code Window w1 working /shop/sub/x /shop",
		"b2 reviewer Window w1 blocked /none/x ",
		"b4 codex x idle /broken/x ?",
		"b7 one-agent  idle  ?",
		"b8 two-agent  done  ?", // a path of another machine is none here
		"b12 three-agent sub error /shop/a b/sub /shop/a b",
	}, "\n")
	if show(got) != want || err != nil {
		t.Errorf("got\n%s\n%v; want\n%s", show(got), err, want)
	}
	if !got[1].RootKnown || got[1].Label != l("reviewer") || got[1].App != l("pi") || got[0].Label != l("") {
		t.Errorf("got %+v", got[:2])
	}
	if n := f.calls("process.b3"); n != 0 {
		t.Error("a pane without an agent was asked for its processes")
	}
	for line := range strings.Lines(f.read("args")) {
		if !strings.Contains(line, "--autostart=false --session=self") {
			t.Errorf("rex was run with %q", line)
		}
	}
}

// Names are of programs and people, and must not move the cursor or hide a
// pane behind the name of another.
func TestHostileNames(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.view(tab("w1", "a\x1b[2Jb\nc", "b1:x\x1b]52;c;aGk=\x07\u202ey", "b2:\x1b\n"))
	f.write("view", strings.NewReplacer(`\x1b`, `\u001b`, `\a`, `\u0007`).Replace(f.read("view")))
	f.agent("b1", "pi", "idle", "/shop")
	f.agent("b2", "pi", "idle", "/shop")
	f.write("program_status.b2", `{"records":[{"state":"idle\u001b[2J","app":"p\u001b[1mi\n\u202e"}]}`)
	got, err := f.Agents(t.Context())
	want := "b1 x]52;c;aGk=y a[2Jb c idle /shop /shop\nb2 p[1mi a[2Jb c idle  ?"
	if show(got) != want || err != nil {
		t.Errorf("got\n%q, %v; want\n%q", show(got), err, want)
	}
}

// Whatever Rex answers, there is a list or an error and no panic.
func TestBrokenAnswers(t *testing.T) {
	t.Parallel()
	good := func(f *fake) {
		f.view(tab("w1", "t", "b1:x", "b2:y"))
		f.agent("b1", "pi", "idle", "/shop")
		f.agent("b2", "codex", "idle", "/shop")
	}
	const one, both = "b2 y t idle /shop /shop", "b1 x t idle /shop /shop\nb2 y t idle /shop /shop"
	for _, tt := range []struct {
		name, file, content string
		want, err           string // err is a part of it
	}{
		{"no JSON", "view", "hello", "", "session.view"},
		{"nothing", "view", "", "", "session.view"},
		{"null", "view", "null", "", "names no session"},
		{"another shape", "view", `{"windows":{}}`, "", "session.view"},
		{"no tabs", "view", `{"session_id":"s","windows":null}`, "", ""},
		{"empty parts", "view", `{"session_id":"s","windows":[{},{"layers":[{}, {"blocks":[{},null]}]}]}`, "", ""},
		{"no status", "program_status.b1", `{}`, one, ""},
		{"null records", "program_status.b1", `{"records":[null]}`, one, ""},
		{"a status that is no JSON", "program_status.b1", `{"records":[`, one, "a pane did not answer"},
		{"a status of another shape", "program_status.b1", `{"records":"idle"}`, one, "a pane did not answer"},
		{"no processes", "process.b1", `{}`, one, ""},
		{"a folder that is none", "process.b1", `{"foreground":{"pid":7,"name":"pi","cwd":"shop"}}`, "b1 x t idle  ?\n" + one, ""},
		{"a URL that is none", "process.b1", `{"foreground":{"pid":7,"name":"pi","cwd":"file://%zz"}}`, "b1 x t idle  ?\n" + one, ""},
		{"a flood", "fail.view", `yes`, "", "over 4 MB"},
		{"a failure", "fail.view", `echo "Error: bad day" >&2; exit 1`, "", "bad day"},
		{"nothing wrong", "x", "", both, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			good(f)
			f.write(tt.file, tt.content)
			got, err := f.Agents(t.Context())
			if show(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", show(got), tt.want)
			}
			if (err != nil) != (tt.err != "") || err != nil && !strings.Contains(err.Error(), tt.err) {
				t.Errorf("got the error %v, want %q", err, tt.err)
			}
		})
	}
}

func TestCallGivesUp(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	if f.limits.call != 10*time.Second {
		t.Errorf("a call may take %v", f.limits.call)
	}
	f.limits.call = 100 * time.Millisecond
	f.view(tab("w1", "t", "b1:x"))
	f.write("fail.view", "exec sleep 20")
	start := time.Now()
	if _, err := f.Agents(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("it took %v", d)
	}
	ctx, cancel := context.WithCancelCause(t.Context())
	why := errors.New("why")
	cancel(why)
	if _, err := f.Agents(ctx); !errors.Is(err, why) {
		t.Errorf("got %v, want the cause", err)
	}
}

func TestFocus(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	if err := f.Focus(t.Context(), Agent{Block: "b1"}); err != nil {
		t.Fatal(err)
	}
	if got := f.read("focus"); got != "{\"block_id\":\"b1\"}\n" {
		t.Errorf("rex was given %q", got)
	}
	f.write("fail.focus", noBlock)
	if err := f.Focus(t.Context(), Agent{Block: "b1"}); !errors.Is(err, ErrClosed) {
		t.Errorf("got %v, want ErrClosed", err)
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		a           Agent
		name, where string
	}{
		{Agent{App: l("pi"), Tab: l("cart"), Dir: "/shop"}, "pi", "cart"},
		{Agent{App: l("pi"), Label: l("reviewer"), Dir: "/wt/quiet-river"}, "reviewer", "quiet-river"},
		{Agent{App: l("pi"), Dir: "/wt/a\nb"}, "pi", `"a\nb"`},
		{Agent{App: l("pi")}, "pi", ""},
	} {
		if tt.a.Name() != l(tt.name) || tt.a.Where() != text.Clean(tt.where).Line() {
			t.Errorf("%+v is %q in %q; want %q in %q", tt.a, tt.a.Name(), tt.a.Where(), tt.name, tt.where)
		}
	}
}

// Rex has one exit code for all that is not there.
func TestNotFound(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, file, fail string
		want, err        string
	}{
		{"the view is no method", "fail.view", noMethod, "", "method not found"},
		{"the session is gone", "fail.view", noSession, "", "session target"},
		{"the status is no method", "fail.program_status.b1", noMethod, "", "method not found"},
		{"the processes are no method", "fail.process.b1", noMethod, "", "method not found"},
		{"the block is gone", "fail.program_status.b1", noBlock, "", ""},
	} {
		f := newFake(t)
		f.agent("b1", "pi", "idle", "/shop")
		f.write(tt.file, tt.fail)
		got, err := f.Agents(t.Context())
		if show(got) != tt.want || (err != nil) != (tt.err != "") || err != nil && !strings.Contains(err.Error(), tt.err) {
			t.Errorf("%s: got %q, %v; want %q", tt.name, show(got), err, tt.err)
		}
		if perr := f.Paste(t.Context(), pi, text.Clean("x")); errors.Is(perr, ErrClosed) != (err == nil) || perr == nil {
			t.Errorf("%s: Paste gives %v", tt.name, perr)
		}
	}
}

// Rex may not tell whose status it is. The agent is listed with its folder not
// known, which has it never chosen without the user, and not in a shell.
func TestAgentsWithoutOwner(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.view(tab("w1", "t", "b1:x", "b2:y", "b3:z"))
	f.ownerless("b1", "pi", "node")
	f.ownerless("b2", "codex", "-zsh")
	f.agent("b3", "pi", "idle", "/shop")
	got, err := f.Agents(t.Context())
	if want := "b1 x t idle  ?\nb3 z t idle /shop /shop"; show(got) != want || err != nil {
		t.Errorf("got\n%s, %v; want\n%s", show(got), err, want)
	}
}
