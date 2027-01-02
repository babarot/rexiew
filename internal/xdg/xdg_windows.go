package xdg

import (
	"errors"
	"path/filepath"
	"strings"
)

// SameName tells whether two names are of the same variable. PATH is Path more
// often than not.
func SameName(a, b string) bool { return strings.EqualFold(a, b) }

// Home is the home directory of the user, and empty when it is not known. HOME
// is set by some shells, at times to a path that only they understand.
func Home(env Env) string {
	if home := env.Get("HOME"); filepath.IsAbs(home) {
		return filepath.Clean(home)
	}
	return env.Get("USERPROFILE")
}

// TempDir is the directory for temporary files, and empty when it is not known.
func TempDir(env Env) string {
	for _, key := range []string{"TMP", "TEMP"} {
		if d := env.Get(key); filepath.IsAbs(d) {
			return d
		}
	}
	if d, err := inProfile(env, "LOCALAPPDATA", "Local"); err == nil {
		return filepath.Join(d, "Temp")
	}
	return ""
}

func stateHome(env Env) (string, error) { return inProfile(env, "LOCALAPPDATA", "Local") }

func configHome(env Env) (string, error) { return inProfile(env, "APPDATA", "Roaming") }

// inProfile is the directory that the variable key names, or else where it is by
// default.
func inProfile(env Env, key, dir string) (string, error) {
	if d := env.Get(key); filepath.IsAbs(d) {
		return d, nil
	}
	home := env.Get("USERPROFILE")
	if !filepath.IsAbs(home) {
		return "", errors.New("neither %" + key + "% nor %USERPROFILE% is set to an absolute path")
	}
	return filepath.Join(home, "AppData", dir), nil
}
