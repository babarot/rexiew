// Package app puts rexiew together: it reads the command line and the
// environment, opens the log, and passes down what each part needs. Nothing
// below it reads the environment, or keeps state in a package variable.
package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/version"
)

// LevelEnv names the environment variable that sets the log level; --debug
// wins over it.
const LevelEnv = "REXIEW_LOG_LEVEL"

const usage = `rexiew reviews diffs in a Rex pane and sends your comments to the coding
agent beside it.

Usage:
  rexiew [flags]
  rexiew config <command>
  rexiew install
  rexiew uninstall
  rexiew reply <ID>

Commands:
  config     check, show or edit the config file, and print what each setting
             does; see rexiew config --help
  install    add rexiew to Rex: a key that opens it, and its Lua module
  uninstall  take out of Rex what install added
  reply      for the agent: save its answer to a comment that it was sent,
             given on standard input; see rexiew reply --help

Flags:
`

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// Run runs rexiew with args, the command line without the program's name, in
// the environment env, and returns the exit code.
func Run(args, env []string, stdout, stderr io.Writer) int {
	return build{version: version.Version, released: version.IsRelease()}.run(args, env, stdout, stderr)
}

// build is what this rexiew was built as.
type build struct {
	version  string
	released bool
	// site and files stand in for GitHub in tests, as in release.Options.
	site, files string
}

// name is the version for the screen, with the commit when it is no release.
func (b build) name() string {
	if b.released {
		return "v" + b.version
	}
	return "v" + version.String()
}

// run is Run for a rexiew that was built as b.
func (b build) run(args, env []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rexiew", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usage)
		fs.PrintDefaults()
	}
	agent := fs.String("agent", "", "the Rex `block` of the agent rexiew is opened beside")
	debug := fs.Bool("debug", false, "log at debug level (also "+LevelEnv+"=debug)")
	showVersion := fs.Bool("version", false, "print the version")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *showVersion {
		fmt.Fprintln(stdout, "rexiew", version.String())
		return exitOK
	}
	if err := ready(env); err != nil {
		fmt.Fprintf(stderr, "rexiew: %v\n", err)
		return exitError
	}
	if fs.NArg() > 0 {
		switch args := fs.Args()[1:]; fs.Arg(0) {
		case "config":
			return runConfig(args, env, stdout, stderr)
		case "install":
			return runInstall(args, env, programPath, stdout, stderr)
		case "uninstall":
			return runUninstall(args, env, stdout, stderr)
		case "reply":
			return runReply(args, env, ".", os.Stdin, stdout, stderr)
		}
		fmt.Fprintf(stderr, "rexiew: unknown command %q\n", fs.Arg(0))
		return exitUsage
	}
	if err := b.start(env, startFlags{agent: *agent, debug: *debug}, stdout); err != nil {
		fmt.Fprintf(stderr, "rexiew: %s\n", text.Clean(err.Error()).Line())
		return exitError
	}
	return exitOK
}

// logLevel is the log level: debug wins, then the variable.
func logLevel(debug bool, env string) (slog.Level, error) {
	if debug {
		return slog.LevelDebug, nil
	}
	l, err := logging.ParseLevel(env)
	if err != nil {
		return l, fmt.Errorf("%s: %w", LevelEnv, err)
	}
	return l, nil
}
