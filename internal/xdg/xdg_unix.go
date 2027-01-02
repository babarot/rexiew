//go:build unix

package xdg

import (
	"errors"
	"path/filepath"
)

// SameName tells whether two names are of the same variable.
func SameName(a, b string) bool { return a == b }

// Home is the home directory of the user, and empty when it is not known.
func Home(env Env) string { return env.Get("HOME") }

// TempDir is the directory for temporary files.
func TempDir(env Env) string {
	if d := env.Get("TMPDIR"); filepath.IsAbs(d) {
		return d
	}
	return "/tmp"
}

func stateHome(env Env) (string, error) { return inHome(env, ".local", "state") }

func configHome(env Env) (string, error) { return inHome(env, ".config") }

func inHome(env Env, dir ...string) (string, error) {
	home := Home(env)
	if !filepath.IsAbs(home) {
		return "", errors.New("$HOME is not set to an absolute path")
	}
	return filepath.Join(append([]string{home}, dir...)...), nil
}
