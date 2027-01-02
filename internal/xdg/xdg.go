// Package xdg tells where rexiew keeps its files, by the XDG base directory
// variables of the environment it is given.
package xdg

import (
	"path/filepath"
	"slices"
	"strings"
)

const dir = "rexiew"

// Env is an environment, as os.Environ gives it. It is read once, in main,
// and passed down, so that a test can give one of its own.
type Env []string

// Get is the value of the variable named key, the last one set winning as it
// does for a program started with this environment, and empty when none is.
func (e Env) Get(key string) string {
	for _, kv := range slices.Backward(e) {
		if name, v, ok := strings.Cut(kv, "="); ok && SameName(name, key) {
			return v
		}
	}
	return ""
}

// StateDir is where rexiew keeps what it remembers and its log:
// $XDG_STATE_HOME/rexiew, or ~/.local/state/rexiew, which is
// %LocalAppData%\rexiew on Windows.
func StateDir(env Env) (string, error) {
	return under(env, "XDG_STATE_HOME", stateHome)
}

// ConfigDir is where the user's settings are: $XDG_CONFIG_HOME/rexiew, or
// ~/.config/rexiew, which is %AppData%\rexiew on Windows.
func ConfigDir(env Env) (string, error) {
	return under(env, "XDG_CONFIG_HOME", configHome)
}

// ConfigHome is where every program has its settings: $XDG_CONFIG_HOME, or
// ~/.config, which is %AppData% on Windows.
func ConfigHome(env Env) (string, error) {
	return base(env, "XDG_CONFIG_HOME", configHome)
}

// under is rexiew's directory in the base directory.
func under(env Env, key string, def func(Env) (string, error)) (string, error) {
	d, err := base(env, key, def)
	if err != nil {
		return "", err
	}
	return filepath.Join(d, dir), nil
}

// base is the directory the variable names, or the default of the system. The XDG specification has a relative path in the variable
// ignored.
func base(env Env, key string, def func(Env) (string, error)) (string, error) {
	if d := env.Get(key); filepath.IsAbs(d) {
		return d, nil
	}
	return def(env)
}
