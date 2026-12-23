package app

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	vt "charm.land/cvt"
	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"

	"github.com/babarot/rexiew/internal/gittest"
)

// patience is how long the program gets for a thing before it counts as stuck.
// A machine that runs many tests at once can be slow, and after a slow
// read of the changes rexiew rests for up to half a minute before the next.
const patience = time.Minute

// binary is rexiew, built once for all tests.
var binary string

func TestMain(m *testing.M) {
	if code, ok := asRelease(); ok {
		os.Exit(code)
	}
	os.Exit(testMain(m))
}

func testMain(m *testing.M) int {
	dir, err := os.MkdirTemp("", "rexiew-test-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	binary = filepath.Join(dir, "rexiew")
	if out, err := exec.Command("go", "build", "-o", binary, "../..").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "go build: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// repository has one file, which was never committed.
func repository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "greeting.go", "package main\n\nconst word = \"good morning\"\n")
	return dir
}

// program is rexiew, running in a terminal of its own.
type program struct {
	t      *testing.T
	cmd    *exec.Cmd
	pty    *os.File
	before *term.State // of the terminal
	home   string
	tmp    string // of this run alone

	mu  sync.Mutex
	emu *vt.Emulator
	out bytes.Buffer // all it wrote
}

// startProgram runs rexiew in dir. prepare can put files in its home first.
func startProgram(t *testing.T, dir string, prepare func(home string), args ...string) *program {
	t.Helper()
	home := t.TempDir()
	if prepare != nil {
		prepare(home)
	}
	return startAt(t, dir, home, args...)
}

// startAt is startProgram with a home that another run had, or has.
func startAt(t *testing.T, dir, home string, args ...string) *program {
	t.Helper()
	return startWith(t, nil, dir, home, args...)
}

// startWith is startAt with more in the environment. What the tests themselves
// have of a terminal never gets there: it can be a real one, with real agents.
func startWith(t *testing.T, env []string, dir, home string, args ...string) *program {
	t.Helper()
	p := &program{t: t, home: home, tmp: t.TempDir(), emu: vt.NewEmulator(120, 30)}
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	p.pty = master
	if err := pty.Setsize(master, &pty.Winsize{Cols: 120, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	if p.before, err = term.GetState(slave.Fd()); err != nil {
		t.Fatal(err)
	}
	program := binary
	if slices.ContainsFunc(env, func(s string) bool { return strings.HasPrefix(s, releaseEnv+"=") }) {
		if program, err = os.Executable(); err != nil {
			t.Fatal(err)
		}
	}
	p.cmd = exec.Command(program, args...)
	p.cmd.Dir = dir
	p.cmd.Env = []string{"PATH=" + gittest.Env(t).Get("PATH"), "HOME=" + p.home, "TMPDIR=" + p.tmp,
		"TERM=xterm-256color", "LANG=C.UTF-8", "GIT_CONFIG_NOSYSTEM=1"}
	p.cmd.Env = append(p.cmd.Env, noWayOut(t)...)
	p.cmd.Env = append(p.cmd.Env, env...) // the last of two counts
	p.cmd.Stdin, p.cmd.Stdout, p.cmd.Stderr = slave, slave, slave
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}

	var pipes sync.WaitGroup
	pipes.Go(func() { _, _ = io.Copy(master, p.emu) }) // what the terminal answers
	pipes.Go(func() {
		b := make([]byte, 32<<10)
		for {
			n, err := master.Read(b)
			p.mu.Lock()
			_, _ = p.emu.Write(b[:n])
			p.out.Write(b[:n])
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	})
	t.Cleanup(func() {
		if p.cmd.ProcessState == nil {
			_ = p.cmd.Process.Kill()
			_ = p.cmd.Wait()
		}
		// Held open until here, to look at how the terminal was left.
		_ = slave.Close()
		_ = master.Close()
		if in, ok := p.emu.InputPipe().(io.Closer); ok {
			_ = in.Close() // ends the copy of its answers
		}
		pipes.Wait()
	})
	return p
}

func (p *program) screen() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.emu.String()
}

func (p *program) written() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

// wants waits until all of these are on the screen.
func (p *program) wants(texts ...string) {
	p.t.Helper()
	until := time.Now().Add(patience)
	for _, s := range texts {
		for !strings.Contains(p.screen(), s) {
			if time.Now().After(until) {
				p.t.Fatalf("no %q on the screen:\n%s\nthe log:\n%s", s, p.screen(), p.log())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// wantsWritten waits until s was written, which can take a moment to arrive
// also after the program has ended.
func (p *program) wantsWritten(s string) {
	p.t.Helper()
	for until := time.Now().Add(patience); !strings.Contains(p.written(), s); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			p.t.Fatalf("%q was not written", s)
		}
	}
}

func (p *program) types(s string) {
	p.t.Helper()
	if _, err := io.WriteString(p.pty, s); err != nil {
		p.t.Fatal(err)
	}
}

// wait waits for the program to end by itself.
func (p *program) wait() error {
	p.t.Helper()
	stuck := time.AfterFunc(patience, func() { _ = p.cmd.Process.Kill() })
	defer stuck.Stop()
	return p.cmd.Wait()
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

// ends waits for the program to end well, and looks at what it left.
func (p *program) ends() {
	p.t.Helper()
	if err := p.wait(); err != nil {
		p.t.Fatalf("it ended with %v:\n%s", err, p.screen())
	}
	if files, err := os.ReadDir(p.tmp); err != nil || len(files) > 0 {
		p.t.Errorf("it left the files %v, %v", files, err)
	}
	// The last of what it wrote can take a moment to arrive.
	wrong := p.modesLeft()
	for until := time.Now().Add(5 * time.Second); len(wrong) > 0 && time.Now().Before(until); wrong = p.modesLeft() {
		time.Sleep(5 * time.Millisecond)
	}
	for _, s := range wrong {
		p.t.Error(s)
	}
	after, err := term.GetState(p.pty.Fd())
	if err != nil {
		p.t.Fatal(err)
	}
	if !reflect.DeepEqual(after, p.before) {
		p.t.Errorf("the terminal was %+v and is %+v", p.before, after)
	}
}

func (p *program) log() string {
	p.t.Helper()
	b, err := os.ReadFile(filepath.Join(p.home, ".local", "state", "rexiew", "logs", "rexiew.log"))
	if err != nil {
		p.t.Fatal(err)
	}
	return string(b)
}

// TestProgram starts rexiew in a repository, edits its files, and quits.
func TestProgram(t *testing.T) {
	t.Parallel()
	dir := repository(t)
	p := startProgram(t, dir, nil, "--debug", "--agent", "block:1")
	p.wants("greeting.go  +3 -0", `"good morning"`, "Changes (1)", "uncommitted", "q quit")
	if !strings.Contains(p.written(), "\x1b]7501;") {
		t.Error("Rex is not told how it is doing")
	}

	gittest.Write(t, dir, "greeting.go", "package main\n\nconst word = \"good evening\"\n")
	p.wants(`"good evening"`)
	gittest.Write(t, dir, "parting.go", "package main\n\nconst bye = \"see you\"\n")
	p.wants("Changes (2)", "A parting.go")
	p.types("f")
	p.wants("parting.go  +3 -0", `"see you"`)
	p.types("\x1b[<0;30;5M\x1b[<0;30;5m") // a press on the diff
	p.types("?")
	p.wants("esc close")
	p.types("q")
	p.wants("q quit")
	if err := pty.Setsize(p.pty, &pty.Winsize{Cols: 60, Rows: 20}); err != nil {
		t.Fatal(err)
	}
	p.wants("z files")
	p.types("q")
	p.ends()

	log := p.log()
	for _, s := range []string{`"msg":"start"`, `"agent":"block:1"`, `"msg":"end"`} {
		if !strings.Contains(log, s) {
			t.Errorf("no %s in the log:\n%s", s, log)
		}
	}
	for _, s := range []string{"good", "see you", "greeting", "parting", "const", dir} {
		if strings.Contains(log, s) {
			t.Errorf("%q is in the log:\n%s", s, log)
		}
	}
}

// TestProgramScopes goes from scope to scope in a repository, and finds the base
// that was chosen again the next time.
func TestProgramScopes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "start.go", "package main\n")
	gittest.Commit(t, dir, "start")
	gittest.Git(t, dir, "branch", "release")
	gittest.Git(t, dir, "switch", "-qc", "topic")
	gittest.Write(t, dir, "kept.go", "package main\n\nconst kept = \"in a commit\"\n")
	gittest.Commit(t, dir, "keep a word")
	gittest.Write(t, dir, "greeting.go", "package main\n\nconst word = \"good morning\"\n")
	refs := gittest.Git(t, dir, "for-each-ref")
	p := startProgram(t, dir, nil)
	p.wants("greeting.go  +3 -0", "Changes (1)")
	p.types("\x1b[Z")
	p.wants("branch vs ", "Changes (2)", "A kept.go")
	p.types("B")
	p.wants("base branch (3)", "release")
	p.types("rel")
	p.wants("base branch (1/3)")
	p.types("\r")
	p.wants("branch vs release", "Changes (2)")
	p.types("G")
	p.wants("keep a word", "commits on topic since release (1)")
	p.types("\r")
	p.wants("Changes (1)", "in a commit")
	p.types("q")
	p.ends()

	p = startProgram(t, dir, nil)
	p.wants("greeting.go  +3 -0")
	p.types("\x1b[Z")
	p.wants("branch vs release", "Changes (2)")
	p.types("q")
	p.ends()
	if got := gittest.Git(t, dir, "for-each-ref"); got != refs {
		t.Errorf("the refs were\n%sand are\n%s", refs, got)
	}
}

// TestProgramEnds ends it in every way there is from outside.
func TestProgramEnds(t *testing.T) {
	t.Parallel()
	send := func(s os.Signal) func(*program) {
		return func(p *program) {
			if err := p.cmd.Process.Signal(s); err != nil {
				p.t.Fatal(err)
			}
		}
	}
	for name, end := range map[string]func(*program){
		"ctrl+c":    func(p *program) { p.types("\x03") },
		"interrupt": send(os.Interrupt),
		"terminate": send(syscall.SIGTERM),
		"hangup":    send(syscall.SIGHUP),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := startProgram(t, repository(t), nil)
			p.wants("good morning")
			end(p)
			p.ends()
		})
	}
}

// TestProgramDoesNotStart has what is wrong printed where it can be read, and
// not on a screen that closes again.
func TestProgramDoesNotStart(t *testing.T) {
	t.Parallel()
	p := startProgram(t, t.TempDir(), nil)
	p.wants("rexiew: ")
	if err := p.wait(); err == nil {
		t.Error("it ended well outside of a repository")
	}
	if strings.Contains(p.written(), "\x1b") {
		t.Errorf("it opened the screen: %q", p.written())
	}
}

// TestProgramWithMistakes starts with what is right in the config file.
func TestProgramWithMistakes(t *testing.T) {
	t.Parallel()
	p := startProgram(t, repository(t), func(home string) {
		gittest.Write(t, home, ".config/rexiew/config.toml", "[diff]\nwrap = 1\n[file_list]\nposition = \"bottom\"\n")
	})
	p.wants("good morning", "● config: 1 error")
	if strings.Contains(p.screen(), "│ │") {
		t.Errorf("the list is not at the bottom:\n%s", p.screen())
	}
	p.types("q")
	p.ends()
}
