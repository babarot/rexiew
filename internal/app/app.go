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

	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/version"
	"github.com/babarot/rexiew/internal/xdg"
)

// LevelEnv names the environment variable that sets the log level; --debug
// wins over it.
const LevelEnv = "REXIEW_LOG_LEVEL"

const usage = `rexiew reviews diffs in a Rex pane and sends your comments to the coding
agent beside it.

Usage:
  rexiew [flags]
  rexiew config check [path]
  rexiew install
  rexiew uninstall

Commands:
  config check  print the mistakes in the config file, without starting
  install       add rexiew to Rex: a key that opens it, and its Lua module
  uninstall     take out of Rex what install added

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
	fs := flag.NewFlagSet("rexiew", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usage)
		fs.PrintDefaults()
	}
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
	if fs.NArg() > 0 {
		switch args := fs.Args()[1:]; fs.Arg(0) {
		case "config":
			return runConfig(args, env, stdout, stderr)
		case "install":
			return runInstall(args, env, programPath, stdout, stderr)
		case "uninstall":
			return runUninstall(args, env, stdout, stderr)
		}
		fmt.Fprintf(stderr, "rexiew: unknown command %q\n", fs.Arg(0))
		return exitUsage
	}
	if err := start(env, *debug); err != nil {
		fmt.Fprintf(stderr, "rexiew: %v\n", err)
		return exitError
	}
	return exitOK
}

// start opens the log and runs the screen.
func start(environ []string, debug bool) error {
	env := xdg.Env(environ)
	level, err := logLevel(debug, env.Get(LevelEnv))
	if err != nil {
		return err
	}
	dir, err := xdg.StateDir(env)
	if err != nil {
		return err
	}
	log, closer, err := logging.Open(logging.Options{Path: logging.Path(dir), Level: level})
	if err != nil {
		return fmt.Errorf("open the log file: %w", err)
	}
	defer func() { _ = closer.Close() }()
	log = log.With(logging.KeyRun, logging.NewID())
	log.Info("start", logging.KeyVersion, version.String())
	return errors.New("there is no screen yet; only --version works")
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
