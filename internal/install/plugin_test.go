package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// A plugin manager loads rex/rexiew.lua from a checkout, which has the module
// with its mark and, once it is built, the program.
func TestPluginModule(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the plugin manager builds with sh, and is not for Windows")
	}
	// start gives the module as PLUGIN and the checkout as DIR, with a made-up
	// Rex that keeps what is defined and bound.
	start := func(t *testing.T, built bool) (*lua.LState, string) {
		dir := filepath.Join(t.TempDir(), "a \"quoted\" \\ \u200b name")
		module := filepath.Join(dir, "internal", "install", "rexiew.lua")
		if err := os.MkdirAll(filepath.Dir(module), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(module, []byte(moduleText), 0o600); err != nil {
			t.Fatal(err)
		}
		program := filepath.Join(dir, "rexiew")
		if built {
			if err := os.WriteFile(program, nil, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		l := lua.NewState()
		t.Cleanup(l.Close)
		if err := l.DoString(`
			ACTIONS, BOUND = {}, {}
			rex = {
				action = function(a) ACTIONS[a.name] = a end,
				bind = function(key, name) BOUND[key] = name end,
				log = function(_, message) error(message, 0) end,
			}`); err != nil {
			t.Fatal(err)
		}
		if err := l.DoFile(filepath.Join("..", "..", "rex", "rexiew.lua")); err != nil {
			t.Fatal(err)
		}
		l.SetGlobal("PLUGIN", l.Get(-1))
		l.SetGlobal("DIR", lua.LString(dir))
		return l, program
	}

	t.Run("setup defines the action and passes the settings on", func(t *testing.T) {
		l, _ := start(t, true)
		if err := l.DoString(`
			PLUGIN.setup({ key = "cmd+e" }, { dir = DIR })
			assert(ACTIONS.rexiew_toggle, "there is no action")
			assert(BOUND["cmd+e"] == "rexiew_toggle", "the key is not bound")
			assert(not BOUND["shift+cmd+r"], "the default key is bound")`); err != nil {
			t.Error(err)
		}
	})

	t.Run("setup without settings has the defaults", func(t *testing.T) {
		l, _ := start(t, true)
		if err := l.DoString(`
			PLUGIN.setup(nil, { dir = DIR })
			assert(BOUND["shift+cmd+r"] == "rexiew_toggle", "the key is not bound")`); err != nil {
			t.Error(err)
		}
	})

	t.Run("command looks for the program of the checkout first", func(t *testing.T) {
		l, program := start(t, true)
		if err := l.DoString(`
			PLUGIN.setup(nil, { dir = DIR })
			local command = PLUGIN.command()
			assert(#command == 4, "there are arguments")
			return command[4]`); err != nil {
			t.Fatal(err)
		}
		if got := l.Get(-1).String(); got != program {
			t.Errorf("the program is %q, want %q", got, program)
		}
	})

	// Such a line can be left in init.lua, where an error would take all of it.
	t.Run("setup from init.lua is only logged", func(t *testing.T) {
		l, _ := start(t, true)
		if err := l.DoString(`
			local logged = {}
			rex.log = function(level, message) logged[#logged + 1] = level .. " " .. message end
			PLUGIN.setup{}
			assert(not next(ACTIONS), "an action is defined")
			PLUGIN.setup({ key = "cmd+e" }, { dir = DIR })
			PLUGIN.setup{}
			assert(BOUND["cmd+e"] and not BOUND["shift+cmd+r"], "the settings are not kept")
			assert(#logged == 2 and logged[1]:find("^error rexiew: setup in init.lua is ignored"), logged[1])`); err != nil {
			t.Error(err)
		}
	})

	for _, tt := range []struct {
		name, call string
		built      bool
		want       string
	}{
		{"setup without a directory", `PLUGIN.setup({}, {})`, true, "no directory of the checkout"},
		{"setup without the program", `PLUGIN.setup({}, { dir = DIR })`, false, "run go build -trimpath -o rexiew ."},
		{"command before setup", `PLUGIN.command()`, true, "before the plugin manager has set rexiew up"},
		{"command after a failed setup", `pcall(PLUGIN.setup, {}, { dir = DIR }); PLUGIN.command()`, false, "there is no program at"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, _ := start(t, tt.built)
			if err := l.DoString(tt.call); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("the error is %v, want one with %q", err, tt.want)
			}
			if err := l.DoString(`assert(not next(ACTIONS), "an action is defined")`); err != nil {
				t.Error(err)
			}
		})
	}
}
