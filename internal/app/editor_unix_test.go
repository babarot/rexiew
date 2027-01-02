//go:build unix

package app

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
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

// TestConfigEdit runs the program in a terminal, with an editor that has it.
func TestConfigEdit(t *testing.T) {
	t.Parallel()
	bin, home := t.TempDir(), t.TempDir()
	path := filepath.Join(home, ".config", "rexiew", config.FileName)
	fakeEditor(t, bin, "vi", "echo EDITING; read x; echo ended > '"+bin+"/ended'")
	p := startWith(t, []string{"VISUAL=" + bin + "/vi -u"}, t.TempDir(), home, "config", "edit")
	p.wants("EDITING")
	p.types("\x03") // ctrl+c ends this editor, and what it had open stays as it was
	p.wantsWritten("rexiew: ")
	if code := exitCode(p.wait()); code != 1 {
		t.Errorf("it exits with %d", code)
	}
	if _, err := os.Stat(filepath.Join(bin, "ended")); err == nil {
		t.Error("the editor went on")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != config.NewFile {
		t.Errorf("the file is %q, %v", b, err)
	}

	args := fakeEditor(t, bin, "vi", "echo EDITING; read x; for f; do :; done; echo \"diff.wrap = $x\" >> \"$f\"")
	p = startWith(t, []string{"VISUAL=" + bin + "/vi -u"}, t.TempDir(), home, "config", "edit")
	p.wants("EDITING")
	p.types("maybe\r")
	// Not by the screen, where a long path is broken into lines.
	p.wantsWritten("config.toml:4:13: not TOML")
	p.wantsWritten("1 error, 0 warnings")
	if got, want := p.waitsForFile(args), "[-u][+1]["+path+"]"; got != want {
		t.Errorf("the editor got %s, want %s", got, want)
	}
	if code := exitCode(p.wait()); code != 1 {
		t.Errorf("it exits with %d", code)
	}
}

// exitCode is that of a program that ended with err.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		return e.ExitCode()
	}
	return -1
}

func TestConfigEditor(t *testing.T) {
	bin := t.TempDir()
	fakeEditor(t, bin, "mine", "")
	fakeEditor(t, bin, "code", "")
	fakeEditor(t, bin, "writes", "echo 'diff.view = 1' > \"$2\"")
	fakeEditor(t, bin, "fails", "exit 3")
	for _, tt := range []struct {
		name, file     string
		env            []string
		code           int
		stdout, stderr string
		ran            string
	}{
		{"none", "", nil, 1, "", "rexiew: no editor: set open.editor in config.toml, or $EDITOR\n", ""},
		{"the setting", "open.editor = 'mine {file}'\n", nil, 0, "config.toml has no mistakes\n", "", "mine"},
		{"the environment first", "open.editor = 'fails'\n", []string{"EDITOR=mine"}, 0, "config.toml has no mistakes\n", "", "mine"},
		{"one with a window", "", []string{"EDITOR=code"}, 0, "if code is still open, run rexiew config check after saving\n", "", "code"},
		{"a mistake", "", []string{"EDITOR=writes"}, 1, "config.toml:1:13: diff.view: must be text in quotes, not 1\n", "", "writes"},
		{"one that fails", "", []string{"EDITOR=fails"}, 1, "config.toml\n", "rexiew: fails: exit status 3\n", "fails"},
		{"one that is not there", "", []string{"EDITOR=gone"}, 1, "", "rexiew: gone is not installed\n", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, "rexiew", config.FileName)
			if tt.file != "" {
				if _, err := config.Init(path); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(tt.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			env := append([]string{"PATH=" + bin + ":/usr/bin:/bin", "XDG_CONFIG_HOME=" + home}, tt.env...)
			var stdout, stderr bytes.Buffer
			if code := Run([]string{"config", "edit"}, env, &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), tt.stdout)
			check(t, "stderr", stderr.String(), tt.stderr)
			if tt.ran == "" {
				if _, err := os.Lstat(path); err == nil && tt.file == "" {
					t.Error("a file was made with nothing to edit it")
				}
				return
			}
			// One with a window is not waited for, and may only just begin.
			if args, _ := inFile(filepath.Join(bin, tt.ran+".args")); !strings.Contains(args, path) {
				t.Errorf("the editor got %q", args)
			}
		})
	}
}

// TestProgramConfigWritten writes to the config file by hand while rexiew runs:
// keys, an editor, a mistake and its correction.
func TestProgramConfigWritten(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	args := fakeEditor(t, bin, "ed", "")
	p := startProgram(t, repository(t), nil)
	p.wants("good morning", ", settings")
	gittest.Write(t, p.home, configFile, "[keys]\nsettings = [\"X\"]\n[open]\neditor = \"window "+bin+"/ed\"\n[diff]\nwrap = 1\n")
	p.wants("● config: 1 error", "X settings")
	p.types("X")
	p.wants("config.toml has 1 error; this is not used:", "diff.wrap: must be true or false")
	p.types("\x1b")
	p.gone("diff.wrap")
	gittest.Write(t, p.home, configFile, "[open]\neditor = \""+bin+"/ed\"\n")
	p.gone("config: 1 error")
	p.wants(", settings")
	p.types("e")
	if got := p.waitsForFile(args); !strings.Contains(got, "[") {
		t.Errorf("the editor got %q", got)
	}
	p.wants("good morning", "Changes (1)")
	p.types("jq")
	p.ends()
}
