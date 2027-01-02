package install

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// The key decides which pane it closes, so the module is run here and not
// only read. The interpreter is for the same version of Lua as Rex has, and
// being a Go package it is there wherever the tests run; it is no part of
// the rexiew that is built.
func TestToggle(t *testing.T) {
	name := `a "quoted" \ name`
	if runtime.GOOS == "windows" {
		name = "a 日本 & %PATH% name.exe"
	}
	bin := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(bin, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	// Every case starts a Lua of its own, so none sees what another left.
	start := func(t *testing.T) (*lua.LState, *lua.LTable) {
		state := t.TempDir()
		t.Setenv("XDG_STATE_HOME", state)
		l := lua.NewState()
		t.Cleanup(l.Close)
		l.SetGlobal("LOAD", l.NewFunction(func(l *lua.LState) int {
			if err := l.DoString(moduleFor(l.OptString(1, bin))); err != nil {
				l.RaiseError("%v", err)
			}
			return 1
		}))
		l.SetGlobal("MKDIR", l.NewFunction(func(l *lua.LState) int {
			if err := os.MkdirAll(l.CheckString(1), 0o700); err != nil {
				l.RaiseError("%v", err)
			}
			return 0
		}))
		l.SetGlobal("WRITE_KEPT", l.NewFunction(func(l *lua.LState) int {
			dir := filepath.Join(state, "rexiew")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				l.RaiseError("%v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, "toggle.json"), []byte(l.CheckString(1)), 0o600); err != nil {
				l.RaiseError("%v", err)
			}
			return 0
		}))
		l.SetGlobal("KEY", lua.LString(Key))
		f, err := l.LoadFile(filepath.Join("testdata", "toggle.lua"))
		if err != nil {
			t.Fatal(err)
		}
		if err := l.CallByParam(lua.P{Fn: f, NRet: 1, Protect: true}, lua.LString(bin)); err != nil {
			t.Fatal(err)
		}
		return l, l.CheckTable(-1)
	}
	var names []string
	_, cases := start(t)
	cases.ForEach(func(k, _ lua.LValue) { names = append(names, k.String()) })
	if len(names) == 0 {
		t.Fatal("there are no cases")
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			l, cases := start(t)
			if err := l.CallByParam(lua.P{Fn: cases.RawGetString(name), Protect: true}); err != nil {
				t.Error(err)
			}
		})
	}
}
