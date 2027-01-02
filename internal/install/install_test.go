package install

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/xdg"
)

const (
	testConfig  = oldConfig + "# More of it.\n"
	oldConfig   = "#:schema https://example.com/schema.json\n"
	testProgram = "/opt/bin/rexiew"
)

// home is a home directory with the files of Rex and rexiew.
type home struct {
	t   *testing.T
	dir string
	Paths
	store string
}

func newHome(t *testing.T) home {
	dir := t.TempDir()
	p, err := RexPaths(xdg.Env{"XDG_CONFIG_HOME=" + filepath.Join(dir, ".config"), "APPDATA=" + filepath.Join(dir, ".config")})
	if err != nil {
		t.Fatal(err)
	}
	p.Config = filepath.Join(dir, ".config", "rexiew", "config.toml")
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return home{t, dir, p, filepath.Join(real, "store") + string(filepath.Separator)}
}

func (h home) write(path, s string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

// link has path lead to a file elsewhere in the home, which it returns.
func (h home) link(path, to string) string {
	h.t.Helper()
	to = filepath.Join(h.dir, to)
	for _, d := range []string{filepath.Dir(path), filepath.Dir(to)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			h.t.Fatal(err)
		}
	}
	if _, err := os.Stat(to); err != nil && filepath.Ext(to) == "" {
		// Windows has to know that the link is to a folder.
		if err := os.MkdirAll(to, 0o755); err != nil {
			h.t.Fatal(err)
		}
	}
	if err := os.Symlink(to, path); err != nil {
		h.t.Fatal(err)
	}
	return to
}

// is checks what is in a file; empty is for no file.
func (h home) is(path, want string) {
	h.t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && (want != "" || !os.IsNotExist(err)) {
		h.t.Error(err)
	} else if string(b) != want {
		h.t.Errorf("%s holds\n%s\nwant\n%s", path, b, want)
	}
}

// seal takes away the right to write path, a file or a directory.
func (h home) seal(path string) {
	h.t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := os.Chmod(path, fi.Mode().Perm()&^0o222); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = os.Chmod(path, fi.Mode().Perm()) })
	if os.Geteuid() == 0 {
		h.t.Skip("root may write anything")
	}
	if fi.IsDir() && runtime.GOOS == "windows" {
		h.t.Skip("the mode of a folder says nothing there")
	}
}

func (h home) install() string {
	s := installer{store: h.store}
	s.install(h.Paths, testProgram, testConfig)
	return h.said(s.steps)
}

func (h home) uninstall() string {
	s := installer{store: h.store}
	s.uninstall(h.Paths, []string{testConfig, oldConfig})
	return h.said(s.steps)
}

// said is the steps as text, with the home as ~ and a failed step after an
// exclamation mark. No temporary file may be left after them.
func (h home) said(steps []Step) string {
	h.t.Helper()
	var b strings.Builder
	for _, s := range steps {
		if s.Failed {
			b.WriteString("! ")
		}
		b.WriteString(slashes(strings.ReplaceAll(s.Text, h.dir, "~")) + "\n" + s.Show)
	}
	_ = filepath.WalkDir(h.dir, func(path string, _ fs.DirEntry, _ error) error {
		if base := filepath.Base(path); strings.HasPrefix(base, ".") && base != ".config" {
			h.t.Errorf("%s is left", path)
		}
		return nil
	})
	return b.String()
}

// slashes is a message with the paths in it as they are on Unix, and the reason
// too.
func slashes(s string) string {
	return strings.ReplaceAll(filepath.ToSlash(s), "Access is denied.", "permission denied")
}

func want(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			t.Errorf("it said\n%s\nwant in it\n%s", got, p)
		}
	}
}

func TestInstallAndUninstall(t *testing.T) {
	for _, tt := range []struct{ name, init, after string }{
		{"no init.lua", "", ""},
		{"with one", "rex.bind(\"cmd+e\", \"pane.zoom\")\n", "rex.bind(\"cmd+e\", \"pane.zoom\")\n"},
		{"blank lines at the end", "x = 1\n\n\n", "x = 1\n\n\n"},
		{"no newline at the end", "x = 1 -- it's", "x = 1 -- it's\n"},
		{"rexiew in a comment only", "-- require(\"rexiew\")\n--[[\nrequire(\"rexiew\")\n]]\n", "-- require(\"rexiew\")\n--[[\nrequire(\"rexiew\")\n]]\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHome(t)
			if tt.init != "" {
				h.write(h.Init, tt.init)
			}
			said := h.install()
			want(t, said, "wrote ~/.config/rex/rexiew.lua, which starts "+testProgram+"\n", "~/.config/rex/init.lua", added, "wrote ~/.config/rexiew/config.toml")
			h.is(h.Init, tt.after+added)
			h.is(h.Module, moduleFor(testProgram))
			h.is(h.Config, testConfig)

			said = h.install()
			want(t, said, "rexiew.lua is up to date", "init.lua loads rexiew already", "config.toml is there already")
			h.is(h.Init, tt.after+added)

			said = h.uninstall()
			want(t, said, "removed ~/.config/rex/rexiew.lua", added, "removed ~/.config/rexiew/config.toml")
			for path, want := range map[string]string{h.Init: tt.after, h.Module: "", h.Config: ""} {
				h.is(path, want)
			}
			if strings.Contains(said, "!") {
				t.Errorf("it said %s", said)
			}
			want(t, h.uninstall(), "rexiew.lua is not there")
		})
	}
}

// The config file of an earlier version has no settings in it either.
func TestUninstallAnOldConfig(t *testing.T) {
	h := newHome(t)
	h.install()
	h.write(h.Config, oldConfig)
	want(t, h.uninstall(), "removed ~/.config/rexiew/config.toml")
	h.is(h.Config, "")
}

// What is set in the added line stays on an update, and is shown when it is
// taken out.
func TestSettingsInInitLua(t *testing.T) {
	h := newHome(t)
	h.install()
	set := "require(\"rexiew\").setup{\n  key = \"cmd+}\", -- not } here\n  placement = [[tab]],\n} -- mine\n"
	init := "x = 1\n" + addedMark + " An older text.\n" + set + "y = 2\n"
	h.write(h.Init, init)
	h.write(h.Config, "[diff]\nwrap = false\n")
	h.write(h.Module, moduleFor("/old/rexiew"))
	want(t, h.install(), "wrote ~/.config/rex/rexiew.lua, which starts ", "on line 3")
	h.is(h.Init, init)
	h.is(h.Module, moduleFor(testProgram))

	want(t, h.uninstall(), set, "config.toml has your settings, and stays")
	h.is(h.Init, "x = 1\ny = 2\n")
	h.is(h.Module, "")
	h.is(h.Config, "[diff]\nwrap = false\n")
}

func TestLinks(t *testing.T) {
	h := newHome(t)
	init, module := h.link(h.Init, "dotfiles/init.lua"), h.link(h.Module, "dotfiles/rexiew.lua")
	h.write(init, "x = 1\n")
	if err := os.Chmod(init, 0o600); err != nil {
		t.Fatal(err)
	}
	h.write(module, moduleFor("/old/rexiew"))
	want(t, h.install(), "added to ~/.config/rex/init.lua")
	h.is(init, "x = 1\n"+added)
	h.is(module, moduleFor(testProgram))
	if fi, err := os.Stat(init); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("its mode is %v, %v", fi.Mode(), err)
	}
	h.write(init, added)
	want(t, h.uninstall(), "rexiew.lua is a link to", "both stay")
	for _, path := range []string{h.Init, h.Module} {
		if fi, err := os.Lstat(path); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("%s is no link any more: %v", path, err)
		}
	}
	h.is(init, "")
}

// Where rexiew cannot be sure, it changes nothing in init.lua and says what
// to do.
func TestInstallLeavesInitLua(t *testing.T) {
	for _, tt := range []struct{ name, init, said string }{
		{"a variable", "local r = require 'rexiew'\nr.setup{}\n", "loads rexiew already, on line 1"},
		{"pcall", "\npcall(require, \"rexiew\")\n", "loads rexiew already, on line 2"},
		{"a file", "dofile('/nix/store/x/rexiew.lua')\n", "loads rexiew already, on line 1"},
		{"a loader of the user's", "local r = plugin(\"rexiew\")\n", "names rexiew on line 1, and is not changed. If that does not load it, add:\n" + added},
		{"a plugin manager", "amber.setup({\n  { \"babarot/rexiew\", opts = {} },\n})\n", "names rexiew on line 2, and is not changed"},
		{"a return at the end", "if x then return end\nreturn 1\n", "! ~/.config/rex/init.lua is not changed: it ends with a return"},
		{"an open comment", "x = 1\n--[==[ ]] \n", "the comment on line 2 has no end"},
		{"an open string", "x = 'a\n", "the string on line 1 has no end"},
		{"an open long string", "x = [[a\n", "the string on line 1 has no end"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHome(t)
			h.write(h.Init, tt.init)
			want(t, h.install(), tt.said)
			h.is(h.Init, tt.init)
		})
	}
	h := newHome(t)
	h.write(h.Init, "f(function() if x then return end end)\nwhile x do return end\nrepeat return until x\n")
	want(t, h.install(), "added to")
	// The path of the program loads nothing.
	h = newHome(t)
	h.write(h.Init, "pane{ \"/opt/bin/rexiew\", \"~/bin/rexiew\", \"./rexiew\" }\n")
	want(t, h.install(), "added to")
}

func TestUninstallLeavesWhatItDidNotWrite(t *testing.T) {
	for _, init := range []string{
		"local r = require(\"rexiew\")\nr.setup{}\n",
		"local r = require(\"rexiew\").setup{}\n",
		"local r =\nrequire(\"rexiew\").setup{}\n",
		"x = 1 require(\"rexiew\").setup{}\n",
		"require(\"rexiew\").setup{} x = 1\n",
		"require(\"rexiew\").setup{}.x()\n",
		"require(\"rexiew\").setup{} --[[ a\n]]\n",
		"require(\"rexiew\").setup(\n",
		"require(\"rexiew\").setup\n",
		"plugin(\"rexiew\")\n",
		added + "pane(require(\"rexiew\").command())\n",
	} {
		h := newHome(t)
		h.write(h.Init, init)
		h.write(h.Module, moduleFor(testProgram))
		want(t, h.uninstall(), "! ~/.config/rex/init.lua is not changed: it uses rexiew on line ", "! ~/.config/rex/rexiew.lua stays")
		h.is(h.Init, init)
		h.is(h.Module, moduleFor(testProgram))
	}
	for init, after := range map[string]string{
		"if x then\n  require(\"rexiew\").setup({}); -- mine\nend\n": "if x then\nend\n",
		"f()\nrequire('rexiew').setup{}\nreturn 1\n":                 "f()\nreturn 1\n",
		"x = 1\n" + added + "y = 1\n" + added:                        "x = 1\ny = 1\n",
		"x = 1\nrequire(\"rexiew\").setup{}":                         "x = 1\n",
	} {
		h := newHome(t)
		h.write(h.Init, init)
		h.uninstall()
		h.is(h.Init, after)
	}
}

// Rex's settings can be split over several files that init.lua loads.
func TestUsedInAnotherFile(t *testing.T) {
	const init = "require(\"keys\")\n"
	for name, c := range map[string]struct {
		text string
		used bool
	}{
		"setup":      {"-- keys\nrequire(\"rexiew\").setup{ key = \"cmd+g\" }\n", true},
		"command":    {"\nlocal c = require 'rexiew'.command()\n", true},
		"plugin":     {"\nplugin(\"rexiew\")\n", true},
		"manager":    {"\nreturn { \"babarot/rexiew\" }\n", true},
		"broken":     {"\nlocal s = 'rexiew\n", true},
		"a comment":  {"\n-- rexiew comes later\n", false},
		"other code": {"\nrex.bind(\"cmd+g\", \"x\")\n", false},
	} {
		for _, place := range []string{"a file", "a folder", "a linked folder"} {
			t.Run(name+" in "+place, func(t *testing.T) {
				h := newHome(t)
				h.write(h.Init, init)
				dir := filepath.Dir(h.Init)
				keys := filepath.Join(dir, "keys.lua")
				switch place {
				case "a folder":
					keys = filepath.Join(dir, "my", "keys.lua")
				case "a linked folder":
					h.link(filepath.Join(dir, "my"), "dotfiles")
					keys = filepath.Join(h.dir, "dotfiles", "keys.lua")
					// A circle must end.
					h.link(filepath.Join(h.dir, "dotfiles", "back"), ".config/rex")
				}
				h.write(keys, c.text)

				said := h.install()
				if c.used {
					want(t, said, "keys.lua names rexiew on line 2", "init.lua is not changed")
					h.is(h.Init, init)
				} else {
					h.is(h.Init, init+added)
				}

				// The line may be there from before the other file was.
				h.write(h.Init, init+added)
				said = h.uninstall()
				h.is(h.Init, init)
				if c.used {
					want(t, said, "!", "keys.lua names rexiew on line 2")
					h.is(h.Module, moduleFor(testProgram))
				} else {
					h.is(h.Module, "")
				}
				h.is(keys, c.text)
			})
		}
	}
}

func TestCannotWrite(t *testing.T) {
	t.Run("init.lua", func(t *testing.T) {
		h := newHome(t)
		h.write(h.Init, "x = 1\n")
		h.seal(h.Init)
		want(t, h.install(), "! ~/.config/rex/init.lua is not changed: permission denied. Add this to it yourself:\n"+added)
		h.is(h.Init, "x = 1\n")
	})
	t.Run("init.lua of uninstall", func(t *testing.T) {
		h := newHome(t)
		h.install()
		h.seal(h.Init)
		want(t, h.uninstall(), "! ~/.config/rex/init.lua is not changed: permission denied. Take this out of it yourself:\n"+added, "rexiew.lua stays")
		h.is(h.Module, moduleFor(testProgram))
	})
	t.Run("the directory", func(t *testing.T) {
		h := newHome(t)
		h.write(h.Init, "x = 1\n")
		h.seal(filepath.Dir(h.Init))
		want(t, h.install(), "! ~/.config/rex/rexiew.lua is not written: its directory ", "with no module to load", "wrote ~/.config/rexiew/config.toml")
		h.is(h.Init, "x = 1\n")
	})
	t.Run("another rexiew.lua", func(t *testing.T) {
		h := newHome(t)
		h.write(h.Module, "return {}\n")
		want(t, h.install(), "! ~/.config/rex/rexiew.lua is not a file of rexiew")
		h.is(h.Module, "return {}\n")
		h.is(h.Init, "")
		want(t, h.uninstall(), "rexiew.lua is not a file of rexiew, and stays")
	})
	t.Run("a link to nothing", func(t *testing.T) {
		h := newHome(t)
		h.link(h.Init, "gone/init.lua")
		h.link(h.Config, "gone/config.toml")
		want(t, h.install(), "! ~/.config/rex/init.lua is not changed: it is a link to a file that is not there", added, "config.toml is there already")
	})
	t.Run("a directory", func(t *testing.T) {
		h := newHome(t)
		if err := os.MkdirAll(h.Init, 0o755); err != nil {
			t.Fatal(err)
		}
		want(t, h.install(), "it is not a regular file")
	})
}

func TestNix(t *testing.T) {
	t.Run("init.lua", func(t *testing.T) {
		h := newHome(t)
		init := h.link(h.Init, "store/init.lua")
		h.write(init, "x = 1\n")
		h.seal(init)
		want(t, h.install(), "wrote ~/.config/rex/rexiew.lua, which starts ", "! ~/.config/rex/init.lua is managed by Nix, so it is not changed. To the file your Nix configuration makes it from, add:\n"+added)
	})
	t.Run("all of it", func(t *testing.T) {
		h := newHome(t)
		init, module := h.link(h.Init, "store/init.lua"), h.link(h.Module, "store/rexiew.lua")
		h.write(init, added)
		h.write(module, moduleFor("/nix/store/x/bin/rexiew"))
		h.seal(init)
		h.seal(module)
		said := h.install()
		want(t, said, "rexiew.lua is managed by Nix, so it stays as it is, and starts the rexiew that your Nix configuration put in it", "loads rexiew already")
		if strings.Contains(said, "!") {
			t.Errorf("it said %s", said)
		}
		want(t, h.uninstall(), "! ~/.config/rex/init.lua is managed by Nix, so it is not changed. From the file your Nix configuration makes it from, take out:\n"+added)
	})
	t.Run("the directory", func(t *testing.T) {
		h := newHome(t)
		dir := h.link(filepath.Dir(h.Init), "store/rex")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		h.seal(dir)
		want(t, h.install(), "! ~/.config/rex/rexiew.lua is managed by Nix, so it is not written")
	})
}

func TestRexPaths(t *testing.T) {
	home, config, xdgConfig, root := "HOME", "/h/.config", "/x", ""
	if runtime.GOOS == "windows" {
		home, config, xdgConfig, root = "USERPROFILE", "/h/AppData/Roaming", "/h/AppData/Roaming", "C:"
	}
	for _, tt := range []struct {
		env        xdg.Env
		init, fail string
	}{
		{xdg.Env{"HOME=/h"}, config + "/rex/init.lua", ""},
		{xdg.Env{"HOME=/h", "XDG_CONFIG_HOME=/x"}, xdgConfig + "/rex/init.lua", ""},
		{xdg.Env{"HOME=/h", "XDG_CONFIG_HOME=x"}, config + "/rex/init.lua", ""},
		{xdg.Env{"HOME=/h", "REX_CONFIG=/r/my.lua"}, "/r/my.lua", ""},
		{xdg.Env{"HOME=/h", "REX_CONFIG=my.lua"}, "", "$REX_CONFIG"},
		{nil, "", home},
	} {
		var env xdg.Env
		for _, kv := range tt.env {
			kv = strings.Replace(kv, "HOME=/h", home+"=/h", 1)
			env = append(env, strings.Replace(kv, "=/", "="+root+"/", 1))
		}
		p, err := RexPaths(env)
		tt.init = filepath.FromSlash(root + tt.init)
		if tt.fail != "" {
			if err == nil || !strings.Contains(err.Error(), tt.fail) {
				t.Errorf("%q: %v", env, err)
			}
		} else if err != nil || filepath.FromSlash(p.Init) != tt.init || p.Module != filepath.Join(filepath.Dir(tt.init), "rexiew.lua") {
			t.Errorf("%q: %+v, %v", env, p, err)
		}
	}
}

func TestProgram(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string {
		if dir, ok := strings.CutSuffix(name, "/rexiew"); ok {
			name = dir + "/" + programName
		}
		return filepath.Join(root, name)
	}
	const list = string(os.PathListSeparator)
	h := home{t: t, dir: root}
	for _, f := range []string{"cellar/1/rexiew", "cellar/2/rexiew", "tmp/rexiew", "cache/go-build/ab/rexiew", "wrapped/." + programName + "-wrapped", "wrapped/rexiew"} {
		h.write(at(f), "")
	}
	h.link(at("bin/rexiew"), "cellar/1/"+programName)
	h.link(at("profile/rexiew"), "wrapped/"+programName)
	for _, tt := range []struct {
		name, exe, path string
		want, fail      string
	}{
		{"the link in PATH", "cellar/1/rexiew", at("none") + list + at("bin"), "bin/rexiew", ""},
		{"run by the link", "bin/rexiew", at("bin"), "bin/rexiew", ""},
		{"another version in PATH", "cellar/2/rexiew", at("bin"), "cellar/2/rexiew", ""},
		{"not in PATH", "cellar/1/rexiew", "", "cellar/1/rexiew", ""},
		{"a relative PATH", "cellar/1/rexiew", "bin" + list + ".", "cellar/1/rexiew", ""},
		{"a wrapper", "wrapped/." + programName + "-wrapped", at("profile"), "profile/rexiew", ""},
		{"a temporary build", "tmp/rexiew", at("bin"), "", "temporary build"},
		{"go run", "cache/go-build/ab/rexiew", at("bin"), "", "temporary build"},
		{"gone", "gone", "", "", "find the program"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := program(at(tt.exe), xdg.Env{"PATH=" + tt.path}, []string{"", at("tmp")}, nixStore)
			if tt.fail != "" {
				if err == nil || !strings.Contains(err.Error(), tt.fail) {
					t.Errorf("got %q, %v", got, err)
				}
			} else if err != nil || got != at(tt.want) {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
	// With the versions in the store of Nix, only a link from outside will do.
	store := at("cellar") + string(filepath.Separator)
	for _, tt := range []struct{ name, exe, path, want, fail string }{
		{"a profile", "cellar/1/rexiew", at("cellar/1") + list + at("bin"), "bin/rexiew", ""},
		{"a shell with the store in PATH", "cellar/1/rexiew", at("cellar/1"), "", "add rexiew to your Nix profile"},
		{"a newer one in PATH", "cellar/2/rexiew", at("bin"), "", "run " + at("bin/rexiew") + " install"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := program(at(tt.exe), xdg.Env{"PATH=" + tt.path}, nil, store)
			if tt.fail != "" {
				if err == nil || !strings.Contains(err.Error(), tt.fail) {
					t.Errorf("got %q, %v", got, err)
				}
			} else if err != nil || got != at(tt.want) {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
}

func TestModule(t *testing.T) {
	if strings.Count(moduleText, programMark) != 1 || !strings.HasPrefix(moduleText, moduleHead) {
		t.Error("the module has not one mark for the path, or another start")
	}
	if got, want := quote("a\"b\\c\n\x001é"), `"a\"b\\c\010\0001é"`; got != want {
		t.Errorf("quoted it is %s, want %s", got, want)
	}
}
