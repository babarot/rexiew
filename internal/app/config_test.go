package app

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/config"
)

func TestConfigCheck(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	for _, name := range []string{"rexiew", "other/rexiew"} {
		if err := os.MkdirAll(at(name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, s := range map[string]string{
		"rexiew/config.toml":       "[diff]\nwrap = 1\n",
		"other/rexiew/config.toml": "diff.view = \"split\"\n",
		"good.toml":                "[diff]\nwrap = false\n",
		"bad.toml":                 "[diff]\n\tview = \"both\" # \u202e\n",
		"warn.toml":                "[keys.diff]\ncomment = [\"j\"]\n",
	} {
		if err := os.WriteFile(at(name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{"XDG_CONFIG_HOME=" + dir}
	for _, tt := range []struct {
		name           string
		args, env      []string
		code           int
		stdout, stderr string
	}{
		{"the user's file", []string{"check"}, env, 1, at("rexiew/config.toml") + ":2:8: diff.wrap: must be true or false, not 1\n  |\n2 | wrap = 1\n  |        ^\n\n1 error, 0 warnings\n", ""},
		{"no file", []string{"check"}, []string{"HOME=" + at("home")}, 0, at("home/.config/rexiew/config.toml") + " is not there, so the defaults are used\n", ""},
		{"no home", []string{"check"}, nil, 1, "", "rexiew: $HOME is not set to an absolute path\n"},
		{"a path needs no home", []string{"check", at("good.toml")}, nil, 0, at("good.toml") + " has no mistakes\n", ""},
		{"a path that is not there", []string{"check", at("gone.toml")}, env, 1, "", "rexiew: " + at("gone.toml") + " is not there\n"},
		{"a warning", []string{"check", at("warn.toml")}, nil, 0, "2:12: warning: keys.down: ", ""},
		{"not a file", []string{"check", dir}, nil, 1, dir + ": cannot be read, so the defaults are used: it is a directory\n", ""},
		{"two paths", []string{"check", "a", "b"}, env, 2, "", "takes one path"},
		{"another command", []string{"shwo"}, env, 2, "", `unknown command "config shwo"`},
		{"a flag of another command", []string{"check", "--diff"}, env, 2, "", "--diff is only for config show"},
		{"a word too many", []string{"show", "diff"}, env, 2, "", "config show takes no arguments"},

		{"show", []string{"show"}, []string{"HOME=" + at("home")}, 0, "[theme]\nmode = \"auto\"\n", ""},
		{"show what differs", []string{"show", "--diff"}, []string{"XDG_CONFIG_HOME=" + at("other")}, 0, "[diff]\nview = \"split\"\n", ""},
		{"nothing differs", []string{"show", "--diff"}, []string{"HOME=" + at("home")}, 0, "", "every setting is at its default\n"},
		{"show with a mistake", []string{"show"}, env, 1, "\nwrap = true\n", "config.toml has 1 error, and what is wrong is not used; see rexiew config check\n"},
		{"reference", []string{"reference"}, nil, 0, "\n[keys.list]\n", ""},
		{"reference of one", []string{"reference", "diff.wrap"}, nil, 0, "[diff]\n# Wrap long lines; without it they are cut and scroll sideways.\nwrap = true\n", ""},
		{"reference of none", []string{"reference", "diff.\u202ewarp"}, nil, 1, "", "rexiew: diff.warp: not a setting; did you mean diff.wrap?\n"},
		{"schema", []string{"schema"}, nil, 0, "\"$schema\": \"http://json-schema.org/draft-07/schema#\"", ""},
		{"no command", nil, env, 2, "", "needs a command"},
		{"help", []string{"check", "--help"}, env, 0, "", "Usage:"},
		{"a flag", []string{"check", "--nope"}, env, 2, "", "not defined: -nope"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Run(append([]string{"config"}, tt.args...), tt.env, &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), tt.stdout)
			check(t, "stderr", stderr.String(), tt.stderr)
		})
	}

	// What cannot be seen in the file is shown, and the mark is still under
	// the mistake after a tab.
	var out bytes.Buffer
	Run([]string{"config", "check", at("bad.toml")}, nil, &out, &out)
	s := out.String()
	if strings.ContainsAny(s, "\u202e\t") || !strings.Contains(s, "\n2 |     view = \"both\" # <U+202E>\n  |            ^^^^^^\n") {
		t.Errorf("printed is\n%s", s)
	}
}

func TestConfigInit(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".config", "rexiew", config.FileName)
	run := func() (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := Run([]string{"config", "init"}, []string{"HOME=" + home}, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	if code, out, _ := run(); code != 0 || out != "wrote "+path+", with no settings in it yet\n" {
		t.Errorf("it exits with %d and prints %q", code, out)
	}
	const mine = "diff.wrap = false\n"
	if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := run(); code != 0 || out != path+" is there already, and is not changed\n" {
		t.Errorf("it exits with %d and prints %q", code, out)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != mine {
		t.Errorf("the file is %q, %v", b, err)
	}
	home = "/dev/null"
	if code, _, msg := run(); code != 1 || !strings.Contains(msg, "is not written: not a directory") {
		t.Errorf("it exits with %d and prints %q", code, msg)
	}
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
	p.wantsWritten("config.toml:2:13: not TOML")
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
