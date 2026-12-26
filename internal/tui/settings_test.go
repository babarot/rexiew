package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// conf is a real config file, which a test can make fail or slow to save.
type conf struct {
	*config.Follower
	path string
	wait func() time.Duration

	mu    sync.Mutex
	err   error
	saves int
}

func newConf(t *testing.T, s config.Settings, wait func() time.Duration) *conf {
	t.Helper()
	c := &conf{path: filepath.Join(t.TempDir(), config.FileName), wait: wait}
	if err := os.WriteFile(c.path, []byte("# mine\n"+config.Show(s, true)), 0o644); err != nil {
		t.Fatal(err)
	}
	var f config.File
	if c.Follower, f = config.Follow(c.path); len(f.Problems) > 0 {
		t.Fatal(f.Problems)
	}
	return c
}

func (c *conf) Save(ctx context.Context, changes []config.Change) (config.File, error) {
	time.Sleep(c.wait())
	c.mu.Lock()
	err := c.err
	c.saves++
	c.mu.Unlock()
	if err != nil {
		return config.File{}, err
	}
	return c.Follower.Save(ctx, changes)
}

func (c *conf) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
}

// config has the config file be s, and rexiew see it.
func (w *world) config(s string) {
	w.t.Helper()
	if err := os.WriteFile(w.conf.path, []byte(s), 0o644); err != nil {
		w.t.Fatal(err)
	}
	w.pass(3 * time.Second)
}

func (w *world) configText() string {
	w.t.Helper()
	b, err := os.ReadFile(w.conf.path)
	if err != nil {
		w.t.Fatal(err)
	}
	return string(b)
}

// TestSettingsScreens has the popup as it opens, with values tried and mistakes
// in the file, and with a file that cannot be written.
func TestSettingsScreens(t *testing.T) {
	for _, width := range []int{170, 100, 50} {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.keys(",")
			golden(t, fmt.Sprintf("settings-%d", width), w.text())
			w.keys("j", "j", "j", "l", "j", "j", "l", "j")
			w.config("[theme]\ndark = \"mocca\"\n[diff]\nsigns = 1\n")
			golden(t, fmt.Sprintf("settings-tried-%d", width), w.text())
			w.conf.fail(&config.Unwritable{Path: "/nix/store/0123456789-home-manager-files/.config/rexiew/config.toml", Err: config.ErrNix})
			w.keys("s")
			golden(t, fmt.Sprintf("settings-by-hand-%d", width), w.text())
		})
	}
}

// TestSettings tries values with the keys. What they do is seen at once, beside
// the popup and with its colors, and stays when that is closed.
func TestSettings(t *testing.T) {
	in(t, 200, 40, nil, func(w *world) {
		w.files(shop()...)
		row := func() string { // the styles of the first cells of a line of code
			return fmt.Sprint(w.m.screen().lines[5].Runs()[:3])
		}
		before := row()
		w.clickOn(", settings")
		w.want("Values apply as you change them.", "↑↓ move  ←→ change  s save  r revert  e edit file  esc close")
		if row() != before {
			t.Error("what is behind the popup lost its colors")
		}
		w.keys("s")
		w.want("nothing to save")
		w.keys("k", "j", "j", "j", "right")
		w.want("● diff.view", "‹ split ›", "1 setting not saved.")
		if !w.m.diff.Split() {
			t.Error("the diff is not split")
		}
		w.keys("enter") // after the last value comes the first
		w.want("Values apply as you change them.")
		w.keys("h", "j", "j", "l", "j", "j", "j", "l")
		w.want("‹ split ›", "● diff.wrap", "‹ square ›", "┌", "3 settings not saved.")
		w.keys("esc")
		w.wantNot("theme.mode")
		w.want("● 3 settings not saved  ")
		w.wantNot("unsent comment")
		if s := w.m.diff.Settings(); s.View != config.ViewSplit || s.Wrap {
			t.Errorf("the diff is shown with %+v", s)
		}
		w.clickOn("3 settings not saved")
		w.want("● diff.wrap")
		w.keys("r")
		w.want("Values apply as you change them.", "╭")
		if s := w.m.diff.Settings(); s != config.Default().Diff {
			t.Errorf("the diff is shown with %+v", s)
		}
		w.keys(",")
		w.wantNot("theme.mode", "not saved")
		if got := w.configText(); got != "# mine\n" {
			t.Errorf("the file has %q", got)
		}
	})
}

// TestSettingsByMouse has one press be enough, on a narrow screen too.
func TestSettingsByMouse(t *testing.T) {
	for _, width := range []int{170, 50} {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.keys(",")
			on := func(row, part string) {
				t.Helper()
				x, y := w.at(row)
				l := strings.Split(w.text(), "\n")[y]
				rest := string([]rune(l)[x:])
				before, _, ok := strings.Cut(rest, part)
				if !ok {
					t.Fatalf("no %q in %q", part, rest)
				}
				w.click(x+len([]rune(before)), y)
			}
			on("diff.wrap", "diff")
			if w.cursorLine(); !strings.Contains(w.text(), "▎  diff.wrap") {
				t.Errorf("the row that was pressed is not chosen:\n%s", w.text())
			}
			on("diff.wrap", "on")
			w.want("● diff.wrap", "‹ off ›")
			on("file_list.position", "‹")
			w.want("‹ bottom ›")
			on("file_list.position", "›")
			w.want("‹ right ›")
			on("start.markdown", "›")
			w.want("‹ rendered ›", "2 settings not saved.")
			w.clickOn(" revert ")
			w.want("Values apply")
			on("diff.signs", "on")
			w.clickOn(" save ")
			w.settle()
			w.want("saved 1 setting to ~/config.toml")
			w.wantNot("theme.mode")
			if got := w.configText(); got != "# mine\n\n[diff]\nsigns = false\n" {
				t.Errorf("the file has %q", got)
			}
			w.keys(",")
			w.clickOn(" close ")
			w.wantNot("theme.mode")
			w.keys(",")
			w.click(3, 5)
			w.wantNot("theme.mode")
		})
	}
}

// TestSettingsKeepKeys changes a setting after the screen was changed with
// keys: only what the setting is about changes.
func TestSettingsKeepKeys(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("w", "|", "z", "p", "<")
		columns := w.m.size.columns
		shown := w.m.diff.Settings()
		w.config("[theme]\nmode = \"light\"\n[start]\nscope = \"branch\"\nmarkdown = \"rendered\"\n[diff]\nsigns = false\n")
		if w.m.theme.Name != "latte" {
			t.Errorf("the theme is %s", w.m.theme.Name)
		}
		shown.Signs = false
		if s := w.m.diff.Settings(); s != shown || w.m.rendered || w.m.view.Scope != comment.Uncommitted ||
			w.m.listSide != config.PositionBottom || w.m.size.columns != columns {
			t.Errorf("a file changed more than the settings in it: %+v, %q", s, w.m.listSide)
		}
		// None of that is a setting that was tried.
		w.wantNot("not saved")
		w.keys("z")
		w.config("[file_list]\nposition = \"top\"\n")
		if w.m.hidden || w.m.listSide != config.PositionTop {
			t.Error("the list is not shown where the file says")
		}
		w.config("[file_list]\nwidth = 60\nposition = \"right\"\n")
		if l := w.m.layout(); w.m.size.columns == 0 && l.list.w != 60 {
			t.Errorf("the list is %d columns wide", l.list.w)
		}
	})
}

// TestSettingsStart has what rexiew opens with take effect at once where it is
// tried.
func TestSettingsStart(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys(",")
		for range 11 {
			w.keys("j")
		}
		w.keys("l")
		w.want("‹ branch ›")
		w.settle()
		if w.m.view.Scope != comment.Branch {
			t.Errorf("the scope is %v", w.m.view)
		}
		// The keys are for the popup while the changes are read.
		w.keys("j", "l")
		w.want("● start.markdown", "‹ rendered ›")
		w.keys("r")
		if w.m.view.Scope != comment.Uncommitted || w.m.rendered {
			t.Errorf("after the revert the scope is %v, rendered %v", w.m.view, w.m.rendered)
		}
	})
	in(t, 170, 40, nil, func(w *world) { // before anything is read
		w.keys(",", "j")
		w.want("▎  theme.dark")
	})
}

// TestSettingsFileWins has the file change while values are tried.
func TestSettingsFileWins(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys(",", "j", "j", "j", "l", "j", "j", "l")
		w.config("[diff]\nsigns = false\n")
		w.want("● diff.view", "● diff.wrap")
		w.wantNot("● diff.signs")
		w.config("[diff]\nview = \"split\"\nsigns = false\n") // as it was tried
		w.wantNot("● diff.view")
		w.config("[diff]\nwrap = false\n[agent]\nsubmit_after_send = true\n")
		w.want("‹ unified ›", "Values apply as you change them.")
		if !w.m.settings.Agent.SubmitAfterSend {
			t.Error("agent.submit_after_send of the file is not used")
		}
		w.config("[diff\n")
		w.want("config.toml has 1 error; this is not used:", "settings from before are used")
		if w.m.diff.Settings().Wrap {
			t.Error("a file that cannot be read put a setting back")
		}
		w.keys("l", "s") // where to put it cannot be told
		w.want("not saved: config.toml: it has a mistake that keeps it from being read as TOML")
		w.keys("esc", "j")
		w.want("● config: 1 error  ● 1 setting not saved")
	})
}

// TestSettingsSaveSlow has more tried, or the popup closed, while a save goes on.
func TestSettingsSaveSlow(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.wait = 500 * time.Millisecond
		w.keys(",", "j", "j", "j", "j", "j", "l", "s", "l", "j", "l", "s")
		w.pass(500 * time.Millisecond)
		w.want("saved 1 setting", "● diff.wrap", "‹ on ›", "● diff.signs")
		if w.conf.saves != 1 {
			t.Errorf("there were %d saves", w.conf.saves)
		}
		w.pass(messageTime)
		w.want("2 settings not saved.")
		w.keys("s", "esc", "c")
		w.types("why")
		w.pass(500 * time.Millisecond)
		w.want("saved 2 settings", "why")
		w.keys("enter")
		w.wantNot("not saved")
		if got := w.configText(); got != "# mine\n\n[diff]\nwrap = true\nsigns = false\n" {
			t.Errorf("the file has %q", got)
		}

		w.conf.fail(&config.Unwritable{Path: w.conf.path, Err: errors.New("permission denied")})
		w.keys(",", "l", "s", "esc")
		w.pass(500 * time.Millisecond)
		w.want("not saved: config.toml: it cannot be written: permission denied")
		w.wantNot("save settings")
		w.keys(",", "s")
		w.pass(500 * time.Millisecond)
		w.want("save settings", "Put these in it by hand:", "[theme]", `mode = "light"`)
		w.keys("s", "r", "esc")
		w.want("● theme.mode", "1 setting not saved.")
		w.keys("s")
		w.pass(500 * time.Millisecond)
		w.keys("y")
		if len(w.copied) != 1 || w.copied[0] != "[theme]\nmode = \"light\"\n" {
			t.Errorf("copied %q", w.copied)
		}
		w.want("copied; until it is in config.toml, these settings last until rexiew quits")
		w.keys("j")
		w.want("● 1 setting not saved")
		w.keys(",", "s")
		w.pass(500 * time.Millisecond)
		w.config("[theme]\nmode = \"light\"\n") // by hand
		w.want("Values apply as you change them.")
	})
}

// TestSettingsWhileWriting has the config file change under a comment that is
// written.
func TestSettingsWhileWriting(t *testing.T) {
	for _, width := range []int{170, 50} {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.toLine("SKU ==")
			w.keys("c")
			w.types("why, q")
			w.config("[diff]\nview = \"split\"\nwrap = false\nsigns = false\n[panes]\nframe = \"none\"\n[file_list]\nposition = \"top\"\n[start]\nscope = \"branch\"\nmarkdown = \"rendered\"\n[keys]\nsend = [\"X\"]\nquit-discard = [\"s\"]\n")
			w.types(" s")
			w.want("why, q s")
			w.keys("enter")
			items := w.m.set.List(nil)
			if len(items) != 1 || items[0].Text != "why, q s" || !strings.Contains(items[0].Code.Rows[0].Text, "SKU ==") {
				t.Errorf("the comments are %+v", items)
			}
		})
	}
}

// TestKeysChange has the keys of the config file become others while one is held
// or waits for a second press.
func TestKeysChange(t *testing.T) {
	const quits = "[keys]\nquit-discard = [\"j\"]\ndown = [\"Q\"]\n[keys.diff]\ndelete = [\"d\"]\n"
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		// j is held down when it becomes the key that quits.
		if err := os.WriteFile(w.conf.path, []byte(quits), 0o644); err != nil {
			t.Fatal(err)
		}
		for range 40 {
			w.keys("j")
			w.pass(100 * time.Millisecond)
		}
		if w.quit || w.m.asking.what == askQuit {
			t.Fatal("a key that is held down became another")
		}
		w.pass(keysPause)
		w.keys("Q")
		if w.quit {
			t.Fatal("the key of before quits still")
		}
	})
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.toLine("SKU ==")
		w.keys("c")
		w.types("why")
		w.keys("enter")
		// What waits for its second press has to be asked again.
		w.m.keyed = time.Time{}
		w.keys("Q")
		w.want("drop 1 comment and quit")
		w.config(quits)
		w.wantNot("drop 1 comment and quit")
		w.keys("d")
		if w.m.set.Len() != 1 {
			t.Fatal("the comment is gone")
		}
	})
	// Keys that are held for lines to come were pressed as they were.
	in(t, 170, 40, nil, func(w *world) {
		w.wait = 5 * time.Second
		w.files(shop()...)
		w.keys("c")
		w.keys("s", "j")
		if err := os.WriteFile(w.conf.path, []byte("[keys]\nsend = [\"c\"]\nquit-discard = [\"j\"]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		w.pass(4 * time.Second)
		if !w.m.settings.Keys.Equal(config.Default().Keys) {
			t.Error("the keys changed under those that are held")
		}
		w.pass(2 * time.Second)
		w.pass(3 * time.Second)
		if c, ok := w.m.diff.Writing(); !ok || c.Text != "sj" || w.quit {
			t.Errorf("what was typed is %q, %v", c.Text, ok)
		}
		if w.m.settings.Keys.Equal(config.Default().Keys) {
			t.Error("the keys of the file are never used")
		}
	})
}

// TestKeysChangeOnScreen has the hints and the list of keys tell of the new ones.
func TestKeysChangeOnScreen(t *testing.T) {
	in(t, 170, 40, startRendered, func(w *world) {
		w.files(shop()...)
		w.clickOn("README.md")
		w.pass(3 * time.Second)
		w.keys("?")
		w.pass(3 * time.Second)
		w.config("[keys]\nrendered = [\"M\"]\nsettings = [\"X\"]\nwrap = \"\"\n[start]\nmarkdown = \"rendered\"\n")
		w.want("M")
		w.keys("esc", "tab")
		w.want("M source", "X settings", "● config: 1 error")
		w.keys(",")
		w.wantNot("theme.mode")
		w.keys("X")
		w.want("theme.mode", "keys.wrap")
	})
}

// TestSettingsForge finds the pull request once the config file has the host.
func TestSettingsForge(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("3")
		w.pass(time.Second)
		w.want("The PR tab needs a GitHub or GitLab remote")
		w.hub.set(false, func() {
			w.hub.at, w.hub.placeErr, w.hub.pr = forge.Place{Forge: forge.GitHub}, nil, shopPR()
		})
		w.config("[forge]\ngithub = \"ghe.example.com\"\n")
		w.pass(time.Second)
		w.want("Add Remove to the cart")
		w.keys(",", "j")
		w.want("▎  theme.dark", "Add Remove to the cart")
	})
}

// TestSettingsSavedAtTheEnd has the program end while a save goes on.
func TestSettingsSavedAtTheEnd(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.wait = 300 * time.Millisecond
		w.keys(",", "l", "s", "esc", "q")
		if err, _ := w.m.finish(t.Context(), io.Discard); err != nil || !w.quit {
			t.Fatalf("it ended: %v, with %v", w.quit, err)
		}
		if got := w.configText(); !strings.Contains(got, "[theme]\nmode = \"light\"\n") {
			t.Errorf("the file has %q", got)
		}
	})
}

// TestSettingsOutOfOrder has the file change right after a save, and that be told
// before the save is.
func TestSettingsOutOfOrder(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.wait = time.Hour // the test tells of the save
		w.keys(",", "j", "j", "j", "l", "s", "j", "j", "l", "k", "k", "l")
		p, ok := w.m.over.(*settingsPopup)
		if !ok {
			t.Fatalf("the popup is %T", w.m.over)
		}
		saved := config.File{Settings: config.Default(), Reading: 2}
		saved.Settings.Diff.View = config.ViewSplit
		later := saved
		later.Settings.Diff.Signs, later.Reading = false, 3
		w.m.settings.Diff.View = config.ViewUnified // tried since
		w.m.settings.Theme.Mode = config.ModeDark
		w.send(configMsg{later}, savedConfigMsg{p, w.m.settings.saving, saved, nil})
		got := w.m.settings
		if got.Diff.View != config.ViewUnified || got.Theme.Mode != config.ModeDark || got.Diff.Signs || got.file.Diff != later.Settings.Diff || got.saving != nil {
			t.Errorf("the settings are %+v, and those of the file %+v", got.Diff, got.file.Diff)
		}
	})
}

// TestSettingsWhileSending has what is told to the agents change while a send
// goes on: that one goes by what it was when it was asked for.
func TestSettingsWhileSending(t *testing.T) {
	const other = "[agent]\nsubmit_after_send = true\nfocus_after_send = false\nreview_prefix = \"Other words.\"\n"
	for name, slow := range map[string]func(r *session){
		"agents": func(r *session) { r.slow = 5 * time.Second },
		"paste":  func(r *session) { r.pasting = 5 * time.Second },
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 170, 40, nil, func(w *world) {
				w.files(shop()...)
				w.writes("Total()", "here")
				w.rex.set(func() { slow(w.rex) })
				w.keys("s")
				w.config(other)
				if !w.m.settings.Agent.SubmitAfterSend || !w.m.out.busy() {
					t.Fatal("the file did not change during the send")
				}
				w.pass(5 * time.Second)
				got := w.rex.got()
				if len(got) != 1 || strings.Contains(got[0].text, "Other words.") || w.rex.enters != 0 || len(w.rex.focused) != 1 {
					t.Errorf("sent %+v, %d times enter, focus %q", got, w.rex.enters, w.rex.focused)
				}
				w.rex.set(func() { w.rex.slow, w.rex.pasting = 0, 0 })
				w.writes("Total()", "again")
				w.keys("s")
				w.pass(time.Second)
				if got := w.rex.got(); len(got) != 2 || !strings.Contains(got[1].text, "Other words.") || w.rex.enters != 1 || len(w.rex.focused) != 1 {
					t.Errorf("sent %+v, %d times enter, focus %q", got, w.rex.enters, w.rex.focused)
				}
			})
		})
	}
}

// TestSettingsBetweenPresses has the way to send change between the two presses
// that send.
func TestSettingsBetweenPresses(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		press := func() { w.clickOn("s send") }
		change := func(s config.Settings) {
			w.send(configMsg{config.File{Settings: s, Reading: w.m.settings.reading + 1}})
		}
		press()
		w.want("tap again to send 1")
		s := w.m.settings.file
		s.Diff.Signs = false
		change(s)
		w.want("tap again to send 1") // that is no other send
		s.Agent.SubmitAfterSend = true
		change(s)
		w.wantNot("tap again")
		press()
		if len(w.rex.got()) != 0 {
			t.Fatal("it was sent another way than the screen told at the first press")
		}
		w.want("tap again to send 1")
		w.clickOn("tap again")
		w.pass(time.Second)
		if len(w.rex.got()) != 1 || w.rex.enters != 1 {
			t.Errorf("sent %+v, %d times enter", w.rex.got(), w.rex.enters)
		}
	})
}

// TestEditConfig opens the config file from the settings, at its first mistake,
// and has what it is afterwards at once.
func TestEditConfig(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, nil, func(w *world) {
		w.files(shop()...)
		last := func(line int) {
			t.Helper()
			if got, want := w.desk.files[len(w.desk.files)-1], (edited{inEditor{line: line}}); got != want {
				t.Errorf("the editor got %+v, want %+v", got, want)
			}
		}
		w.desk.run = &handed{}
		w.keys(",", "j", "j", "j", "l") // tried, and not saved
		w.desk.run.runs = func() {
			if err := os.WriteFile(w.conf.path, []byte("[keys]\nsend = [\"x\"]\n\n[diff]\nsigns = 1\nwarp = true\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
		w.keys("e")
		last(1)
		w.want("opened ~/config.toml:1", "config.toml has 2 errors", "diff.signs: must be true or false", "1 setting not saved")
		if w.desk.taken != 1 {
			t.Error("the editor did not get the terminal")
		}

		w.desk.run.runs = func() {
			if err := os.WriteFile(w.conf.path, []byte("[keys]\nsend = [\"x\"]\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
		w.clickOn(" edit ")
		last(5)
		w.wantNot("errors")
		w.pass(2 * time.Second)
		if got := w.m.settings.Keys.Bound(keymap.Send); len(got) != 1 || got[0] != "x" {
			t.Errorf("the key to send is %q", got)
		}

		// An editor that fails can have saved before.
		w.desk.run.err = errors.New("exit status 1")
		w.desk.run.runs = func() {
			if err := os.WriteFile(w.conf.path, []byte("[diff]\nsigns = 1\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
		w.keys("e")
		w.want("editor: exit status 1", "config.toml has 1 error")

		// It takes a moment to open, and the key can be held down.
		n := len(w.desk.files)
		w.desk.wait = time.Second
		w.keys("e", "e", "s")
		w.pass(2 * time.Second)
		if got := len(w.desk.files) - n; got != 1 {
			t.Errorf("%d editors were opened", got)
		}
	})
}

// TestEditOnANarrowScreen has no button there, and the key all the same.
func TestEditOnANarrowScreen(t *testing.T) {
	t.Parallel()
	in(t, 50, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys(",")
		w.want(" save   revert ", "Keys and the rest are in config.toml.")
		w.wantNot(" edit ")
		w.keys("e")
		if n := len(w.desk.files); n != 1 {
			t.Errorf("%d editors were opened", n)
		}
	})
}

// TestEditRefused tells of a config file that cannot be written, and opens no
// editor for it.
func TestEditRefused(t *testing.T) {
	t.Parallel()
	for _, width := range []int{170, 100, 50} {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.desk.run = &handed{}
			w.desk.err = &config.Unwritable{Path: "/nix/store/0123456789-home-manager-files/.config/rexiew/config.toml", Err: config.ErrNix}
			w.keys(",", "e")
			golden(t, fmt.Sprintf("settings-edit-refused-%d", width), w.text())
			w.keys("y") // there is nothing to copy
			if len(w.copied) > 0 || w.desk.taken > 0 {
				t.Errorf("copied %q, and the terminal was given away %d times", w.copied, w.desk.taken)
			}
			w.keys("esc")
			w.want("Keys and the rest are in config.toml.")

			w.desk.err = &config.Unwritable{Path: "/etc/config.toml", Err: errors.New("permission denied")}
			w.keys("e")
			w.want("/etc/config.toml")
			w.wantNot("Nix")
			w.clickOn(" back ")
			w.want("theme.mode")
			w.desk.err = errors.New("no editor")
			w.keys("e")
			w.want("editor: no editor", "theme.mode")
		})
	}
}
