package editor

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

func TestFor(t *testing.T) {
	t.Parallel()
	const file = "/r/a b.go"
	for _, c := range []struct {
		s       Sources
		script  string
		program string
		window  bool
	}{
		{Sources{Setting: "nvim +{line} {file}"}, "nvim +12 '/r/a b.go'", "nvim", false},
		{Sources{Setting: "code -g {file}:{line}"}, "code -g '/r/a b.go':12", "code", true},
		{Sources{Setting: "open -a Zed {file}"}, "open -a Zed '/r/a b.go'", "open", true},
		{Sources{Setting: "mine --at {line}"}, "mine --at 12 '/r/a b.go'", "mine", false},
		{Sources{Setting: `sh -c 'vi "$REXIEW_FILE"'`}, `sh -c 'vi "$REXIEW_FILE"'`, "sh", false}, // it has the file
		{Sources{Setting: `x "$REXIEW_FILE" {line}`}, `x "$REXIEW_FILE" 12`, "x", false},
		// By itself open runs what can run.
		{Sources{Editor: "open"}, "open -t '/r/a b.go'", "open", true},
		{Sources{Editor: "A=b '/usr/bin/open' -W"}, "A=b '/usr/bin/open' -t -W '/r/a b.go'", "/usr/bin/open", true},
		{Sources{Setting: "open {file}"}, "open -t '/r/a b.go'", "open", true},
		{Sources{Editor: "open -nb com.apple.dt.Xcode"}, "open -nb com.apple.dt.Xcode '/r/a b.go'", "open", true},
		{Sources{Setting: "code"}, "code -g '/r/a b.go:12'", "code", true}, // no {file}: as its kind takes it
		{Sources{Editor: "/usr/bin/vim -u NONE"}, "/usr/bin/vim -u NONE +12 '/r/a b.go'", "/usr/bin/vim", false},
		{Sources{Editor: "emacsclient -t"}, "emacsclient -t +12 '/r/a b.go'", "emacsclient", false},
		{Sources{Editor: "hx"}, "hx '/r/a b.go:12'", "hx", false},
		{Sources{Editor: "code --wait"}, "code --wait -g '/r/a b.go:12'", "code", true},
		{Sources{Editor: "subl"}, "subl '/r/a b.go:12'", "subl", true},
		{Sources{Editor: "idea"}, "idea --line 12 '/r/a b.go'", "idea", true},
		{Sources{Editor: "mine --wait"}, "mine --wait +12 '/r/a b.go'", "mine", true},
		{Sources{Editor: `"/Apps/VS Code.app/bin/code" -w`}, `"/Apps/VS Code.app/bin/code" -w -g '/r/a b.go:12'`, "/Apps/VS Code.app/bin/code", true},
		{Sources{Editor: "VAR=1  B='x' vi"}, "VAR=1  B='x' vi +12 '/r/a b.go'", "vi", false},
		// The first that says anything is the one.
		{Sources{Setting: "a", Visual: "b", Editor: "c", Git: "d"}, "a +12 '/r/a b.go'", "a", false},
		{Sources{Setting: " ", Visual: "b", Editor: "c", Git: "d"}, "b +12 '/r/a b.go'", "b", false},
		{Sources{Editor: "c", Git: "d"}, "c +12 '/r/a b.go'", "c", false},
		{Sources{Editor: "\t", Git: "d\n"}, "d +12 '/r/a b.go'", "d", false},
	} {
		got, err := For(c.s, file, 12)
		if want := (Command{c.script, c.program, c.window, [2]string{"REXIEW_FILE=" + file, "REXIEW_LINE=12"}}); got != want || err != nil {
			t.Errorf("For(%+v) = %+v, %v; want %+v", c.s, got, err, want)
		}
	}
	if _, err := For(Sources{Visual: " "}, file, 1); !errors.Is(err, ErrNone) {
		t.Errorf("without an editor: %v", err)
	}
	if _, err := For(Sources{Editor: "''"}, file, 1); err == nil {
		t.Error("an editor without a name is taken")
	}
	for _, s := range []Sources{{Editor: "xdg-open"}, {Setting: "/usr/bin/xdg-open {file}"}, {Setting: `sh -c "vi {file}"`}} {
		if c, err := For(s, file, 1); err == nil {
			t.Errorf("%+v makes %q", s, c.Script)
		}
	}
	if c, err := For(Sources{Editor: "vi"}, "+!sh", 1); err == nil {
		t.Errorf("a name that is no full path makes %q", c.Script)
	}
}

// TestNoNameRunsAnything has sh run each command, with a program that tells its
// arguments as the editor.
func TestNoNameRunsAnything(t *testing.T) {
	t.Parallel()
	env := xdg.Env{"PATH=/usr/bin:/bin"}
	dir := t.TempDir()
	tell := filepath.Join(dir, "tell")
	gittest.Program(t, tell, "#!/bin/sh\nfor a; do printf '[%s]' \"$a\"; done\n")
	for _, name := range []string{"+!touch ran", "-c", "a;touch ran", "$(touch ran)", "`touch ran`", "it's", `"; touch ran; "`,
		"a\ntouch ran\n", `\`, "'$(touch ran)'", "~", "*", "日本 語", "{line}"} {
		file := "/r/" + name
		for _, c := range []struct{ setting, want string }{
			{tell, "[+7][" + file + "]"},
			{tell + " {file}", "[" + file + "]"},
			{tell + " {line} '{file}'", "[7][" + file + "]"},
			{tell + ` "{file}:{line}"`, "[" + file + ":7]"},
			{tell + ` --goto="{file}":'{line}'`, "[--goto=" + file + ":7]"},
			{`sh -c '"$0" "$REXIEW_FILE" "$REXIEW_LINE"' ` + tell, "[" + file + "][7]"},
			{tell + ` "$REXIEW_FILE":{line}`, "[" + file + ":7]"},
			{`sh -c '"$0" "${REXIEW_FILE#/r/}" "$(printf "%s." "$REXIEW_FILE")"' ` + tell, "[" + name + "][" + file + ".]"},
		} {
			cmd, err := For(Sources{Setting: c.setting}, file, 7)
			if err != nil {
				t.Fatal(err)
			}
			out, err := run.Output(t.Context(), run.Cmd{Name: "sh", Args: []string{"-c", cmd.Script}, Dir: dir, Env: append(slices.Clip(env), cmd.Vars[:]...)})
			if string(out) != c.want || err != nil {
				t.Errorf("%q gives %q, %v; want %q", cmd.Script, out, err, c.want)
			}
			// Without the environment the script brings it along.
			out, err = run.Output(t.Context(), run.Cmd{Name: "sh", Args: []string{"-c", cmd.Exporting("PATH=/usr/bin:/bin")}, Dir: dir, Env: xdg.Env{"PATH=/bin"}})
			if string(out) != c.want || err != nil {
				t.Errorf("exporting, %q gives %q, %v; want %q", cmd.Script, out, err, c.want)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
		t.Error("the name of a file was run")
	}
}

// TestCheck lets through only what keeps the name of a file a name.
func TestCheck(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		"vi", "vi {file}", "vi +{line} {file}", `vi "{file}"`, "vi '{file}'", `code --goto "{file}:{line}"`, "code -g '{file}':{line}",
		"X=${Y} vi --at={line} {file}", `"/Apps/VS Code.app/bin/code" -g {file}`, "~/bin/vi {file} && true", "(vi {file})",
		`sh -c 'vi "$REXIEW_FILE"'`, `tmux split-window -e F="$REXIEW_FILE" 'nvim "$F"'`, `sh -c 'a "$(b)"' {file}`, "vi # by the way", "open {file}",
		`vim "+call cursor({line},1)" {file}`, "sh -c 'vi +{line} \"$REXIEW_FILE\"'", `x "at $REXIEW_LINE" {file}`, "x $(y {line})", "vi '$F'", `eval 'vi "$REXIEW_FILE"'`, "$(which vi) +{line}",
		`tmux split-window -e REXIEW_FILE={file} -e REXIEW_LINE={line} 'vi "$REXIEW_FILE"'`,
		// The quotes of a $(…) are its own, and what is left of the name is one word
		`sh -c 'cd "$(dirname "$REXIEW_FILE")" && vi "$REXIEW_FILE"'`, "sh -c 'vi \"`realpath \"$REXIEW_FILE\"`\"'",
		`sh -c 'cd "${REXIEW_FILE%/*}" && vi "${REXIEW_FILE##*/}"'`, `sh -c 'vi +$((REXIEW_LINE - 1)) "$REXIEW_FILE"'`,
		`sh -c 'vi "${REXIEW_FILE#"$PWD"/}"'`, `sh -c 'echo "Opening $REXIEW_FILE"; vi "$REXIEW_FILE"'`, `sh -c 'vi '\''+set nu'\'' "$REXIEW_FILE"'`,
		`sh -c 'eval "$(direnv export bash)"; vi "$REXIEW_FILE"'`, `eval "$(direnv export bash)" && vi "$REXIEW_FILE"`,
		`sh -c 'vi "+${REXIEW_LINE:-1}" "$REXIEW_FILE"'`, `emacs --eval '(find-file (getenv "REXIEW_FILE"))'`,
	} {
		if err := Check(s); err != nil {
			t.Errorf("Check(%q) = %v", s, err)
		}
	}
	for _, s := range []string{
		"", "''", "xdg-open", "xdg-open {file}",
		`sh -c "vi {file}"`, `tmux split-window "nvim {file}"`, "vi -c 'e {file}'", `sh -c "vi '{file}'"`,
		"x $(vi {file})", "x `vi {file}`", `x "$(vi {file})"`, `sh -c vi\ {file}`, `x \"{file}`, "x $'{file}'", "x ${Y:-a{file}}",
		"eval vi {file}", "vi # {file}", "vi <<E\n{file}\nE", `sh -c "vi $REXIEW_FILE"`, `sh -c "vi ${REXIEW_FILE}"`, `sh -c vi\ $REXIEW_FILE`,
		`sh -c "vi ${REXIEW_FILE:-x}"`, "sh -c vi${REXIEW_FILE:+x}", `sh -c "vi ${REXIEW_LINE:+x}"`, "vi ${REXIEW_FILE%x}",
		"eval vi +{line}", "$()eval vi", `\eval vi`, "true && eval vi", `tmux split-window 'vi "$REXIEW_FILE"'`,
		`eval vi "$REXIEW_FILE"`, `true; eval vi "${REXIEW_FILE}"`, `eval 2>&1 vi "$REXIEW_FILE"`, `eval vi "$(realpath "$REXIEW_FILE")"`,
		`sh -c 'eval vi "$REXIEW_FILE"'`, `(eval vi "$REXIEW_FILE")`, `sh -c 'sh -c "vi $REXIEW_FILE"'`,
		"vi $REXIEW_FILE", "vi ${REXIEW_FILE}", "vi $REXIEW_FILE:{line}", "sh -c 'vi $REXIEW_FILE'", `vi "$(realpath $REXIEW_FILE)"`, "eval \"`a 'b`\" vi \"$REXIEW_FILE\"",
		`sh -c 'eval vi ''"$REXIEW_FILE"'`, `sh -c 'vi '\''x'\'' $REXIEW_FILE'`, `sh -c "vi \$REXIEW_FILE"`, `sh -c "eval vi \"\$REXIEW_FILE\""`,
		// As strict outside of '…' as {file} is
		`vi "${REXIEW_FILE%x}"`, `vi "$(realpath "$REXIEW_FILE")"`, `vi "$REXIEW_FILE"$(printf .bak)`, "vi \"$REXIEW_FILE\"`printf .bak`", "vi `printf x`\"$REXIEW_FILE\"",
	} {
		if Check(s) == nil {
			t.Errorf("Check(%q) finds nothing", s)
		}
	}
	if err := Check(`tmux split-window "vi {file}"`); err == nil || !strings.Contains(err.Error(), "split-window -e REXIEW_FILE={file} -e REXIEW_LINE={line} '…'") {
		t.Errorf("for tmux it says %v", err)
	}
	_ = Check("\x00") // does not panic
	if err := Check(`eval vi "$REXIEW_FILE"`); !errors.Is(err, errEval) {
		t.Errorf("for eval it says %v", err)
	}
	if err := Check(`sh -c 'vi $REXIEW_FILE'`); !errors.Is(err, errBare) {
		t.Errorf("without quotes it says %v", err)
	}
}
