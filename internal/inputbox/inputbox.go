// Package inputbox reads the input of a coding agent off its screen: whether it
// is empty, and whether it has a pasted text and nothing else.
//
// All that is known of how an agent looks is here, and it is known to change
// with every version of an agent. So the package only ever says yes to a
// screen that is in every detail as it is known to be. Anything else is
// Unknown, or false, and rexiew then leaves enter to the user.
//
// The screens in testdata are of the real programs, with made up text.
package inputbox

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// State is what is in the input of an agent.
type State uint8

const (
	// Unknown is for a screen without the input, or with one that does not look
	// as it should.
	Unknown State = iota
	Empty
	// Text is that something is in it, be it blanks or a picture.
	Text
)

// claudeCode is what Claude Code calls itself.
const claudeCode = "claude-code"

// Known tells whether the input of app can be read at all.
//
// Codex is not among those: a long paste scrolls in its input, and nothing on
// the screen tells that there is more of it, or what.
func Known(app string) bool { return app == claudeCode }

// Read tells what is in the input of app. screen is all of its screen, no
// more and no less, as text with escape sequences and the position of the
// cursor at the end.
func Read(app, screen string) State {
	in, at, ok := claudeInput(app, screen)
	switch {
	case !ok:
		return Unknown
	case at == 0 && (blank(in) || suggested(in)):
		return Empty
	}
	return Text
}

// Holds tells whether all of a pasted text is in the input of app, and nothing
// else is. A text of a few lines never is: the agent shows it as it is, where
// it cannot be told from typing.
func Holds(app, screen, pasted string) bool {
	in, at, ok := claudeInput(app, screen)
	if !ok {
		return false
	}
	// In place of the text there is "[Pasted text #1 +12 lines]", with a number
	// that goes up and how many times a line ends in it.
	var b strings.Builder
	for _, c := range in {
		b.WriteString(c.text)
	}
	mark := strings.TrimRight(b.String(), " ")
	rest, ok := strings.CutPrefix(mark, "[Pasted text #")
	if !ok {
		return false
	}
	number, lines, ok := strings.Cut(rest, " +")
	if _, err := strconv.ParseUint(number, 10, 32); err != nil || !ok {
		return false
	}
	return lines == strconv.Itoa(strings.Count(pasted, "\n"))+" lines]" && at == len(mark)
}

// claudeInput is what is in the input of Claude Code, and at which cell of that
// the cursor is.
//
// Its input is the row with the cursor, after a prompt, between two rules:
//
//	──────────────────────────────
//	❯ Try "refactor cart.go"
//	──────────────────────────────
//
// These are not it, and tell that enter would do something else or that there
// is more than can be seen:
//
//   - no row with the cursor between two rules: a menu, a question, a search,
//     the transcript, a text of several rows, a pane too low for all of it
//   - words in a rule: a text from the history, or rows that are out of sight
//   - another prompt: "!" for a shell command, a gray one while the agent
//     works or asks for a permission, and one with a common space after it for
//     a list of sessions, where enter starts a new one
//   - rules without a color: only the color of the prompt tells that the agent
//     works or asks, and a screen without colors does not have it
//   - words that tell of work or a question, should the prompt not
//
// It looks the same for a session that was opened from the list of sessions.
// Enter sends the text to that one then, which can work in another folder.
func claudeInput(app, screen string) (in []cell, at int, ok bool) {
	if app != claudeCode {
		return nil, 0, false
	}
	s, ok := parse(screen)
	if !ok || s.y < 1 || s.y+1 >= len(s.rows) {
		return nil, 0, false
	}
	above, row, below := s.rows[s.y-1], s.rows[s.y], s.rows[s.y+1]
	const prompt = 2
	if w := rule(above); w == 0 || w != rule(below) {
		return nil, 0, false
	}
	if len(row) < prompt || row[0] != (cell{text: "❯"}) || row[1] != (cell{text: "\u00a0"}) || s.x < prompt {
		return nil, 0, false
	}
	if slices.ContainsFunc(s.rows[:s.y-1], busy) || slices.ContainsFunc(s.rows[s.y+2:], busy) {
		return nil, 0, false
	}
	return row[prompt:], s.x - prompt, true
}

// spinner is the row of an agent at work, as "✻ Baking… (12s · ↓ 3 tokens)".
var spinner = regexp.MustCompile(`^\S \S.*… \(\d+[hms]`)

// busy tells whether a row says that the agent works or asks for something.
// These words may change with any version, and may be in a text that the agent
// shows, so they are only ever a reason to say no.
func busy(row []cell) bool {
	var b strings.Builder
	for _, c := range row {
		b.WriteString(c.text)
	}
	s := b.String()
	return strings.Contains(s, "esc to interrupt") || strings.Contains(s, "clear your message to answer") || spinner.MatchString(s)
}

// rule is how wide a row is that is a line in a color from its one end to the
// other, and 0 for any other row.
func rule(row []cell) int {
	for len(row) > 0 && row[len(row)-1].text == " " {
		row = row[:len(row)-1]
	}
	for _, c := range row {
		if c.text != "─" || c.dim || !c.color {
			return 0
		}
	}
	const least = 20 // no pane is as narrow and still of use
	if len(row) < least {
		return 0
	}
	return len(row)
}

func blank(in []cell) bool {
	for _, c := range in {
		if c.text != " " {
			return false
		}
	}
	return true
}

// suggested tells whether in is only a hint of what one could write, which is
// dim to its end. Nothing that one writes is dim.
func suggested(in []cell) bool {
	for _, c := range in {
		if c.text != " " && !c.dim {
			return false
		}
	}
	return true
}
