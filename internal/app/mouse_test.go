package app

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
)

// inverse is the sequence for text in the color of the ground, alone or after
// colors. No color of rexiew has the number 7.
var inverse = regexp.MustCompile(`\x1b\[([0-9;]+;)?7m`)

// wheel is a step of the wheel, by the number a terminal has for it.
func (p *program) wheel(button, x, y int) {
	p.t.Helper()
	p.types(fmt.Sprintf("\x1b[<%d;%d;%dM", button, x+1, y+1))
}

// wantsCopied waits until s was put on the clipboard.
func (p *program) wantsCopied(s string) {
	p.t.Helper()
	p.wantsWritten("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(s)))
}

// TestProgramMouse chooses text, scrolls sideways and opens a link, all with the
// mouse, as a terminal sends it.
func TestProgramMouse(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a.go", "package main\n\nfunc main() {\n\trun(1)\n}\n\n// "+strings.Repeat("0123456789", 20)+"\n")
	gittest.Write(t, dir, "b.md", "# Words\n\nRead [the plan](https://example.com/plan) before\nthe [other](https://example.com@evil.example/).\n")
	data := t.TempDir()
	path := programs(t, map[string]string{"look": fmt.Sprintf("echo \"$*\" >> '%s/opened'\n", data)})
	home := t.TempDir()
	gittest.Write(t, home, ".config/rexiew/config.toml", "[open]\nurl = \"look '{url}'\"\n[diff]\nwrap = false\n")
	p := startWith(t, []string{"PATH=" + path}, dir, home)

	p.wants("func main")
	x, y := p.find("func main")
	before := len(p.written())
	p.press(x, y)
	p.drag(x+5, y+1)
	p.until("text that looks chosen", func() bool { return inverse.MatchString(p.written()[before:]) })
	p.drag(x+9, y+1)
	p.release(x+9, y+1)
	p.wants("copied 21 chars")
	p.wantsCopied("func main() {\n\trun(1)")

	p.wants("// 0123")
	p.wheel(67, x, y) // to the right
	p.wants(" 56789")
	p.wheel(65+4, x, y) // down, with shift
	p.wants(" 34567")

	p.types("f")
	p.wants("b.md  +")
	p.wants("m rendered")
	p.types("m")
	p.wants("m source", "Read the plan")
	x, y = p.find("Read the plan")
	p.press(x, y)
	p.drag(x+3, y)
	p.release(x+3, y)
	p.wants("copied 4 chars")
	p.wantsCopied("Read")

	opened := filepath.Join(data, "opened")
	click := func(s string) {
		t.Helper()
		p.wants(s)
		x, y := p.find(s)
		p.press(x, y)
		p.release(x, y)
	}
	click("other")
	p.wants("this link is not opened")
	click("the plan")
	p.wants("click again to open https://example.com/plan")
	if _, err := os.Stat(opened); err == nil {
		t.Error("one click opens a link")
	}
	p.until("the link in the browser", func() bool {
		time.Sleep(700 * time.Millisecond) // sooner it is a double click
		if b, err := os.ReadFile(opened); err == nil {
			return strings.HasPrefix(string(b), "https://example.com/plan\n")
		}
		click("the plan")
		return false
	})
	p.types("q")
	p.ends()
	for _, s := range []string{"example.com", "Read", "func"} {
		if strings.Contains(p.log(), s) {
			t.Errorf("%q is in the log:\n%s", s, p.log())
		}
	}
}
