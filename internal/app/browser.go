package app

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

// browser opens addresses with the command of the config file, or else with the
// one of the system. In Rex that is rex open: the user can look at the terminal
// from another computer, where a browser that starts on this one is of no use.
//
// The command is not stopped when rexiew ends. It can be the browser itself,
// with all that the user has open in it.
type browser struct {
	env     xdg.Env
	command func() string // it can change while rexiew runs
	// patience is how long the command has to fail before it counts as done. A
	// browser can stay in the foreground until it is closed.
	patience time.Duration
}

func newBrowser(environ []string, command func() string) *browser {
	return &browser{env: xdg.Env(environ), command: command, patience: 3 * time.Second}
}

// Open runs the command with url, and tells when it failed. The address is never
// read by a shell.
func (b *browser) Open(ctx context.Context, url forge.Link) error {
	words := b.words(runtime.GOOS, url.String())
	err := run.Start(ctx, run.Cmd{Name: words[0], Args: words[1:], Env: b.env}, b.patience)
	if errors.Is(err, run.ErrNotFound) {
		return errors.New(words[0] + " is not installed")
	}
	return err
}

// words is the command to run, with its arguments.
func (b *browser) words(system, url string) []string {
	if command := b.command(); command != "" {
		words := splitWords(command)
		for i := range words {
			words[i] = strings.ReplaceAll(words[i], "{url}", url)
		}
		if !strings.Contains(command, "{url}") {
			words = append(words, url)
		}
		return words
	}
	if b.env.Get("REX_BLOCK") != "" {
		if _, err := run.LookPath(b.env, "rex"); err == nil {
			return []string{"rex", "open", url}
		}
	}
	switch system {
	case "darwin":
		return []string{"open", url}
	case "windows":
		// Not start, which is a part of cmd and reads the & of an address.
		return []string{"rundll32", "url.dll,FileProtocolHandler", url}
	}
	return []string{"xdg-open", url}
}

// splitWords splits a command at its spaces, but for those in quotes.
func splitWords(command string) []string {
	var out []string
	var word strings.Builder
	var quote rune
	in := false
	for _, r := range command {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, in = r, true
		case quote == 0 && unicode.IsSpace(r):
			if in {
				out = append(out, word.String())
				word.Reset()
			}
			in = false
		default:
			word.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, word.String())
	}
	return out
}
