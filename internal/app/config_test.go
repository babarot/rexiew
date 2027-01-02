package app

import (
	"bytes"
	"os"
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
		{"no file", []string{"check"}, []string{homeKey + "=" + at("home")}, 0, at("home/"+configIn+"/rexiew/config.toml") + " is not there, so the defaults are used\n", ""},
		{"no home", []string{"check"}, nil, 1, "", homeName + " is"},
		{"a path needs no home", []string{"check", at("good.toml")}, nil, 0, at("good.toml") + " has no mistakes\n", ""},
		{"a path that is not there", []string{"check", at("gone.toml")}, env, 1, "", "rexiew: " + at("gone.toml") + " is not there\n"},
		{"a warning", []string{"check", at("warn.toml")}, nil, 0, "2:12: warning: keys.down: ", ""},
		{"not a file", []string{"check", dir}, nil, 1, dir + ": cannot be read, so the defaults are used: it is a directory\n", ""},
		{"two paths", []string{"check", "a", "b"}, env, 2, "", "takes one path"},
		{"another command", []string{"shwo"}, env, 2, "", `unknown command "config shwo"`},
		{"a flag of another command", []string{"check", "--diff"}, env, 2, "", "--diff is only for config show"},
		{"a word too many", []string{"show", "diff"}, env, 2, "", "config show takes no arguments"},

		{"show", []string{"show"}, []string{homeKey + "=" + at("home")}, 0, "[theme]\nmode = \"auto\"\n", ""},
		{"show what differs", []string{"show", "--diff"}, []string{"XDG_CONFIG_HOME=" + at("other")}, 0, "[diff]\nview = \"split\"\n", ""},
		{"nothing differs", []string{"show", "--diff"}, []string{homeKey + "=" + at("home")}, 0, "", "every setting is at its default\n"},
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
			if code := Run(append([]string{"config"}, tt.args...), append(tt.env, allowed...), &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), tt.stdout)
			check(t, "stderr", stderr.String(), tt.stderr)
		})
	}

	// What cannot be seen in the file is shown, and the mark is still under
	// the mistake after a tab.
	var out bytes.Buffer
	Run([]string{"config", "check", at("bad.toml")}, allowed, &out, &out)
	s := out.String()
	if strings.ContainsAny(s, "\u202e\t") || !strings.Contains(s, "\n2 |     view = \"both\" # <U+202E>\n  |            ^^^^^^\n") {
		t.Errorf("printed is\n%s", s)
	}
}

func TestConfigInit(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, configIn, "rexiew", config.FileName)
	run := func() (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := Run([]string{"config", "init"}, append([]string{homeKey + "=" + home}, allowed...), &stdout, &stderr)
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
	home = path // which is no folder
	if code, _, msg := run(); code != 1 || !strings.Contains(msg, "is not written: "+notAFolder) {
		t.Errorf("it exits with %d and prints %q", code, msg)
	}
}
