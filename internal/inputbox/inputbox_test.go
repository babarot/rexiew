package inputbox

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const review = "Worktree: /src/shop\n\ncart/cart.go:31\n+\tsum += it.Price\nQty can be 0 here."

// TestRecorded reads the recorded screens, of which all have to be named here.
func TestRecorded(t *testing.T) {
	t.Parallel()
	want := map[string]struct {
		state State
		holds bool
	}{
		"empty":                 {state: Empty},
		"empty-focused":         {state: Empty}, // the cursor is a cell in reverse
		"suggestion":            {state: Empty},
		"suggestion-first":      {state: Empty},
		"blanks":                {state: Text},
		"draft":                 {state: Text},
		"draft-cursor-first":    {state: Text},
		"picture":               {state: Text}, // with the cursor before it
		"command-menu":          {state: Text},
		"pasted":                {state: Text, holds: true},
		"pasted-and-typed":      {state: Text},
		"pasted-twice":          {state: Text},
		"pasted-short":          {state: Text},
		"narrow-pasted":         {}, // the mark goes over two rows
		"draft-first-row-blank": {},
		"low-pane":              {}, // rows of a draft are out of sight
		"lowest-pane":           {},
		"from-history":          {},
		"history-search":        {},
		"shell-mode":            {},
		"working":               {},
		"queued":                {},
		"permission":            {},
		"permission-and-pasted": {},
		"question":              {}, // a question of its own, at rest for all it tells
		"model-menu":            {},
		"transcript":            {},
		"sessions":              {},

		"sessions-pasted":          {}, // enter would start a new session
		"background-reply":         {}, // in the list of sessions
		"background-reply-pasted":  {},
		"background-opened-pasted": {state: Text, holds: true},
		"no-color-pasted":          {}, // looks as the next but one does
		"no-color-working":         {},
		"no-color-working-pasted":  {},
		"ansi-pasted":              {state: Text, holds: true}, // the 16 colors
		"ansi-working-pasted":      {},
	}
	files, err := filepath.Glob("testdata/*.vt")
	if err != nil || len(files) != len(want) {
		t.Errorf("%d files, want %d: %v", len(files), len(want), err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name, screen := strings.TrimSuffix(filepath.Base(f), ".vt"), string(b)
		w, ok := want[name]
		if !ok {
			t.Errorf("%s is not named", name)
		}
		if _, ok := parse(screen); !ok {
			t.Errorf("%s cannot be read at all", name)
		}
		if got := Read(claudeCode, screen); got != w.state {
			t.Errorf("%s: %d, want %d", name, got, w.state)
		}
		if got := Holds(claudeCode, screen, review); got != w.holds {
			t.Errorf("%s: holds the review: %v", name, got)
		}
		if Holds(claudeCode, screen, review+"\nmore") {
			t.Errorf("%s: holds another text", name)
		}
		if Read("codex", screen) != Unknown || Holds("codex", screen, review) {
			t.Errorf("%s: read for another agent", name)
		}
	}
}

// TestLessStyle takes from the screens of an agent that works or asks what
// tells them from one at rest: all styles, or only that of the prompt.
func TestLessStyle(t *testing.T) {
	t.Parallel()
	style := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	prompt := regexp.MustCompile(`\x1b\[[0-9;]*m❯\x{a0}`)
	for _, name := range []string{"permission-and-pasted", "working", "ansi-working-pasted", "suggestion", "pasted"} {
		b, err := os.ReadFile(filepath.Join("testdata", name+".vt"))
		if err != nil {
			t.Fatal(err)
		}
		screens := map[string]string{"no style": style.ReplaceAllString(string(b), "")}
		if name != "suggestion" && name != "pasted" { // their prompt has none
			screens["no style of the prompt"] = prompt.ReplaceAllString(string(b), "❯\u00a0")
			if screens["no style of the prompt"] == string(b) {
				t.Errorf("%s: the prompt has no style", name)
			}
		}
		for what, s := range screens {
			if got := Read(claudeCode, s); got != Unknown || Holds(claudeCode, s, review) {
				t.Errorf("%s, %s: %d", name, what, got)
			}
		}
	}
}

// box is a screen as the terminal writes it, with what is in the input after
// the prompt.
func box(in, cursor string) string {
	const line = "\x1b[0m\x1b[38;2;136;136;136m────────────────────────────────────────\x1b[0m"
	return "\x1b[0m\x1b[1m⏺ Done.\x1b[0m\r\n\r\n" + line + "\r\n❯\u00a0" + in + "\r\n" + line + "\r\n\x1b[2C\x1b[0m\x1b[38;5;2mhint\x1b[0m" + cursor
}

// TestChangedLooks has the screen differ in one thing each from what is known.
func TestChangedLooks(t *testing.T) {
	t.Parallel()
	const at = "\x1b[4;3H"
	gray := "\x1b[0m\x1b[38;2;95;95;95mrun the tests\x1b[0m"
	dim := "\x1b[0m\x1b[2mrun the tests\x1b[0m"
	replaced := func(old, now string) string { return strings.Replace(box("", at), old, now, 1) }
	for name, tt := range map[string]struct {
		screen string
		want   State
	}{
		"as it is":                    {box("", at), Empty},
		"a dim hint":                  {box(dim, at), Empty},
		"a dim hint in a color":       {box("\x1b[0m\x1b[2;38;2;1;2;3mrun the tests\x1b[0m", at), Empty},
		"a hint in another gray":      {box(gray, at), Text},
		"a color with a 2 in it":      {box("\x1b[38;5;2mrun\x1b[0m", at), Text},
		"a hint and a word":           {box(dim+" now", at), Text},
		"dim no more":                 {box("\x1b[2mrun \x1b[22mnow", at), Text},
		"blanks and the cursor after": {box("", "\x1b[4;5H"), Text},
		"no cursor":                   {box("", ""), Unknown},
		"the cursor elsewhere":        {box("", "\x1b[1;3H"), Unknown},
		"the cursor before it":        {box("", "\x1b[4;1H"), Unknown},
		"the cursor below":            {box("", "\x1b[99;3H"), Unknown},
		"more after the cursor":       {box("", at) + "x", Unknown},
		"another prompt":              {replaced("❯", ">"), Unknown},
		"a common space":              {replaced("\u00a0", " "), Unknown},
		"a prompt in a color":         {replaced("❯", "\x1b[38;5;8m❯\x1b[0m"), Unknown},
		"a rule that is shorter":      {replaced("───", ""), Unknown},
		"a rule with a word":          {replaced("────", " 1 more "), Unknown},
		"rules of dashes":             {strings.ReplaceAll(box("", at), "─", "-"), Unknown},
		"rules without a color":       {strings.ReplaceAll(box("", at), "136;136;136m─", "136;136;136m\x1b[39m─"), Unknown},
		"rules only bold":             {strings.ReplaceAll(box("", at), "38;2;136;136;136", "1"), Unknown},
		"a color behind the rules":    {strings.ReplaceAll(box("", at), "38;2;136;136;136", "48;2;136;136;136"), Unknown},
		"at work":                     {replaced("hint", "esc to interrupt"), Unknown},
		"at work, by its row":         {replaced("⏺ Done.", "✻ Baking… (1m 2s · ↓ 3 tokens)"), Unknown},
		"after its work":              {replaced("⏺ Done.", "✻ Baked for 2s · done 1:28 AM"), Empty},
		"a sequence not known":        {"\x1b[2J" + box("", at), Unknown},
		"cut short":                   {box("", at)[:60], Unknown},
		"nothing":                     {"", Unknown},
	} {
		if got := Read(claudeCode, tt.screen); got != tt.want {
			t.Errorf("%s: %d, want %d", name, got, tt.want)
		}
	}
}

func TestHolds(t *testing.T) {
	t.Parallel()
	const at = "\x1b[4;28H"
	for in, want := range map[string]bool{
		"[Pasted text #1 +4 lines]":                          true,
		"[Pasted text #1 +4 lines]\x1b[7m \x1b[0m":           true, // the cursor
		"[Pasted text #2 +4 lines]  ":                        true,
		"[Pasted text #1 +5 lines]":                          false,
		"[Pasted text #1 +4 lines] ":                         true,
		"[Pasted text #x +4 lines]":                          false,
		"[Pasted text #1 +4 rows]":                           false,
		"[Pasted text #1]":                                   false,
		"a [Pasted text #1 +4 lines]":                        false,
		"[Pasted text #1 +4 lines] a":                        false,
		"[Pasted text #1 +4 lines]\x1b[2mhint\x1b[0m":        false,
		"[Image #1][Pasted text #1 +4 lines]":                false,
		"[Pasted text #1 +4 lines][Pasted text #2 +4 lines]": false,
	} {
		if got := Holds(claudeCode, box(in, at), review); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
	if Holds(claudeCode, box("[Pasted text #1 +4 lines]", "\x1b[4;3H"), review) {
		t.Error("the cursor is not after it")
	}
}

func FuzzRead(f *testing.F) {
	f.Add(box("", "\x1b[4;3H"))
	f.Fuzz(func(_ *testing.T, s string) {
		Read(claudeCode, s)
		Holds(claudeCode, s, s)
	})
}
