package app

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

// inverse is the sequence for text in the color of the ground, alone or with
// colors.
var inverse = regexp.MustCompile(`\x1b\[([0-9]+;)?7[;m]`)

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

// TestProgramMouse chooses text and scrolls sideways, all with the mouse, as
// a terminal sends it.
func TestProgramMouse(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a.go", "package main\n\nfunc main() {\n\trun(1)\n}\n\n// "+strings.Repeat("0123456789", 20)+"\n")
	gittest.Write(t, dir, "b.md", "# Words\n\nRead the plan.\n")
	home := t.TempDir()
	gittest.Write(t, home, ".config/rexiew/config.toml", "[diff]\nwrap = false\n")
	p := startWith(t, nil, dir, home)

	p.wants("func main")
	x, y := p.find("func main")
	p.press(x, y)
	p.drag(x+5, y+1)
	p.until("text that looks chosen", func() bool { return inverse.MatchString(p.written()) })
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
	if !strings.Contains(p.screen(), "m source") {
		p.types("m")
	}
	p.wants("m source")
	p.wants("Read the plan")
	x, y = p.find("Read the plan")
	p.press(x, y)
	p.drag(x+3, y)
	p.release(x+3, y)
	p.wants("copied 4 chars")
	p.wantsCopied("Read")

	p.types("q")
	p.ends()
	for _, s := range []string{"Read", "func"} {
		if strings.Contains(p.log(), s) {
			t.Errorf("%q is in the log:\n%s", s, p.log())
		}
	}
}
