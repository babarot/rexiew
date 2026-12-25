package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/babarot/rexiew/internal/gittest"
)

// commentFiles are the files that hold comments in a home.
func commentFiles(t *testing.T, home string) []string {
	t.Helper()
	return slices.DeleteFunc(allCommentFiles(t, home), func(f string) bool { return strings.Contains(f, ".sent.json") })
}

// sentFiles are the files with the comments that were sent.
func sentFiles(t *testing.T, home string) []string {
	t.Helper()
	return slices.DeleteFunc(allCommentFiles(t, home), func(f string) bool { return !strings.Contains(f, ".sent.json") })
}

func allCommentFiles(t *testing.T, home string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(home, ".local", "state", "rexiew", "comments", "*.json*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// TestComments goes all the way: a comment is written, is there the next time,
// follows its line, becomes stale and is deleted.
func TestComments(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	p := startAt(t, dir, home, "--debug")
	p.wants("good morning")
	p.types("jjc")
	p.wants("greeting.go:3", "enter save")
	p.types("which morning?")
	p.wants("which morning?")
	p.types("\r")
	p.wants("comment added")
	p.types("q")
	p.ends()
	if s := p.log(); strings.Contains(s, "which") || strings.Contains(s, "morning") {
		t.Errorf("the comment is in the log:\n%s", s)
	}

	p = startAt(t, dir, home)
	p.wants("1 unsent comment is back", "which morning?", "greeting.go:3")
	gittest.Write(t, dir, "greeting.go", "package main\n\n// a word\nconst word = \"good morning\"\n")
	p.wants("1 comment followed its code", "greeting.go:4")
	gittest.Write(t, dir, "greeting.go", "package main\n\n// a word\nconst word = \"good night\"\n")
	p.wants("1 comment is stale", "· stale")
	p.types("nd")
	p.wants("again to delete")
	p.types("d")
	p.wants("comment deleted")
	p.types("q")
	p.ends()
	if found := commentFiles(t, home); len(found) != 0 {
		t.Errorf("after the last comment there are still %q", found)
	}

	p = startAt(t, dir, home)
	p.wants("good night")
	p.until("no comments", func() bool { // it says something else until they are read
		p.types("y")
		time.Sleep(50 * time.Millisecond)
		return strings.Contains(p.screen(), "no comments yet")
	})
	p.types("q")
	p.ends()
}

// TestCommentsOfTwo has two rexiew on one worktree, each with a comment. Both
// show and keep both.
func TestCommentsOfTwo(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	a, b := startAt(t, dir, home), startAt(t, dir, home)
	a.wants("good morning")
	b.wants("good morning")
	a.types("cof the first\r")
	b.types("jjcof the second\r")
	a.wants("of the first", "of the second", "● 2 unsent comments")
	b.wants("of the first", "of the second", "● 2 unsent comments")
	a.types("q")
	b.types("q")
	a.ends()
	b.ends()

	p := startAt(t, dir, home)
	p.wants("2 unsent comments are back", "of the first", "of the second")
	p.types("QQ")
	p.ends()
	if found := commentFiles(t, home); len(found) != 0 {
		t.Errorf("after all were dropped there are still %q", found)
	}
}

// TestDraftKept has a comment that is being written be there the next time,
// however the program ended.
func TestDraftKept(t *testing.T) {
	t.Parallel()
	send := func(s syscall.Signal) func(*program) {
		return func(p *program) {
			if err := p.cmd.Process.Signal(s); err != nil {
				p.t.Fatal(err)
			}
		}
	}
	for name, end := range map[string]func(*program){
		"ctrl+c":    func(p *program) { p.types("\x03") },
		"terminate": send(syscall.SIGTERM),
		"hangup":    send(syscall.SIGHUP),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, home := repository(t), t.TempDir()
			p := startAt(t, dir, home)
			p.wants("good morning")
			p.types("cnot finished")
			p.wants("not finished", "enter save")
			end(p)
			p.ends()
			p = startAt(t, dir, home)
			p.wants("1 unsent comment is back", "not finished")
			p.types("q")
			p.ends()
		})
	}
}

// spoiled is a home whose file of comments has s in it.
func spoiled(t *testing.T, dir, s string) (home, path string) {
	t.Helper()
	home = t.TempDir()
	p := startAt(t, dir, home)
	p.wants("good morning")
	p.types("cx\r")
	p.wants("comment added")
	p.types("q")
	p.ends()
	found := commentFiles(t, home)
	if len(found) != 1 {
		t.Fatalf("the comments are in %q", found)
	}
	if err := os.WriteFile(found[0], []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return home, found[0]
}

func TestBrokenComments(t *testing.T) {
	t.Parallel()
	dir := repository(t)
	home, path := spoiled(t, dir, "{ broken")
	p := startAt(t, dir, home)
	p.wants("the comments could not be read: kept as ", "good morning")
	p.types("cy\r")
	p.wants("comment added")
	p.types("q")
	p.ends()
	found := commentFiles(t, home)
	if len(found) != 2 || found[0] != path || !strings.Contains(found[1], ".bad") {
		t.Fatalf("the files are %q", found)
	}
	if b, err := os.ReadFile(found[1]); err != nil || string(b) != "{ broken" {
		t.Errorf("set aside is %q, %v", b, err)
	}
}

func TestNewerComments(t *testing.T) {
	t.Parallel()
	const newer = `{"format": 99}`
	dir := repository(t)
	home, path := spoiled(t, dir, newer)
	p := startAt(t, dir, home)
	p.wants("a newer rexiew keeps the comments here", "good morning")
	p.types("cy\r")
	p.wants("● 1 unsent comment")
	p.types("q")
	if err := p.wait(); err == nil {
		t.Error("the comment was lost, and rexiew says nothing")
	}
	p.wantsWritten("comments could not be saved")
	if b, err := os.ReadFile(path); err != nil || string(b) != newer {
		t.Errorf("the file is %q, %v", b, err)
	}
}

// TestDraftKeptWithoutTerminal has the draft be saved when the end is asked for
// while nobody reads the terminal, and before anybody does.
func TestDraftKeptWithoutTerminal(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	p := startAt(t, dir, home)
	p.wants("good morning")
	p.types("cnot finished")
	p.wants("not finished", "enter save")

	p.mu.Lock() // what it writes stays in the terminal from here on
	read := sync.OnceFunc(p.mu.Unlock)
	defer read()
	for n := range 60 {
		if err := pty.Setsize(p.pty, &pty.Winsize{Cols: uint16(120 + n%2*50), Rows: uint16(30 + n%3*10)}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	kept := func() bool {
		for _, f := range commentFiles(t, home) {
			if b, err := os.ReadFile(f); err == nil && strings.Contains(string(b), "not finished") {
				return true
			}
		}
		return false
	}
	for until := time.Now().Add(patience); !kept(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("the draft is not in the file")
		}
	}
	ended := make(chan error, 1)
	go func() { ended <- p.wait() }()
	select {
	case err := <-ended:
		t.Fatalf("it was not stuck, so this shows nothing: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	read()
	if err := <-ended; err != nil {
		t.Error(err)
	}
	p = startAt(t, dir, home)
	p.wants("1 unsent comment is back", "not finished")
	p.types("q")
	p.ends()
}
