package app

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/editor"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

const configUsage = `Usage:
  rexiew config check [path]
  rexiew config show [--diff]
  rexiew config edit
  rexiew config init
  rexiew config reference [name]
  rexiew config schema

check      prints the mistakes in the config file, or in the file at path, with
           the line each is on, and exits 1 when there is one
show       prints the settings in effect as a config file, or with --diff only
           those that differ from the defaults
edit       opens the config file in $VISUAL, $EDITOR or open.editor, and checks
           it when the editor has closed
init       writes a config file with no settings in it, unless there is one
reference  prints what each setting does and its default, or those of a table
           or of one setting, as in reference diff or reference diff.view
schema     prints the JSON Schema of the config file, for editors

The config file is $XDG_CONFIG_HOME/rexiew/config.toml, or
~/.config/rexiew/config.toml.
`

// runConfig is rexiew config, with args after it.
func runConfig(args, env []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rexiew config", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, configUsage) }
	diff := fs.Bool("diff", false, "only what differs from the defaults")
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
	if len(words) == 0 {
		fmt.Fprint(stderr, "rexiew config needs a command\n\n", configUsage)
		return exitUsage
	}
	name, words := words[0], words[1:]
	arg := "" // what the one word after a command is
	switch name {
	case "check":
		arg = "path"
	case "reference":
		arg = "name"
	case "show", "edit", "init", "schema":
	default:
		fmt.Fprintf(stderr, "rexiew: unknown command \"config %s\"; there are check, show, edit, init, reference and schema\n", text.Name(name))
		return exitUsage
	}
	switch {
	case arg == "" && len(words) > 0:
		fmt.Fprintf(stderr, "rexiew: config %s takes no arguments\n", name)
		return exitUsage
	case len(words) > 1:
		fmt.Fprintf(stderr, "rexiew: config %s takes one %s\n", name, arg)
		return exitUsage
	case *diff && name != "show":
		fmt.Fprintln(stderr, "rexiew: --diff is only for config show")
		return exitUsage
	}

	// These need no config file, and so no home.
	switch {
	case name == "schema":
		_, _ = stdout.Write(config.Schema())
		return exitOK
	case name == "reference":
		return configReference(strings.Join(words, ""), stdout, stderr)
	case name == "check" && len(words) == 1:
		return checkConfig(words[0], true, stdout, stderr)
	}
	dir, err := xdg.ConfigDir(env)
	if err != nil {
		fmt.Fprintf(stderr, "rexiew: %v\n", err)
		return exitError
	}
	path := filepath.Join(dir, config.FileName)
	switch name {
	case "show":
		return showConfig(path, *diff, stdout, stderr)
	case "init":
		return initConfig(path, stdout, stderr)
	case "edit":
		return editConfig(path, env, stdout, stderr)
	}
	return checkConfig(path, false, stdout, stderr)
}

func configReference(name string, stdout, stderr io.Writer) int {
	s, err := config.Reference(name)
	if err != nil {
		fmt.Fprintf(stderr, "rexiew: %s\n", text.Clean(err.Error()).Line())
		return exitError
	}
	fmt.Fprint(stdout, s)
	return exitOK
}

// showConfig prints the settings that rexiew would start with. A file with a
// mistake is an exit code of 1 all the same, so that a script does not take
// what is left of it for the whole.
func showConfig(path string, diff bool, stdout, stderr io.Writer) int {
	f := config.Load(path)
	s := config.Show(f.Settings, diff)
	fmt.Fprint(stdout, s)
	if s == "" {
		fmt.Fprintln(stderr, "every setting is at its default")
	}
	if n := f.Problems.Errors(); n > 0 {
		fmt.Fprintf(stderr, "rexiew: %s has %s, and what is wrong is not used; see rexiew config check\n", text.Name(path), count(n, "error"))
		return exitError
	}
	return exitOK
}

func initConfig(path string, stdout, stderr io.Writer) int {
	wrote, err := config.Init(path)
	switch {
	case err != nil:
		fmt.Fprintf(stderr, "rexiew: %s is not written: %v\n", text.Name(path), err)
		return exitError
	case wrote:
		fmt.Fprintf(stdout, "wrote %s, with no settings in it yet\n", text.Name(path))
	default:
		fmt.Fprintf(stdout, "%s is there already, and is not changed\n", text.Name(path))
	}
	return exitOK
}

// editConfig opens the config file in the editor of the user, making it first
// when there is none, and checks it afterwards.
func editConfig(path string, env xdg.Env, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "rexiew: %s\n", text.Clean(err.Error()).Line())
		return exitError
	}
	if errNoEditor != nil {
		return fail(fmt.Errorf("%w; the file is %s", errNoEditor, text.Name(path)))
	}
	// open.editor comes last, other than for the files under review: it is for
	// going to a line, and often one that does not wait for the file to close.
	s := editor.Sources{Visual: env.Get("VISUAL"), Editor: env.Get("EDITOR")}
	if strings.TrimSpace(s.Visual+s.Editor) == "" {
		s.Setting = config.Load(path).Settings.Open.Editor
	}
	c, err := editor.For(s, path, 1)
	if err != nil {
		return fail(err)
	}
	e := editors{env: env}
	if err := e.installed(c.Program); err != nil {
		return fail(err)
	}
	if wrote, err := config.Init(path); err != nil {
		return fail(fmt.Errorf("%s is not written: %w", path, err))
	} else if wrote {
		fmt.Fprintf(stdout, "wrote %s\n", text.Name(path))
	}
	before, _ := os.ReadFile(path) // a file that cannot be read is told of by the check

	// An interrupt in the editor is for the editor alone.
	var lent lease
	ctx, stop := untilSignal(&lent)
	defer stop()
	t := &lentTerminal{run.InTerminal(ctx, run.Cmd{
		Name: "/bin/sh", Args: []string{"-c", c.Script}, Dir: filepath.Dir(path), Env: append(e.environ(), c.Vars[:]...), What: c.Program,
	}), &lent}
	t.SetStdin(os.Stdin)
	t.SetStdout(stdout)
	t.SetStderr(stderr)
	if err := t.Run(); err != nil {
		return fail(err)
	}
	code := checkConfig(path, false, stdout, stderr)
	if after, _ := os.ReadFile(path); c.Window && bytes.Equal(before, after) {
		// Most editors with a window end their command at once. This cannot be
		// told from one that was closed without a change.
		fmt.Fprintf(stdout, "if %s is still open, run rexiew config check after saving\n", text.Name(filepath.Base(c.Program)))
	}
	return code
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
