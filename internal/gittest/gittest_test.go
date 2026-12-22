package gittest

import (
	"path/filepath"
	"strings"
	"testing"
)

// The user's settings would change what git gives, so none may be seen.
func TestNoUserSettings(t *testing.T) {
	home := t.TempDir()
	Write(t, home, ".gitconfig", "[core]\n\thooksPath = /hooks\n")
	Write(t, home, ".config/git/ignore", "a.txt\n")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_DIR", "/nowhere")

	dir := t.TempDir()
	Init(t, dir)
	Write(t, dir, "a.txt", "a\n")
	Commit(t, dir, "first")
	if got := Git(t, dir, "log", "--format=%an %s", "--name-only"); got != "t first\n\na.txt\n" {
		t.Errorf("git log = %q, want one commit by t with a.txt", got)
	}
	if got := Git(t, dir, "config", "--list", "--show-scope"); strings.Contains(got, "global") {
		t.Errorf("git reads the user's settings:\n%s", got)
	}
}
