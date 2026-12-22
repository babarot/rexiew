package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

const configUsage = `Usage:
  rexiew config check [path]

check prints the mistakes in the config file, or in the file at path, with the
line each is on, and exits 1 when there is one. The config file is
$XDG_CONFIG_HOME/rexiew/config.toml, or ~/.config/rexiew/config.toml.
`

// runConfig is rexiew config, with args after it.
func runConfig(args, env []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rexiew config", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, configUsage) }
	var words []string
	for { // flags may come before and after the words, as in config check --help
		if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
			return exitOK
		} else if err != nil {
			return exitUsage
		}
		if fs.NArg() == 0 {
			break
		}
		words, args = append(words, fs.Arg(0)), fs.Args()[1:]
	}
	switch {
	case len(words) == 0:
		fmt.Fprint(stderr, "rexiew config needs a command\n\n", configUsage)
		return exitUsage
	case words[0] != "check":
		fmt.Fprintf(stderr, "rexiew: unknown command \"config %s\"; there is only config check\n", text.Name(words[0]))
		return exitUsage
	case len(words) > 2:
		fmt.Fprintln(stderr, "rexiew: config check takes one path")
		return exitUsage
	case len(words) == 2:
		return checkConfig(words[1], true, stdout, stderr)
	}
	dir, err := xdg.ConfigDir(env)
	if err != nil {
		fmt.Fprintf(stderr, "rexiew: %v\n", err)
		return exitError
	}
	return checkConfig(filepath.Join(dir, config.FileName), false, stdout, stderr)
}

// checkConfig prints what is wrong with the config file at path. The file
// need not be there, unless it was asked for by name.
func checkConfig(path string, named bool, stdout, stderr io.Writer) int {
	f, shown := config.Load(path), text.Name(path).String()
	switch {
	case f.Missing && named:
		fmt.Fprintf(stderr, "rexiew: %s is not there\n", shown)
		return exitError
	case f.Missing:
		fmt.Fprintf(stdout, "%s is not there, so the defaults are used\n", shown)
		return exitOK
	case len(f.Problems) == 0:
		fmt.Fprintf(stdout, "%s has no mistakes\n", shown)
		return exitOK
	}
	for _, p := range f.Problems {
		fmt.Fprintln(stdout, problemText(shown, p))
	}
	errs := f.Problems.Errors()
	fmt.Fprintf(stdout, "%s, %s\n", count(errs, "error"), count(len(f.Problems)-errs, "warning"))
	if errs > 0 {
		return exitError
	}
	return exitOK
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// problemText is a problem with its place, as compilers write it, and the
// line with the mistake marked:
//
//	config.toml:2:8: diff.view: must be one of unified, split, not "both"
//	  |
//	2 | view = "both"
//	  |        ^^^^^^
func problemText(path string, p config.Problem) string {
	message := text.Clean(p.Message()).Line().String()
	if p.Warning {
		message = "warning: " + message
	}
	if p.Line == 0 {
		return path + ": " + message + "\n"
	}
	// The mark is placed by characters. It is off after wide ones, which a
	// line of settings seldom has before its mistake.
	start := min(max(p.Column-1, 0), len(p.Source))
	end := min(start+p.Width, len(p.Source))
	shown := func(s string) int { return utf8.RuneCountInString(text.Code(s).String()) }
	var b strings.Builder
	fmt.Fprintf(&b, "%s:%d:%d: %s\n", path, p.Line, p.Column, message)
	num := fmt.Sprint(p.Line)
	gutter := strings.Repeat(" ", len(num))
	fmt.Fprintf(&b, "%s |\n%s | %s\n", gutter, num, text.Code(p.Source))
	fmt.Fprintf(&b, "%s | %s%s\n", gutter, strings.Repeat(" ", shown(p.Source[:start])), strings.Repeat("^", max(1, shown(p.Source[start:end]))))
	return b.String()
}
