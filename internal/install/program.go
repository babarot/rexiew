package install

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

const programName = "rexiew"

// Program is the path to write into the module for the rexiew that runs from
// exe. The module outlives this version of rexiew, so the path has to be one
// that leads to the next version too.
//
// That is the rexiew in PATH that leads to exe: a package manager keeps a
// link there, in a profile of Nix or in the bin directory of Homebrew, and
// points it to each new version. exe itself may be the versioned file, which
// is removed some time after an update. Without a link in PATH it is exe,
// unless that is sure to go away, which is an error.
func Program(exe string, env xdg.Env) (string, error) {
	return program(exe, env, []string{env.Get("TMPDIR"), "/tmp", "/private/tmp", "/var/tmp", "/var/folders", "/private/var/folders"}, nixStore)
}

func program(exe string, env xdg.Env, temps []string, store string) (string, error) {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("find the program of rexiew: %w", err)
	}
	if isTemporary(real, temps) {
		return "", fmt.Errorf("%s is a temporary build, and Rex would not find it later; put rexiew where it can stay, as go install does, and run its rexiew install", text.Name(real))
	}
	other := ""
	for _, dir := range filepath.SplitList(env.Get("PATH")) {
		path := filepath.Join(dir, programName)
		if !filepath.IsAbs(dir) || strings.HasPrefix(path, store) {
			continue // a development shell of Nix has the store in PATH
		}
		to, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		if to == real || isWrapperOf(to, real) {
			return path, nil
		}
		if other == "" {
			other = path
		}
	}
	if !strings.HasPrefix(exe, store) {
		return exe, nil
	}
	if other != "" {
		return "", fmt.Errorf("%s goes away after an update of rexiew, and the rexiew in PATH is another one; run %s install", text.Name(exe), text.Name(other))
	}
	return "", fmt.Errorf("%s goes away after an update of rexiew; add rexiew to your Nix profile or configuration, and run rexiew install from there", text.Name(exe))
}

// isWrapperOf reports whether path is the script that Nix puts in the place
// of a program to set its environment, with the program beside it.
func isWrapperOf(path, program string) bool {
	return program == filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+"-wrapped")
}

// isTemporary reports whether path is in a directory for temporary files, or
// in Go's build cache, where go run puts what it runs.
func isTemporary(path string, temps []string) bool {
	for _, dir := range temps {
		if !filepath.IsAbs(dir) {
			continue
		}
		for _, d := range []string{dir, resolved(dir)} {
			if rel, err := filepath.Rel(d, path); err == nil && filepath.IsLocal(rel) {
				return true
			}
		}
	}
	return strings.Contains(path, string(filepath.Separator)+"go-build")
}

// resolved is dir after links, or dir when it is not there.
func resolved(dir string) string {
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		return d
	}
	return dir
}
