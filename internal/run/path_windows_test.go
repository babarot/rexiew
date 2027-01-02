package run

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/xdg"
)

func TestLookPath(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"tool.exe", "script.cmd", "plain", "two.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	env := xdg.Env{`Path=.;;"` + dir + `"`}
	for name, want := range map[string]string{
		"tool": "tool.exe", "tool.exe": "tool.exe", filepath.Join(dir, "tool"): "tool.exe", filepath.ToSlash(dir) + "/two": "two.exe",
		"script": "", "script.cmd": "", "plain": "", `.\tool`: "", "./tool": "",
	} {
		got, err := LookPath(env, name)
		if want == "" && !errors.Is(err, ErrNotFound) {
			t.Errorf("%s is %q, %v", name, got, err)
		}
		if want != "" && (err != nil || !strings.EqualFold(filepath.Clean(got), filepath.Join(dir, want))) {
			t.Errorf("%s is %q, %v", name, got, err)
		}
	}
	// The repository under review is not where programs come from.
	if got, err := LookPath(xdg.Env{"PATH=.;"}, "tool"); err == nil {
		t.Errorf("found %q in the current directory", got)
	}
}
