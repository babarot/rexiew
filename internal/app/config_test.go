package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigCheck(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	if err := os.Mkdir(at("rexiew"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{
		"rexiew/config.toml": "[diff]\nwrap = 1\n",
		"good.toml":          "[diff]\nwrap = false\n",
		"bad.toml":           "[diff]\n\tview = \"both\" # \u202e\n",
		"warn.toml":          "[keys.diff]\ncomment = [\"j\"]\n",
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
		{"another command", []string{"show"}, env, 2, "", `unknown command "config show"`},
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
