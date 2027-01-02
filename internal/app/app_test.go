package app

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/version"
)

func TestRun(t *testing.T) {
	state := t.TempDir()
	env := []string{"XDG_STATE_HOME=" + state}
	for _, tt := range []struct {
		name           string
		args, env      []string
		code           int
		stdout, stderr string // each a part of what is printed; empty for none
	}{
		{"version", []string{"--version"}, nil, 0, "rexiew " + version.Version, ""},
		{"help", []string{"--help"}, nil, 0, "", "rexiew reply <ID>"},
		{"unknown flag", []string{"--nope"}, nil, 2, "", "not defined: -nope"},
		{"unknown command", []string{"nope"}, nil, 2, "", `unknown command "nope"`},
		{"empty command", []string{""}, nil, 2, "", `unknown command ""`},
		{"bad log level", nil, append([]string{LevelEnv + "=loud"}, env...), 1, "", `REXIEW_LOG_LEVEL: "loud"`},
		{"no home", nil, nil, 1, "", homeName},
		{"agent without a block", []string{"--agent"}, nil, 2, "", "needs an argument"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Run(tt.args, append(tt.env, allowed...), &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), tt.stdout)
			check(t, "stderr", stderr.String(), tt.stderr)
		})
	}
	if files, err := os.ReadDir(state); err != nil || len(files) > 0 {
		t.Errorf("a run that did not start left %v, %v", files, err)
	}
}

func check(t *testing.T, name, got, want string) {
	t.Helper()
	if want == "" && got != "" || !strings.Contains(got, want) {
		t.Errorf("%s is %q, want %q in it", name, got, want)
	}
}

func TestStartLogs(t *testing.T) {
	state := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Run(nil, append([]string{"XDG_STATE_HOME=" + state, "XDG_CONFIG_HOME=" + state}, allowed...), &stdout, &stderr); code != exitError {
		t.Errorf("without a terminal it exits with %d", code)
	}
	check(t, "stderr", stderr.String(), "not a terminal")
	b, err := os.ReadFile(filepath.Join(state, "rexiew", "logs", "rexiew.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"msg":"start"`) || !strings.Contains(string(b), version.Version) {
		t.Errorf("the log holds %q", b)
	}
}

func TestLogLevel(t *testing.T) {
	for _, tt := range []struct {
		debug bool
		env   string
		want  slog.Level
	}{
		{false, "", slog.LevelInfo},
		{false, "warn", slog.LevelWarn},
		{true, "warn", slog.LevelDebug},
	} {
		if got, err := logLevel(tt.debug, tt.env); err != nil || got != tt.want {
			t.Errorf("logLevel(%v, %q) = %v, %v; want %v", tt.debug, tt.env, got, err, tt.want)
		}
	}
}
