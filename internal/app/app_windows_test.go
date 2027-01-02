package app

import (
	"bytes"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

// TestPaneClosed closes the terminal while a comment is being written, which ends
// rexiew without a word to it. The comment is there the next time, once, and so is
// one that was added before.
func TestPaneClosed(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	p := startAt(t, dir, home)
	p.comments("the first")
	p.types("jjc")
	p.wants("greeting.go:3", "enter save")
	p.types("not finished")
	p.wants("not finished")
	p.pty.closes()
	_ = p.wait()

	for range 2 {
		p = startAt(t, dir, home)
		p.wants("2 unsent comments are back", "the first", "not finished")
		p.types("q")
		p.ends()
	}
}

// TestKilled is TestPaneClosed for a rexiew that is killed alone.
func TestKilled(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	p := startAt(t, dir, home)
	p.wants("good morning")
	p.types("cnot finished")
	p.wants("not finished", "enter save")
	if err := p.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = p.wait()
	p = startAt(t, dir, home)
	p.wants("1 unsent comment is back", "not finished")
	p.types("q")
	p.ends()
}

// TestNoEditor has the editor refused, as the command of it is for sh.
func TestNoEditor(t *testing.T) {
	t.Parallel()
	p := startWith(t, []string{"EDITOR=notepad"}, repository(t), t.TempDir())
	p.wants("good morning")
	p.types("e")
	p.wants("cannot open an editor on Windows yet")
	p.types("q")
	p.ends()

	var stdout, stderr bytes.Buffer
	env := append(gittest.Env(t), "EDITOR=notepad", "XDG_CONFIG_HOME="+t.TempDir(), "REXIEW_WINDOWS_PREVIEW=1")
	if code := Run([]string{"config", "edit"}, env, &stdout, &stderr); code != exitError {
		t.Errorf("exit code %d", code)
	}
	check(t, "stderr", stderr.String(), "config.toml")
}
