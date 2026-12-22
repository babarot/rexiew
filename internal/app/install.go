package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/install"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

const installUsage = `Usage:
  rexiew install

install adds rexiew to Rex. It writes rexiew.lua beside Rex's settings, adds a
line to init.lua that loads it, and writes an empty config.toml for rexiew when
there is none. It can be run again at any time: what you wrote in init.lua and
in config.toml stays. Rex's settings are $REX_CONFIG, or rex/init.lua in
$XDG_CONFIG_HOME or ~/.config.
`

const uninstallUsage = `Usage:
  rexiew uninstall

uninstall takes out of Rex what rexiew install added: the line in init.lua, and
rexiew.lua. config.toml goes too when it has no settings in it. What you wrote
yourself stays, and is named when Rex would not start without rexiew.lua.
`

// programPath is the path of this program to give to Rex.
func programPath(env xdg.Env) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find the program of rexiew: %w", err)
	}
	return install.Program(exe, env)
}

// runInstall is rexiew install. program finds the rexiew that Rex is to
// start; a test runs from a place it would not take.
func runInstall(args []string, env xdg.Env, program func(xdg.Env) (string, error), stdout, stderr io.Writer) int {
	paths, code, ok := installPaths("install", installUsage, args, env, stderr)
	if !ok {
		return code
	}
	bin, err := program(env)
	if err != nil {
		fmt.Fprintf(stderr, "rexiew: %v\n", err)
		return exitError
	}
	if !printSteps(install.Install(paths, bin, config.NewFile), stdout, stderr) {
		return exitError
	}
	fmt.Fprintf(stdout, "Rex starts %s\n", text.Name(bin))
	fmt.Fprintln(stdout, "\nNow run rex config reload. The key is shift+cmd+r, unless init.lua sets another.")
	return exitOK
}

// runUninstall is rexiew uninstall.
func runUninstall(args []string, env xdg.Env, stdout, stderr io.Writer) int {
	paths, code, ok := installPaths("uninstall", uninstallUsage, args, env, stderr)
	if !ok {
		return code
	}
	if !printSteps(install.Uninstall(paths, config.NewFile), stdout, stderr) {
		return exitError
	}
	fmt.Fprintln(stdout, "\nNow run rex config reload.")
	return exitOK
}

// installPaths reads the arguments of a command that takes none, and finds
// the files. When it is false the command ends with the exit code.
func installPaths(name, usage string, args []string, env xdg.Env, stderr io.Writer) (install.Paths, int, bool) {
	fs := flag.NewFlagSet("rexiew "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return install.Paths{}, exitOK, false
	} else if err != nil {
		return install.Paths{}, exitUsage, false
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "rexiew: %s takes no arguments; the key and the placement are set in init.lua\n", name)
		return install.Paths{}, exitUsage, false
	}
	paths, err := install.RexPaths(env)
	if err == nil {
		var dir string
		dir, err = xdg.ConfigDir(env)
		paths.Config = filepath.Join(dir, config.FileName)
	}
	if err != nil {
		fmt.Fprintf(stderr, "rexiew: %v\n", err)
		return install.Paths{}, exitError, false
	}
	return paths, exitOK, true
}

// printSteps prints what was done, and to stderr what was not. It is false
// when there is something left for the user to do.
func printSteps(steps []install.Step, stdout, stderr io.Writer) bool {
	ok := true
	for _, s := range steps {
		w := stdout
		if s.Failed {
			w, ok = stderr, false
			fmt.Fprint(w, "rexiew: ")
		}
		fmt.Fprintln(w, s.Text)
		for l := range strings.Lines(s.Show) {
			fmt.Fprintf(w, "    %s\n", strings.TrimSuffix(l, "\n"))
		}
	}
	return ok
}
