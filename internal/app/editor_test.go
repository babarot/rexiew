package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/gittest"
)

// odd is the name of a file that would run something, were it taken for more
// than a name.
const odd = "-c \"$(touch ran)`touch ran`;touch ran; '+!touch ran\n.go"

// fakeEditor records its arguments, a line for each, and then does what script
// says.
func fakeEditor(t *testing.T, dir, name, script string) (args string) {
	t.Helper()
	args = filepath.Join(dir, name+".args")
	body := "#!/bin/sh\nfor a; do printf '[%s]' \"$a\"; done > '" + args + ".new'\nmv '" + args + ".new' '" + args + "'\n" + script + "\n"
	gittest.Program(t, filepath.Join(dir, name), body)
	return args
}

// waitsForFile waits until there is something in a file.
func (p *program) waitsForFile(path string) string {
	p.t.Helper()
	s, ok := inFile(path)
	if !ok {
		p.t.Fatalf("there is no %s; the screen is\n%s", path, p.screen())
	}
	return s
}

// inFile is what is in a file once there is something, or false when that never
// comes.
func inFile(path string) (string, bool) {
	for until := time.Now().Add(patience); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
			return string(b), true
		}
	}
	return "", false
}

// oddRepository has a change on the third line of a file with an odd name, and
// settings of its own that name an editor.
func oddRepository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, odd, "package main\n\nconst word = 1\n")
	gittest.Commit(t, dir, "start")
	gittest.Write(t, dir, odd, "package main\n\nconst word = \"good morning\"\n")
	gittest.Git(t, dir, "config", "core.editor", "touch ran; true")
	return dir
}

func nothingRan(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
		t.Error("the repository under review ran something")
	}
}

// TestEditorHasTheTerminal gives the terminal to an editor and takes it back,
// with the screen as it was.
func TestEditorHasTheTerminal(t *testing.T) {
	t.Parallel()
	dir, bin := oddRepository(t), t.TempDir()
	args := fakeEditor(t, bin, "vi", "echo EDITING; stty -a | grep -q ' icanon' && echo COOKED; pwd; env | grep OSC7577; echo READY; read x; echo \"GOT $x\"; read x")
	p := startWith(t, []string{"EDITOR=" + bin + "/vi", "OSC7577_TOKEN=secret"}, dir, t.TempDir(), "--debug")
	p.wants("good morning")
	p.types("e")
	p.wants("EDITING", "COOKED", "READY")
	if strings.Contains(p.screen(), "secret") {
		t.Error("the editor has the token of rexiew")
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := p.waitsForFile(args), "[+3]["+filepath.Join(real, odd)+"]"; got != want {
		t.Errorf("the editor got %q, want %q", got, want)
	}
	p.types("q j\r")
	p.wants("GOT q j")
	p.types("\r")
	p.wants("opened ", ":3", "good morning", "Changes (1)")
	p.types("j?")
	p.wants("esc close")
	p.types("qq")
	p.ends()
	nothingRan(t, dir)
	if l := p.log(); strings.Contains(l, "touch") || strings.Contains(l, "morning") {
		t.Errorf("the name or the text is in the log:\n%s", l)
	}
}

// TestInterruptIsForTheEditor has ctrl+c in an editor that leaves the terminal
// as it is end the editor alone.
func TestInterruptIsForTheEditor(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	fakeEditor(t, bin, "ed", "echo EDITING; exec sleep 60")
	p := startWith(t, []string{"VISUAL=" + bin + "/ed", "EDITOR=false"}, repository(t), t.TempDir())
	p.wants("good morning")
	p.types("e")
	p.wants("EDITING")
	p.types("\x03")
	p.wants("editor: ", "good morning")
	p.types("q")
	p.ends()
}

// TestEndWithTheEditor ends rexiew from outside while an editor has the
// terminal. The editor is told, and nothing is left running.
func TestEndWithTheEditor(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	fakeEditor(t, bin, "vi", "trap 'echo saved > "+bin+"/kept; exit' HUP; echo EDITING; n=0; while [ $n -lt 1200 ]; do sleep 0.05; n=$((n+1)); done")
	p := startWith(t, []string{"EDITOR=" + bin + "/vi"}, repository(t), t.TempDir())
	p.wants("good morning")
	p.types("e")
	p.wants("EDITING")
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	p.ends()
	if p.waitsForFile(filepath.Join(bin, "kept")) != "saved\n" {
		t.Error("the editor was not told to end")
	}
}

// TestEditorBeside opens a terminal's editor in a pane of Rex, and one with a
// window without any.
func TestEditorBeside(t *testing.T) {
	t.Parallel()
	dir := oddRepository(t)
	s := newSession(t, 1)
	vi, code := fakeEditor(t, s.dir, "vi", ""), fakeEditor(t, s.dir, "code", "")
	gittest.Write(t, dir, "vi", "#!/bin/sh\ntouch ran\n")
	if err := os.Chmod(filepath.Join(dir, "vi"), 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := startWith(t, append(s.env(), "EDITOR=vi"), dir, home)
	p.wants("good morning")
	p.types("e")
	if got, want := p.waitsForFile(vi), "[+3]["+filepath.Join(real, odd)+"]"; got != want {
		t.Errorf("the editor got %q, want %q", got, want)
	}
	p.wants("opened ")
	if got := s.read("split"); !strings.HasPrefix(got, "split\n--split=right\n--cwd="+real+"\n--block=self\n") {
		t.Errorf("rex was run with %q", got)
	}
	// Without room for a pane it is in this one.
	s.write("nosplit", "x")
	if err := os.Remove(vi); err != nil {
		t.Fatal(err)
	}
	p.types("je")
	p.waitsForFile(vi)
	// What is typed before rexiew learns that the editor ended was meant for the
	// editor, and is dropped. It asks for the colors of the terminal then.
	for until := time.Now().Add(patience); strings.Count(p.written(), "\x1b[?2031h") < 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("the screen did not come back:\n%s", p.screen())
		}
	}
	p.types("q")
	p.ends()

	// A script that another shell reads gets the name from the environment.
	gittest.Write(t, home, ".config/rexiew/config.toml", "[open]\neditor = '''sh -c 'vi \"$REXIEW_FILE\" \"$REXIEW_LINE\"' '''\n")
	if err := os.Remove(vi); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.dir, "nosplit")); err != nil {
		t.Fatal(err)
	}
	p = startWith(t, s.env(), dir, home)
	p.wants("good morning")
	p.types("e")
	if got, want := p.waitsForFile(vi), "["+filepath.Join(real, odd)+"][3]"; got != want {
		t.Errorf("the editor got %q, want %q", got, want)
	}
	p.wants("opened ")
	p.types("q")
	p.ends()

	gittest.Write(t, home, ".config/rexiew/config.toml", "[open]\neditor = \"code -g {file}:{line}\"\n")
	if err := os.Remove(filepath.Join(s.dir, "split")); err != nil {
		t.Fatal(err)
	}
	p = startWith(t, append(s.env(), "EDITOR=vi"), dir, home)
	p.wants("good morning")
	p.types("e")
	if got, want := p.waitsForFile(code), "[-g]["+filepath.Join(real, odd)+":3]"; got != want {
		t.Errorf("the editor got %q, want %q", got, want)
	}
	p.wants("opened ")
	if s.read("split") != "" {
		t.Error("an editor with a window got a pane")
	}
	p.types("q")
	p.ends()
	nothingRan(t, dir)
}

// TestNoEditor tells what is wrong, and never takes the editor that the
// repository names.
func TestNoEditor(t *testing.T) {
	t.Parallel()
	dir := oddRepository(t)
	for want, env := range map[string]string{
		"editor: no editor: set open.editor": "EDITOR=",
		"editor: nowhere is not installed":   "EDITOR=nowhere -x",
		"editor: ./vi is not installed":      "EDITOR=./vi",
	} {
		p := startWith(t, []string{env}, dir, t.TempDir())
		p.wants("good morning")
		p.types("e")
		p.wants(want)
		p.types("q")
		p.ends()
	}
	nothingRan(t, dir)
}

// TestFileGone tells that the file is not there any more.
func TestFileGone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "greeting.go", "package main\n")
	gittest.Commit(t, dir, "start")
	if err := os.Remove(filepath.Join(dir, "greeting.go")); err != nil {
		t.Fatal(err)
	}
	p := startWith(t, []string{"EDITOR=true"}, dir, t.TempDir())
	p.wants("package main")
	p.types("e")
	p.wants("greeting.go is gone")
	p.types("q")
	p.ends()
}

// TestProgramSearch searches the files of a real repository.
func TestProgramSearch(t *testing.T) {
	t.Parallel()
	dir := repository(t)
	gittest.Write(t, dir, ".gitignore", "secret.go\n")
	gittest.Write(t, dir, "secret.go", "// morning in a file that is ignored\n")
	gittest.Write(t, dir, "parting.go", "package main\n\n// Later in the morning.\nconst bye = 1\n")
	p := startProgram(t, dir, nil, "--debug")
	p.wants("Changes (3)")
	p.types("/part")
	p.wants("files 1 ", "Later in the")
	p.types("\t\x15morning")
	p.wants("code 2", "greeting.go  1", "parting.go  1")
	p.types("\x1b[B\r")
	p.wants("parting.go  +4 -0", "tab ")
	p.types("\x06")
	p.wants("find  morning", "1/1")
	p.types("\x1b")
	p.gone("find  morning") // a key right behind the escape would be one with alt
	p.types(":1\r")
	p.types("q")
	p.ends()
	if l := p.log(); strings.Contains(l, "morning") || strings.Contains(l, "part") {
		t.Errorf("the words are in the log:\n%s", l)
	}
}

// TestEditorOfTheConfig opens the config file from the settings: in the terminal
// of rexiew in Rex too, with the mistakes and the keys of it there afterwards.
func TestEditorOfTheConfig(t *testing.T) {
	t.Parallel()
	s, home := newSession(t, 1), t.TempDir()
	path := filepath.Join(home, ".config", "rexiew", "config.toml")
	args := fakeEditor(t, s.dir, "vi", "echo EDITING; read x; printf '[keys]\\nsedn = [\"x\"]\\nsettings = [\"X\"]\\n' > \"$2\"")
	p := startWith(t, append(s.env(), "EDITOR=vi"), repository(t), home)
	p.wants("good morning")
	p.types(",e")
	p.wants("EDITING")
	if got, want := p.waitsForFile(args), "[+1]["+path+"]"; got != want {
		t.Errorf("the editor got %q, want %q", got, want)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != config.NewFile {
		t.Errorf("the file is %q, %v", b, err)
	}
	p.types("\r")
	p.wants("keys.sedn: not an action")
	if s.read("split") != "" {
		t.Error("the editor got a pane")
	}
	if err := os.Remove(args); err != nil {
		t.Fatal(err)
	}
	p.types("e")
	if got, want := p.waitsForFile(args), "[+2]["+path+"]"; got != want {
		t.Errorf("the editor got %q, want %q", got, want)
	}
	p.wants("EDITING")
	p.types("\r")
	p.wants("good morning", "keys.sedn")
	p.types("\x1b")
	p.wants("X settings")
	p.types("q")
	p.ends()
}
