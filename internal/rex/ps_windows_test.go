package rex

import (
	"errors"
	"testing"

	"github.com/babarot/rexiew/internal/text"
)

// TestDirIsNotOfTheShell has an agent whose folder Rex does not tell. That of the
// shell it was started from may be where the shell was before a cd, in another
// worktree, and is not taken for it.
func TestDirIsNotOfTheShell(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	f.write("process.b1", `{"foreground":{"pid":7,"name":"pi"},`+
		`"ancestors":[{"pid":6,"name":"pwsh.exe","cwd":`+quoted(abs("/shop"))+`}],"child":{"pid":6,"name":"pwsh.exe","cwd":`+quoted(abs("/shop"))+`}}`)
	got, err := f.Agents(t.Context())
	if len(got) != 1 || got[0].Dir != "" || got[0].RootKnown || err != nil {
		t.Errorf("got %+v, %v", got, err)
	}
}

// TestShellHasEnded has the status of an agent stay when it is back in the shell
// that started it, also when Rex tells that the status is that of the shell.
func TestShellHasEnded(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"pwsh.exe", "powershell.exe", "cmd.exe", "bash.exe"} {
		f := newFake(t)
		f.view(tab("w1", "t", "b1:x"))
		f.agent("b1", "pi", "done", "/shop")
		f.write("program_status.b1", `{"records":[{"state":"done","app":"pi","effective_app":"pi","updated_at":"2030-01-02T03:04:05Z","owner":{"pid":7,"name":"`+shell+`"}}]}`)
		f.write("process.b1", front(shell, "/shop"))
		if got, err := f.Agents(t.Context()); len(got) != 0 || err != nil {
			t.Errorf("%s: got %+v, %v", shell, got, err)
		}
		if err := f.Paste(t.Context(), pi, text.Clean("x")); !errors.Is(err, ErrClosed) {
			t.Errorf("%s: Paste gives %v", shell, err)
		}
	}
}
