package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

const configFile = ".config/rexiew/config.toml"

// configIs waits for the config file to have something in it.
func (p *program) configIs(texts ...string) {
	p.t.Helper()
	p.until("the config file has "+strings.Join(texts, ", "), func() bool {
		b, err := os.ReadFile(filepath.Join(p.home, configFile))
		for _, s := range texts {
			if err != nil || !strings.Contains(string(b), s) {
				return false
			}
		}
		return true
	})
}

// TestProgramSettings changes settings on the screen of one rexiew, saves them,
// and has another that runs and one that starts later use them.
func TestProgramSettings(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	p, other := startAt(t, dir, home), startAt(t, dir, home)
	p.wants("good morning", ", settings")
	other.wants("good morning", "╭")
	x, y := p.find(", settings")
	p.press(x, y)
	p.release(x, y)
	p.wants("theme.mode", "Values apply as you change them.")
	p.types("jjjjjjjj\x1b[C") // panes.frame
	p.wants("‹ square ›", "● panes.frame", "┌", "1 setting not saved.")
	p.types("jlkkkkhh") // file_list.position, then diff.wrap twice
	p.wants("‹ left ›")
	p.types("\x1b")
	p.wants("● 2 settings not saved")
	p.types(",s")
	p.wants("saved 2 settings to ~/" + configFile)
	p.configIs("#:schema", "[panes]\nframe = \"square\"", "[file_list]\nposition = \"left\"")
	other.wants("┌")
	other.gone("not saved")
	p.types("jq")
	p.ends()
	later := startAt(t, dir, home)
	later.wants("good morning", "┌")
	for _, p := range []*program{later, other} {
		if s := p.still(); strings.Contains(s, "╭") || strings.Contains(s, "● 2") {
			t.Errorf("not all of the settings are used:\n%s", s)
		}
		p.types("q")
		p.ends()
	}
}

// TestProgramSettingsByLink saves to a file that the config file is a link to.
func TestProgramSettingsByLink(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	gittest.Write(t, home, "dotfiles/rexiew.toml", "# mine\n[diff]\nwrap = true # long lines\n")
	link := filepath.Join(home, configFile)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../dotfiles/rexiew.toml", link); err != nil {
		t.Fatal(err)
	}
	p := startAt(t, repository(t), home)
	p.wants("good morning")
	p.types(",jjjjjls")
	p.wants("saved 1 setting to")
	p.configIs("# mine\n[diff]\nwrap = false # long lines\n")
	if to, err := os.Readlink(link); err != nil || to != "../../dotfiles/rexiew.toml" {
		t.Errorf("the link leads to %q, %v", to, err)
	}
	p.types("jq")
	p.ends()
}

// TestProgramSettingsReadOnly tells what to put in a file that cannot be written,
// and keeps what was tried.
func TestProgramSettingsReadOnly(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root can write any file")
	}
	const src = "[diff]\nsigns = false\n"
	p := startProgram(t, repository(t), func(home string) {
		gittest.Write(t, home, configFile, src)
		if err := os.Chmod(filepath.Join(home, configFile), 0o444); err != nil {
			t.Fatal(err)
		}
	})
	p.wants("good morning")
	p.types(",jjjjjls")
	p.wants("save settings", "cannot be written", "[diff]", "wrap = false", "y copy")
	p.types("y")
	p.wantsCopied("[diff]\nwrap = false\n")
	p.wants("copied; until it is in config.toml")
	p.types("j")
	p.wants("● 1 setting not saved")
	p.configIs(src)
	p.types("q")
	p.ends()
	if b, err := os.ReadFile(filepath.Join(p.home, configFile)); err != nil || string(b) != src {
		t.Errorf("the file is %q, %v", b, err)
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
