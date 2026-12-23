package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/babarot/rexiew/internal/gittest"
)

// The mouse, as a terminal tells of it. Columns and rows count from 0 here.
func (p *program) press(x, y int) { p.t.Helper(); p.types(fmt.Sprintf("\x1b[<0;%d;%dM", x+1, y+1)) }
func (p *program) drag(x, y int)  { p.t.Helper(); p.types(fmt.Sprintf("\x1b[<32;%d;%dM", x+1, y+1)) }
func (p *program) release(x, y int) {
	p.t.Helper()
	p.types(fmt.Sprintf("\x1b[<0;%d;%dm", x+1, y+1))
}

// find is where s is on the screen, once it is there.
func (p *program) find(s string) (x, y int) {
	p.t.Helper()
	p.until(s+" is on the screen", func() bool {
		for row, l := range strings.Split(p.still(), "\n") {
			if before, _, ok := strings.Cut(l, s); ok {
				x, y = len([]rune(before)), row
				return true
			}
		}
		return false
	})
	return x, y
}

// until waits for something to be so on the screen.
func (p *program) until(what string, is func() bool) {
	p.t.Helper()
	for until := time.Now().Add(patience); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			p.t.Fatalf("%s: that never came:\n%s", what, p.screen())
		}
	}
}

// still is the screen once nothing has changed on it for a while. Before that it
// can be half of one and half of the next.
func (p *program) still() string {
	p.t.Helper()
	was := p.screen()
	p.until("the screen is still", func() bool {
		time.Sleep(200 * time.Millisecond)
		now := p.screen()
		same := now == was
		was = now
		return same
	})
	return was
}

// kept is what is in the file of how the screen was left.
func (p *program) kept() map[string]int {
	b, err := os.ReadFile(filepath.Join(p.home, ".local", "state", "rexiew", "state.json"))
	if err != nil {
		return nil
	}
	out := map[string]int{}
	if err := json.Unmarshal(b, &out); err != nil {
		p.t.Errorf("%s: %v", b, err)
	}
	return out
}

func manyLines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "line %d.\n", i+1)
	}
	return b.String()
}

// TestProgramDragGap makes the list wider and higher with the mouse, and has it as
// large the next time. A comment that is being written stays.
func TestProgramDragGap(t *testing.T) {
	t.Parallel()
	dir := repository(t)
	p := startProgram(t, dir, nil)
	p.wants("good morning", "Changes (1)")
	p.types("c")
	p.wants("cancel")
	p.types("half a thought")
	p.wants("half a thought")
	x, y := p.find("⋮")
	at := func(want int) func() bool {
		return func() bool { x, _ := p.find("⋮"); return x == want }
	}
	p.press(x, y)
	for to := x - 1; to >= x-20; to-- {
		p.drag(to, y)
	}
	p.until("the gap goes with the mouse", at(x-20))
	if got := p.kept(); got != nil {
		t.Errorf("%v is kept before the release", got)
	}
	p.release(x-20, y)
	p.until("the width is kept", func() bool { return p.kept()["list_width"] == 119-(x-20) })
	p.drag(x, y) // the button is up
	p.types(" and more")
	p.wants("half a thought and more")
	if !at(x - 20)() {
		t.Errorf("the gap still goes with the mouse:\n%s", p.screen())
	}

	// This release never comes, and the next key does.
	p.press(x-20, y)
	p.drag(x-10, y)
	p.until("the gap goes back", at(x-10))
	p.types("!")
	p.until("the width is kept without a release", func() bool { return p.kept()["list_width"] == 119-(x-10) })
	p.drag(x-30, y)
	p.wants("half a thought and more!")
	p.types("\r")
	p.wants("comment added")
	if !at(x - 10)() {
		t.Errorf("the gap is still held:\n%s", p.screen())
	}

	p.types("p")
	p.until("the list is below", func() bool { x, _ := p.find("⋯"); return x == 59 })
	_, y = p.find("⋯")
	p.press(20, y)
	p.drag(20, y-4)
	p.release(20, y-4)
	p.until("the height is kept", func() bool { return p.kept()["list_height"] > 0 })
	high := p.kept()["list_height"]
	p.types("q")
	p.ends()

	p = startAt(t, dir, p.home)
	p.wants("half a thought and more!")
	p.until("the list is as wide as it was", at(x-10))
	p.types("p")
	p.until("the list is as high as it was", func() bool { _, row := p.find("⋯"); return row == 30-1-1-high })
	p.types("q")
	p.ends()
}

// TestProgramDragBar drags the scrollbars of the diff and of the keys from one end
// of a long file to the other.
func TestProgramDragBar(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "long.txt", manyLines(5_000))
	p := startProgram(t, dir, nil)
	p.wants("line 1.", "Changes (1)")
	x, y := p.find("█")
	p.press(x, y)
	p.drag(x-5, 29)
	p.wants("line 5000.")
	p.drag(x, 0)
	p.wants("line 1.")
	p.drag(x, 15)
	p.until("the middle", func() bool {
		s := p.screen()
		return !strings.Contains(s, "line 1.") && !strings.Contains(s, "line 5000.")
	})
	middle := p.still()
	p.types("\x1b[<35;10;3M") // it moves without a button: the release was lost
	p.drag(x, 0)
	p.types("?")
	p.wants("esc close")
	p.types("\x1b")
	p.until("the scrollbar is not held", func() bool { return p.screen() == middle })
	p.types("?")
	p.wants("esc close")
	x, y = p.find("▸ anywhere")
	p.press(x, y)
	p.release(x, y)
	p.wants("▾ anywhere", "█")
	x, y = p.find("█")
	top, _, _ := strings.Cut(p.still(), "esc close")
	p.press(x, y)
	p.drag(x, 29)
	p.until("the keys scroll", func() bool { now, _, _ := strings.Cut(p.screen(), "esc close"); return now != top })
	p.drag(x, y)
	p.until("the keys are back", func() bool { now, _, _ := strings.Cut(p.screen(), "esc close"); return now == top })
	p.release(x, y)
	p.types("q")
	p.wants("q quit")
	p.types("q")
	p.ends()
}

// TestProgramFinger taps beside what is small on the screen of a phone.
func TestProgramFinger(t *testing.T) {
	t.Parallel()
	dir := repository(t)
	gittest.Write(t, dir, "parting.go", "package main\n\nconst bye = \"see you\"\n")
	p := startProgram(t, dir, nil)
	p.wants("Changes (2)")
	if err := pty.Setsize(p.pty, &pty.Winsize{Cols: 50, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	p.wants("‹  greeting.go  ›")
	tap := func(x, y int) { p.press(x, y); p.release(x, y) }
	x, y := p.find("greeting.go  ›")
	tap(x+len("greeting.go  ")+3, y) // 3 cells right of it
	p.wants("‹  parting.go  ›", "see you")
	tap(1, y)
	p.wants("‹  greeting.go  ›", "good morning")
	x, y = p.find("greeting.go  ›")
	tap(x-1, y) // the blank at the name is of the name
	p.wants("files (2)")
	x, y = p.find("esc close")
	tap(x+len("esc close")+1, y)
	p.until("the list closes", func() bool { return !strings.Contains(p.screen(), "files (2)") })
	x, y = p.find("‹ 1 Changes ›")
	tap(x+len([]rune("‹ 1 Changes ›"))+2, y)
	p.wants("‹ 2 Files ›")
	p.types("q")
	p.ends()
}
