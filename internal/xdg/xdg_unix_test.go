//go:build unix

package xdg

import "testing"

func TestStateDir(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  Env
		want string
	}{
		{"the variable", Env{"HOME=/home/a", "XDG_STATE_HOME=/state"}, "/state/rexiew"},
		{"not set", Env{"HOME=/home/a"}, "/home/a/.local/state/rexiew"},
		{"empty", Env{"HOME=/home/a", "XDG_STATE_HOME="}, "/home/a/.local/state/rexiew"},
		{"relative", Env{"HOME=/home/a", "XDG_STATE_HOME=state"}, "/home/a/.local/state/rexiew"},
		{"set twice", Env{"XDG_STATE_HOME=/old", "XDG_STATE_HOME=/new"}, "/new/rexiew"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := StateDir(tt.env)
			if err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestConfigDir(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  Env
		want string
	}{
		{"the variable", Env{"HOME=/home/a", "XDG_CONFIG_HOME=/config"}, "/config/rexiew"},
		{"not set", Env{"HOME=/home/a", "XDG_STATE_HOME=/state"}, "/home/a/.config/rexiew"},
		{"relative", Env{"HOME=/home/a", "XDG_CONFIG_HOME=config"}, "/home/a/.config/rexiew"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ConfigDir(tt.env)
			if err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
	if got, err := ConfigDir(nil); err == nil {
		t.Errorf("without a home it is %q, want an error", got)
	}
}

// Without a home, a file must not end up in the repository under review.
func TestStateDirWithoutHome(t *testing.T) {
	for _, env := range []Env{nil, {"HOME="}, {"HOME=here"}} {
		if got, err := StateDir(env); err == nil {
			t.Errorf("StateDir(%q) = %q, want an error", env, got)
		}
	}
}

func TestConfigHome(t *testing.T) {
	for env, want := range map[string]string{"XDG_CONFIG_HOME=/config": "/config", "XDG_CONFIG_HOME=config": "/home/a/.config"} {
		if got, err := ConfigHome(Env{"HOME=/home/a", env}); err != nil || got != want {
			t.Errorf("with %s it is %q, %v; want %q", env, got, err, want)
		}
	}
}
