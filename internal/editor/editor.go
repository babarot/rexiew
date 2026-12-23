// Package editor makes the command that opens a file at a line in the editor of
// the user.
//
// The editor is a command for sh, as $EDITOR is everywhere, and comes from the
// user alone. The name of the file comes from the repository under review, which
// can have any name in it: it goes in quoted, as a full path, so that neither
// the shell nor the editor takes it for something else.
package editor

import (
	"cmp"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ErrNone is the error of For when nothing names an editor.
var ErrNone = errors.New("no editor: set open.editor in config.toml, or $EDITOR")

var errNoProgram = errors.New("the editor names no program")

// Sources are what can name the editor. The first that is not empty does.
type Sources struct {
	// Setting is a command that can have {file} and {line} in it, as Check allows
	// them, or $REXIEW_FILE and $REXIEW_LINE.
	Setting string
	// Visual, Editor and Git are commands to put the file after.
	Visual, Editor, Git string
}

// Command is a command that opens a file.
type Command struct {
	Script string // for sh -c
	// Program is the first word of it, to see whether it is there.
	Program string
	// Window tells that the editor has a window of its own and does not need the
	// terminal.
	Window bool
	// Vars are for the environment of it: the file and the line, for a script
	// that is parsed by another shell once more.
	Vars [2]string
}

const (
	fileVar = "REXIEW_FILE"
	lineVar = "REXIEW_LINE"
)

// Exporting is the script with its variables and others set in itself, for
// where it does not get the environment it is to have.
func (c Command) Exporting(vars ...string) string {
	var b strings.Builder
	b.WriteString("export")
	for _, v := range append(c.Vars[:], vars...) {
		name, value, _ := strings.Cut(v, "=")
		b.WriteString(" " + name + "=" + quote(0, value))
	}
	return b.String() + "; " + c.Script
}

// For is the command that opens file, which is a full path, at line.
func For(s Sources, file string, line int) (Command, error) {
	if !filepath.IsAbs(file) {
		return Command{}, errors.New("not a full path: " + strconv.Quote(file))
	}
	line = max(line, 1)
	setting := strings.TrimSpace(s.Setting)
	command := cmp.Or(setting, strings.TrimSpace(s.Visual), strings.TrimSpace(s.Editor), strings.TrimSpace(s.Git))
	if command == "" {
		return Command{}, ErrNone
	}
	name, end := program(command)
	if name == "" {
		return Command{}, errNoProgram
	}
	if setting != "" {
		if err := Check(setting); err != nil {
			return Command{}, err
		}
	}
	if err := opensAnything(name); err != nil {
		return Command{}, err
	}
	c := Command{Program: name, Vars: [2]string{fileVar + "=" + file, lineVar + "=" + strconv.Itoa(line)}}
	if filepath.Base(name) == "open" && !namesApp(command[end:]) {
		// By itself it runs a file that is a program.
		command = command[:end] + " -t" + command[end:]
	}
	e := known(c.Program)
	c.Window = e.window || waits(command)
	if setting != "" && (strings.Contains(setting, "{file}") || strings.Contains(setting, "{line}") || strings.Contains(setting, fileVar)) {
		c.Script = fill(command, file, line)
		return c, nil
	}
	c.Script = command + " " + e.args(file, line)
	return c, nil
}

// fill puts the file and the line into a command. Inside of quotes the file is
// quoted for those: a quoted word there would end them, and the shell would run
// a $(…) in the name.
func fill(command, file string, line int) string {
	var b strings.Builder
	var open byte // the quote that is open, or 0
	named := strings.Contains(command, fileVar)
	for i := 0; i < len(command); i++ {
		c, rest := command[i], command[i:]
		switch {
		case strings.HasPrefix(rest, "{file}"):
			b.WriteString(quote(open, file))
			named = true
			i += len("{file}") - 1
		case strings.HasPrefix(rest, "{line}"):
			b.WriteString(strconv.Itoa(line))
			i += len("{line}") - 1
		case c == '\\' && open != '\'' && i+1 < len(command):
			b.WriteString(command[i : i+2])
			i++
		default:
			b.WriteByte(c)
			switch {
			case open == 0 && (c == '\'' || c == '"'):
				open = c
			case open == c:
				open = 0
			}
		}
	}
	if !named {
		b.WriteString(" " + quote(0, file))
	}
	return b.String()
}

// quote is s for sh, inside of the quote that is open.
func quote(open byte, s string) string {
	switch open {
	case '\'':
		return strings.ReplaceAll(s, "'", `'\''`)
	case '"':
		return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(s)
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// kind is how an editor is told of the line.
type kind uint8

const (
	plus   kind = iota // +42 file
	suffix             // file:42
	goTo               // -g file:42
	flag               // --line 42 file
	none               // file
)

type dialect struct {
	kind   kind
	window bool
}

func (d dialect) args(file string, line int) string {
	n := strconv.Itoa(line)
	switch d.kind {
	case suffix:
		return quote(0, file+":"+n)
	case goTo:
		return "-g " + quote(0, file+":"+n)
	case flag:
		return "--line " + n + " " + quote(0, file)
	case none:
		return quote(0, file)
	}
	return "+" + n + " " + quote(0, file)
}

// known is how the editor of that name works. One that is not known is taken
// to be of the terminal and to know +42, as nearly all of those do.
func known(program string) dialect {
	switch filepath.Base(program) {
	case "hx", "helix", "fresh":
		return dialect{suffix, false}
	case "mvim", "gvim", "bbedit", "gedit":
		return dialect{plus, true}
	case "code", "code-insiders", "codium", "vscodium", "cursor", "windsurf", "positron":
		return dialect{goTo, true}
	case "subl", "sublime_text", "zed", "zeditor", "zedit":
		return dialect{suffix, true}
	case "mate", "kate", "xed", "idea", "pycharm", "webstorm", "goland", "clion", "phpstorm", "rubymine", "rider",
		"datagrip", "rustrover", "fleet":
		return dialect{flag, true}
	case "open":
		return dialect{none, true}
	}
	return dialect{plus, false}
}

// waits reports whether a command has the flag by which an editor with a window
// keeps the program that called it waiting.
func waits(command string) bool {
	words := strings.Fields(command)
	return slices.Contains(words, "--wait") || slices.Contains(words, "--block")
}

// program is the program that a command runs, without quotes around it, and
// where its name ends: the first word that sets no variable.
func program(command string) (string, int) {
	for rest := command; ; {
		rest = strings.TrimLeft(rest, " \t")
		at := len(command) - len(rest)
		if q := rest[:min(len(rest), 1)]; q == `"` || q == "'" {
			word, _, _ := strings.Cut(rest[1:], q)
			return word, min(at+len(word)+2, len(command))
		}
		word, after, more := strings.Cut(rest, " ")
		name, _, sets := strings.Cut(word, "=")
		if !sets || !more || strings.ContainsAny(name, "/'\"") || name == "" {
			return word, at + len(word)
		}
		rest = after
	}
}
