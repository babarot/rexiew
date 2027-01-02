//go:build unix

package app

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/forge"
)

func TestBrowserWords(t *testing.T) {
	dir := programs(t, map[string]string{"rex": "exit 1\n"})
	const url = "https://x.test/a?b=c&d='$(x)"
	for _, tt := range []struct {
		command, system string
		env             []string
		want            []string
	}{
		{"", "darwin", nil, []string{"open", url}},
		{"", "linux", nil, []string{"xdg-open", url}},
		{"", "darwin", []string{"REX_BLOCK=self"}, []string{"rex", "open", url}},
		{"", "linux", []string{"REX_BLOCK=self", "PATH=/nowhere"}, []string{"xdg-open", url}},
		{"firefox", "darwin", []string{"REX_BLOCK=self"}, []string{"firefox", url}},
		{`"/My Apps/x" --to='{url}' ''  -n`, "darwin", nil, []string{"/My Apps/x", "--to=" + url, "", "-n"}},
	} {
		b := newBrowser(append([]string{"PATH=" + dir}, tt.env...), func() string { return tt.command })
		if got := b.words(tt.system, url); !slices.Equal(got, tt.want) {
			t.Errorf("%q on %s: got %q, want %q", tt.command, tt.system, got, tt.want)
		}
	}
}

// TestBrowserOpen has one that fails told of, and one that stays open not waited
// for.
func TestBrowserOpen(t *testing.T) {
	dir := programs(t, map[string]string{"bad": "echo no display >&2; exit 1\n", "stays": "echo $$ >\"$0.pid\"; exec sleep 300\n"})
	open := func(command string, wait time.Duration) error {
		b := newBrowser([]string{"PATH=" + dir, "TMPDIR=" + t.TempDir()}, func() string { return command })
		b.patience = wait
		return b.Open(t.Context(), forge.ParseLink("https://x.test/"))
	}
	if err := open("stays", 100*time.Millisecond); err != nil {
		t.Errorf("one that stays open gives %v", err)
	}
	var pid int
	for until := time.Now().Add(patience); pid == 0 && time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(dir, "stays.pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		t.Fatal("the one that stays open did not start")
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Errorf("the one that stays open is gone: %v", err)
	}
	if err := open("gone", patience); err == nil || err.Error() != "gone is not installed" {
		t.Errorf("one that is not there gives %v", err)
	}
	if err := open("bad", patience); err == nil || !strings.Contains(err.Error(), "no display") {
		t.Errorf("one that fails gives %v", err)
	}
}
