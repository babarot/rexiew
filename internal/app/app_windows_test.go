package app

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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
	p.types("jjjc")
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
	env := append(gittest.Env(t), "EDITOR=notepad", "XDG_CONFIG_HOME="+t.TempDir(), previewEnv+"=1")
	if code := Run([]string{"config", "edit"}, env, &stdout, &stderr); code != exitError {
		t.Errorf("exit code %d", code)
	}
	check(t, "stderr", stderr.String(), "config.toml")
}

// TestReplyByFile has the agent reply as the review tells it to, and the open
// rexiew show what it said.
func TestReplyByFile(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	s := newSession(t, 1)
	s.agent("b1", dir)
	p := s.start(dir, home)
	p.comments("which morning")
	p.types("s")
	p.wants("sent 1 comment to claude")
	p.noneUnsent()
	review := s.read("paste.1")
	id := regexp.MustCompile(`Reply ID: ([A-Z2-7]{8}\.1)`).FindStringSubmatch(review)
	if id == nil || !strings.Contains(review, "rexiew reply --file <path> <reply ID>") || strings.Contains(review, "<<") {
		t.Fatalf("the review does not tell how to reply:\n%s", review)
	}
	gittest.Write(t, home, "the reply & 朝.md", "`word` is %PATH%, of the 朝\r\n")
	cmd := exec.Command(binary, "reply", "--file", filepath.Join(home, "the reply & 朝.md"), id[1])
	cmd.Dir = dir
	cmd.Env = append(slices.Clone(p.cmd.Env), "REX_BLOCK=b1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	p.wants("replied  which morning")
	p.types("Cjjl")
	p.wants("`word` is %PATH%, of the 朝")
	p.types("qq")
	p.ends()
}
