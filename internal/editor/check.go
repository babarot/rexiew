package editor

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
)

const twiceWords = `{file} works alone or as "{file}:{line}" only, as the name of a file can run as code elsewhere: `

const tmuxWords = `tmux split-window -e REXIEW_FILE={file} -e REXIEW_LINE={line} '…' with "$REXIEW_FILE" inside`

var (
	errTwice     = errors.New(twiceWords + `inside of '…' use "$REXIEW_FILE" and "$REXIEW_LINE"`)
	errTwiceTmux = errors.New(twiceWords + "use " + tmuxWords)
	errEval      = errors.New(`eval reads the name of a file as code: leave it out, or give it one word in '…' with "$REXIEW_FILE" in quotes inside`)
	errBare      = errors.New(`the name of a file can have spaces in it: put "$REXIEW_FILE" in quotes`)
	errTmux      = errors.New("a pane of tmux does not get the environment by itself: use " + tmuxWords)
)

// Check is the mistake in a setting, if any: mostly a place where a shell would
// read the name of a file as code, in the ways it knows. The line is a number, and
// can stand anywhere.
//
// Quoting the name is right for one shell only. A word with other things in it,
// as in sh -c "vi {file}", can be a script for the next one, so the word of a
// placeholder has nothing in it that means something to a shell.
func Check(setting string) error {
	name, _ := program(setting)
	if name == "" {
		return errNoProgram
	}
	if err := opensAnything(name); err != nil {
		return err
	}
	r := read(setting, false)
	if r.evaled {
		return errEval
	}
	appended := !r.filled && !strings.Contains(setting, fileVar)
	if r.twice || r.filled && (r.unquoted || r.evals) || appended && r.evals {
		if filepath.Base(name) == "tmux" {
			return errTwiceTmux
		}
		return errTwice
	}
	if r.bare {
		return errBare
	}
	if filepath.Base(name) == "tmux" && strings.Contains(setting, fileVar) && !strings.Contains(setting, " -e") {
		return errTmux
	}
	return nil
}

// reading is what there is in a script.
type reading struct {
	filled   bool // there is a {file}
	twice    bool // a shell reads the name of the file once more
	evaled   bool // an eval does so
	bare     bool // the shell splits the name of the file at its spaces
	unquoted bool // there is a part in which quotes do not help
	evals    bool // a shell reads the rest once more, with a file put at its end
}

// part is a script, or one in it that has quotes of its own: a (…), $(…) or `…`.
type part struct {
	closer byte   // what ends it, or 0
	sub    bool   // what it gives is put in: it is no (…)
	open   byte   // the quote that is open, or 0
	word   string // the word so far as a program gets it, without the file
	quoted bool   // the word has a quote, a backslash or a $(…)
	named  bool   // the word has the file in it
	odd    bool   // the word has something that a shell reads
	script bool   // the word comes after a -c
	eval   bool   // the command is an eval
	names  bool   // a word before has the file in it
}

// read goes through a script as a shell does. Inner tells that it is a word of
// another. As it can be more than the command of an editor, only what comes
// after a -c is taken for a script in it.
func read(script string, inner bool) reading {
	var (
		r     reading
		outer []part // those that p is in
		p     part
	)
	end := func() { // of the word
		p.eval = p.eval || p.word == "eval"
		r.evals = r.evals || p.eval
		r.twice = r.twice || p.named && p.odd && (p.script || !inner)
		r.evaled = r.evaled || p.named && p.eval
		if p.quoted && strings.Contains(p.word, fileVar) {
			// It can be a script for another shell, and is shorter than this one
			in := read(p.word, true)
			r.twice, r.evaled, r.bare = r.twice || in.twice, r.evaled || in.evaled, r.bare || in.bare
		}
		p.names = p.names || p.named
		if p.word != "" || p.named {
			p.script = len(p.word) > 1 && p.word[0] == '-' && p.word[1] != '-' && strings.HasSuffix(p.word, "c")
		}
		p.word, p.quoted, p.named, p.odd = "", false, false, false
	}
	enter := func(closer byte, sub bool) {
		p.odd = p.odd || p.open != 0 || p.named || closer == '`'
		outer, p = append(outer, p), part{closer: closer, sub: sub}
	}
	leave := func() {
		end()
		names := p.names
		p, outer = outer[len(outer)-1], outer[:len(outer)-1]
		p.named = p.named || names // what it gives can be the name
	}
	for i := 0; i < len(script); i++ {
		c, rest := script[i], script[i:]
		if strings.HasPrefix(rest, "{file}") {
			r.filled, p.named = true, true
			i += len("{file}") - 1
			continue
		}
		if n := numeral(rest, p.open); n > 0 {
			p.word += "0"
			i += n - 1
			continue
		}
		if n := variable(rest); n > 0 && p.open != '\'' {
			p.named = true
			r.bare = r.bare || p.open == 0 && !strings.HasPrefix(rest, "${"+lineVar)
			i += n - 1
			continue
		}
		if c == '`' && slices.ContainsFunc(append(outer, p), func(p part) bool { return p.closer == '`' }) {
			// The next one ends it, whatever is open in it
			for ended := false; !ended; {
				ended = p.closer == '`'
				leave()
			}
			p.quoted = true
			continue
		}
		if p.open != '\'' {
			r.unquoted = r.unquoted || c == '`' || slices.ContainsFunc([]string{"$(", "<<", "(("}, func(s string) bool { return strings.HasPrefix(rest, s) }) ||
				p.open == 0 && c == '#' && p.word == "" && !p.named && !p.quoted
		}
		switch {
		case p.open == c && c != 0:
			p.open = 0
		case p.open == 0 && c == p.closer && c != 0:
			sub := p.sub
			leave()
			if sub {
				p.quoted = true
			} else {
				end()
				p.eval = false
			}
		case p.open == 0 && (c == '\'' || c == '"'):
			p.open, p.quoted = c, true
		case p.open != '\'' && strings.HasPrefix(rest, "$("):
			enter(')', true)
			i++
		case p.open != '\'' && c == '`':
			enter('`', true)
		case p.open == 0 && strings.IndexByte(" \t\n;|&<>()", c) >= 0:
			end()
			if separates(script, i) {
				p.eval = false
			}
			if c == '(' {
				enter(')', false)
			}
		case c == '\\' && p.open != '\'':
			p.odd, p.quoted = true, true
			if p.open == 0 || i+1 < len(script) && strings.IndexByte("$`\"\\\n", script[i+1]) >= 0 {
				i++ // it stands for the next one
			}
			if i < len(script) && script[i] != '\n' {
				p.word += script[i : i+1]
			}
		default:
			p.odd = p.odd || !plain(c)
			p.word += script[i : i+1]
		}
	}
	for len(outer) > 0 {
		leave()
	}
	end()
	return r
}

// separates reports whether another command begins after the character at i,
// which ends a word. In 2>&1 and >| it is a part of the redirection.
func separates(script string, i int) bool {
	switch script[i] {
	case '\n', ';', '(', ')':
		return true
	case '&', '|':
		return i == 0 || script[i-1] != '>' && script[i-1] != '<'
	}
	return false
}

// numeral is how long the use of the line is that s begins with.
func numeral(s string, open byte) int {
	for _, use := range []string{"{line}", "$" + lineVar, "${" + lineVar + "}"} {
		if strings.HasPrefix(s, use) && (use[0] == '{' || open != '\'') {
			return len(use)
		}
	}
	return 0
}

// variable is how long the use of a variable is that s begins with. With an
// operator, as in ${X:-…}, it is up to that, which no word can have in it.
func variable(s string) int {
	for _, use := range []string{"$" + fileVar, "${" + fileVar + "}", "${" + fileVar, "${" + lineVar} {
		if strings.HasPrefix(s, use) {
			return len(use)
		}
	}
	return 0
}

// plain reports whether c is nothing but itself to a shell.
func plain(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("_@%+=:,./-", c) >= 0
}

// opensAnything is an error for a program that opens a file with whatever is
// set for its kind, and so can run it.
func opensAnything(program string) error {
	switch name := filepath.Base(program); name {
	case "xdg-open", "gnome-open", "kde-open", "kde-open5", "exo-open":
		return errors.New(name + " is no editor, and can run the file: name the editor itself")
	}
	return nil
}

// namesApp reports whether the arguments of open say which application gets the
// file: -a, -b, -t for the text editor and -e for TextEdit, or -R, which only
// shows it in the Finder.
func namesApp(args string) bool {
	return slices.ContainsFunc(strings.Fields(args), func(w string) bool {
		return len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.ContainsAny(w, "abteR")
	})
}
