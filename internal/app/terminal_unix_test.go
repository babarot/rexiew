//go:build unix

package app

import (
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
)

// allowed is what rexiew needs in its environment to run at all.
var allowed []string

// homeName is the variable that is named when there is no home.
const homeName = "$HOME"

// notAFolder is why nothing can be made below a file.
const notAFolder = "not a directory"

// homeKey is that variable, and configIn where the settings are below it.
const (
	homeKey  = "HOME"
	configIn = ".config"
)

// homeEnv has rexiew keep its files in home and tmp.
func homeEnv(_ *testing.T, home, tmp string) []string {
	return []string{"HOME=" + home, "TMPDIR=" + tmp}
}

// terminal is the one that a program of a test runs in.
type terminal struct {
	*os.File
	slave  *os.File
	before *term.State
}

// startIn starts cmd in a new terminal.
func startIn(cmd *exec.Cmd, cols, rows int) (*terminal, error) {
	master, slave, err := pty.Open()
	if err != nil {
		return nil, err
	}
	t := &terminal{File: master, slave: slave}
	if err := t.resize(cols, rows); err != nil {
		return nil, err
	}
	if t.before, err = term.GetState(slave.Fd()); err != nil {
		return nil, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	return t, cmd.Start()
}

func (t *terminal) resize(cols, rows int) error {
	return pty.Setsize(t.File, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}) //nolint:gosec // small
}

// left tells how a program left the terminal, when that is not how it was.
func (t *terminal) left(p *program) []string {
	wrong := p.modesLeft()
	after, err := term.GetState(t.Fd())
	if err != nil {
		p.t.Fatal(err)
	}
	if !reflect.DeepEqual(after, t.before) {
		wrong = append(wrong, "the terminal is in another state")
	}
	return wrong
}

// close ends the reading of it too. Until then it is held open, to look at how it
// was left.
func (t *terminal) close() { _, _ = t.slave.Close(), t.Close() }

func signals(s syscall.Signal) func(*program) {
	return func(p *program) {
		p.t.Helper()
		if err := p.cmd.Process.Signal(s); err != nil {
			p.t.Fatal(err)
		}
	}
}

// terminates asks the program to end.
func (p *program) terminates() { p.t.Helper(); signals(syscall.SIGTERM)(p) }

// fromOutside are the ways to end a program from outside after which it tidies up.
var fromOutside = map[string]func(*program){
	"interrupt": signals(syscall.SIGINT),
	"terminate": signals(syscall.SIGTERM),
	"hangup":    signals(syscall.SIGHUP),
}

// hangUpAll is what a terminal that closes sends to all of its programs.
func hangUpAll(p *program) {
	if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGHUP); err != nil { // the group of this rexiew
		p.t.Fatal(err)
	}
}

// link has the program at path be found by the name in dir.
func link(t *testing.T, path, dir, name string) {
	t.Helper()
	if err := os.Symlink(path, dir+"/"+name); err != nil {
		t.Fatal(err)
	}
}

var modes = regexp.MustCompile(`\x1b\[\?([0-9;]+)([hl])`)

// modesLeft tells which modes of the terminal are not as they were before.
func (p *program) modesLeft() []string {
	on := map[string]bool{}
	for _, m := range modes.FindAllStringSubmatch(p.written(), -1) {
		for mode := range strings.SplitSeq(m[1], ";") {
			on[mode] = m[2] == "h"
		}
	}
	const cursor, wrap, altScreen, mouse, focus, scheme = "25", "7", "1049", "1002", "1004", "2031"
	var wrong []string
	for mode, is := range on {
		if is != (mode == cursor || mode == wrap) { // the two a shell has on
			wrong = append(wrong, fmt.Sprintf("mode %s was left %v", mode, is))
		}
	}
	for _, mode := range []string{cursor, altScreen, mouse, focus, scheme} {
		if _, ok := on[mode]; !ok {
			wrong = append(wrong, fmt.Sprintf("mode %s was never set", mode))
		}
	}
	return wrong
}
