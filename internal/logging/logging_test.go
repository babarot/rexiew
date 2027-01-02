package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseLevel(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want slog.Level
		ok   bool
	}{
		{"debug", slog.LevelDebug, true},
		{"INFO", slog.LevelInfo, true},
		{"", slog.LevelInfo, true},
		{"warn", slog.LevelWarn, true},
		{"error", slog.LevelError, true},
		{"trace", slog.LevelInfo, false},
	} {
		got, err := ParseLevel(tt.in)
		if got != tt.want || (err == nil) != tt.ok {
			t.Errorf("ParseLevel(%q) = %v, %v; want %v, ok=%v", tt.in, got, err, tt.want, tt.ok)
		}
	}
}

func TestNewWritesJSONLinesAtLevel(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, slog.LevelInfo).With(KeyRun, "r1")
	l.Debug("hidden")
	l.Info("shown", KeyVersion, "1.2.3")
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %q", len(lines), buf.String())
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec["msg"] != "shown" || rec[KeyRun] != "r1" || rec[KeyVersion] != "1.2.3" {
		t.Errorf("record = %v", rec)
	}
}

func TestOpenRotates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	for name, s := range map[string]string{path: "current-and-too-big", path + ".1": "one", path + ".2": "two"} {
		if err := os.WriteFile(name, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l, c, err := Open(Options{Path: path, MaxSize: 5, Keep: 2})
	if err != nil {
		t.Fatal(err)
	}
	l.Info("fresh")
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read(path); !strings.Contains(got, "fresh") || strings.Contains(got, "current") {
		t.Errorf("the new file holds %q", got)
	}
	if got := read(path + ".1"); got != "current-and-too-big" {
		t.Errorf(".1 holds %q", got)
	}
	if got := read(path + ".2"); got != "one" {
		t.Errorf(".2 holds %q", got)
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Errorf(".3 is kept: %v", err)
	}
}

func TestOpenIsPrivate(t *testing.T) {
	path := Path(t.TempDir())
	_, c, err := Open(Options{Path: path, Level: slog.LevelInfo})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
		fi, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want && runtime.GOOS != "windows" {
			t.Errorf("%s has mode %o, want %o", name, got, want)
		}
	}
}
