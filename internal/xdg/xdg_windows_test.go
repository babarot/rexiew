package xdg

import "testing"

func TestDirs(t *testing.T) {
	user := Env{`USERPROFILE=C:\Users\a b`, `LOCALAPPDATA=C:\Users\a b\AppData\Local`, `APPDATA=D:\Roaming`}
	with := func(more ...string) Env { return append(append(Env{}, user...), more...) }
	for _, tt := range []struct {
		name                      string
		env                       Env
		state, config, home, temp string
	}{
		{"as Windows sets them", with(`TMP=C:\Temp`), `C:\Users\a b\AppData\Local\rexiew`, `D:\Roaming\rexiew`, `C:\Users\a b`, `C:\Temp`},
		{"in any case", Env{`UserProfile=C:\Users\a`, `LocalAppData=C:\L`, `AppData=C:\R`, `temp=C:\T`}, `C:\L\rexiew`, `C:\R\rexiew`, `C:\Users\a`, `C:\T`},
		{"only the profile", Env{`USERPROFILE=C:\Users\a`}, `C:\Users\a\AppData\Local\rexiew`, `C:\Users\a\AppData\Roaming\rexiew`, `C:\Users\a`, `C:\Users\a\AppData\Local\Temp`},
		{"the XDG variables", with(`XDG_STATE_HOME=C:\s`, `XDG_CONFIG_HOME=C:/c`), `C:\s\rexiew`, `C:\c\rexiew`, `C:\Users\a b`, `C:\Users\a b\AppData\Local\Temp`},
		{"a HOME of Git Bash", with(`HOME=/c/Users/a`, `XDG_STATE_HOME=/c/s`), `C:\Users\a b\AppData\Local\rexiew`, `D:\Roaming\rexiew`, `C:\Users\a b`, `C:\Users\a b\AppData\Local\Temp`},
		{"a HOME", with(`HOME=E:/home`), `C:\Users\a b\AppData\Local\rexiew`, `D:\Roaming\rexiew`, `E:\home`, `C:\Users\a b\AppData\Local\Temp`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			state, serr := StateDir(tt.env)
			config, cerr := ConfigDir(tt.env)
			if state != tt.state || config != tt.config || serr != nil || cerr != nil {
				t.Errorf("got %q and %q, %v, %v", state, config, serr, cerr)
			}
			if home, temp := Home(tt.env), TempDir(tt.env); home != tt.home || temp != tt.temp {
				t.Errorf("got %q and %q", home, temp)
			}
		})
	}
	for _, env := range []Env{nil, {`USERPROFILE=here`}} {
		if got, err := StateDir(env); err == nil {
			t.Errorf("StateDir(%q) = %q, want an error", env, got)
		}
	}
}
