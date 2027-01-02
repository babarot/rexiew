package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/xdg"
)

func TestInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("it cannot add itself to Rex there yet")
	}
	dir := t.TempDir()
	env := xdg.Env{"HOME=" + dir}
	program := func(xdg.Env) (string, error) { return "/opt/bin/rexiew", nil }
	var stdout, stderr bytes.Buffer
	if code := runInstall(nil, env, program, &stdout, &stderr); code != exitOK {
		t.Errorf("install exits with %d", code)
	}
	check(t, "stdout", stdout.String(), "    require(\"rexiew\").setup{}\n")
	check(t, "stdout", stdout.String(), "rexiew.lua, which starts /opt/bin/rexiew\n")
	check(t, "stderr", stderr.String(), "")

	// The config file it wrote has no mistakes.
	path := filepath.Join(dir, ".config", "rexiew", config.FileName)
	if f := config.Load(path); f.Missing || len(f.Problems) > 0 {
		t.Errorf("the config file is %+v", f)
	}

	stdout.Reset()
	if code := Run([]string{"uninstall"}, append(env, allowed...), &stdout, &stderr); code != exitOK {
		t.Errorf("uninstall exits with %d", code)
	}
	check(t, "stdout", stdout.String(), "removed "+path)
	check(t, "stderr", stderr.String(), "")

	// What is left to do goes to stderr.
	init := filepath.Join(dir, ".config", "rex", "init.lua")
	if err := os.WriteFile(init, []byte("return 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := runInstall(nil, env, program, &stdout, &stderr); code != exitError {
		t.Errorf("install exits with %d, want %d", code, exitError)
	}
	check(t, "stderr", stderr.String(), "rexiew: "+init+" is not changed")
	if strings.Contains(stdout.String(), "Now run") {
		t.Errorf("stdout is %q", stdout.String())
	}
}

func TestInstallArguments(t *testing.T) {
	dir := t.TempDir()
	env := []string{homeKey + "=" + dir}
	for _, tt := range []struct {
		name   string
		args   []string
		env    []string
		code   int
		stderr string
	}{
		{"help", []string{"install", "--help"}, env, 0, "Usage:"},
		{"help of uninstall", []string{"uninstall", "-h"}, env, 0, "Usage:"},
		{"an argument", []string{"install", "key=x"}, env, 2, "takes no arguments"},
		{"a flag", []string{"uninstall", "--nope"}, env, 2, "not defined: -nope"},
		{"no home", []string{"install"}, nil, 1, homeName},
		{"a temporary build", []string{"install"}, env, 1, "temporary build"}, // as the test itself is
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Run(tt.args, append(tt.env, allowed...), &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), "")
			check(t, "stderr", stderr.String(), tt.stderr)
		})
	}
	var stdout, stderr bytes.Buffer
	fails := func(xdg.Env) (string, error) { return "", errors.New("no program") }
	if code := runInstall(nil, env, fails, &stdout, &stderr); code != exitError {
		t.Errorf("exit code %d", code)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Errorf("an install that did not start left %v, %v", files, err)
	}
}
