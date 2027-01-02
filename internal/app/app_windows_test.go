package app

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/replace"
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
	p.draftKept("not finished")
	p.pty.closes()
	_ = p.wait()

	for range 2 {
		p = startAt(t, dir, home)
		p.wants("2 unsent comments are back", "the first", "not finished")
		p.types("q")
		p.ends()
	}
}

// draftKept waits until s is in the file of what is being written, which is a moment
// after it is on the screen.
func (p *program) draftKept(s string) {
	p.t.Helper()
	p.until(s+" is kept", func() bool {
		files, _ := filepath.Glob(filepath.Join(p.home, ".local", "state", "rexiew", "comments", "*"))
		return slices.ContainsFunc(files, func(f string) bool {
			b, err := replace.ReadFile(f)
			return err == nil && bytes.Contains(b, []byte(s))
		})
	})
}

// TestKilled is TestPaneClosed for a rexiew that is killed alone.
func TestKilled(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	p := startAt(t, dir, home)
	p.wants("good morning")
	p.types("cnot finished")
	p.wants("not finished", "enter save")
	p.draftKept("not finished")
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
	var paste struct {
		Event struct{ Payload struct{ Text string } }
	}
	if err := json.Unmarshal([]byte(s.read("paste.1")), &paste); err != nil {
		t.Fatal(err)
	}
	review := paste.Event.Payload.Text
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
