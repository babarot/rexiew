package run

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/babarot/rexiew/internal/xdg"
)

// hangUpWait is how long a program that has the terminal gets to keep what is
// unsaved in it when it is told to end.
const hangUpWait = 3 * time.Second

// Terminal is a program that has the terminal while it runs, as an editor does.
// Whoever has the terminal is to give it away first, and then to set what the
// program reads and writes.
type Terminal struct {
	ctx     context.Context
	cmd     Cmd
	in      io.Reader
	out, er io.Writer
}

// InTerminal makes a Terminal of c, whose time limit and OwnGroup it does not
// use. The program is in the group of this process, so that ctrl+z in it stops
// both and gives the terminal back to the shell. ctrl+c can reach both as well:
// see that this process does not end by it. When ctx ends, the program is told
// that its terminal is gone.
func InTerminal(ctx context.Context, c Cmd) *Terminal { return &Terminal{ctx: ctx, cmd: c} }

// SetStdin, SetStdout and SetStderr give it the terminal.
func (t *Terminal) SetStdin(r io.Reader) { t.in = r }

// SetStdout is as SetStdin.
func (t *Terminal) SetStdout(w io.Writer) { t.out = w }

// SetStderr is as SetStdin.
func (t *Terminal) SetStderr(w io.Writer) { t.er = w }

// Run runs it to its end. Every error is an *Error.
func (t *Terminal) Run() error {
	cmd, group, _, err := t.cmd.command(t.ctx)
	if err != nil {
		return t.cmd.fail(stopOf(t.ctx), err, nil)
	}
	defer group.close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = t.in, t.out, t.er
	cmd.Cancel = func() error { return hangUp(cmd.Process) }
	cmd.WaitDelay = hangUpWait
	cmd.SysProcAttr = nil
	if err := cmd.Run(); err != nil {
		return t.cmd.fail(stopOf(t.ctx), err, nil)
	}
	return nil
}

// Start starts a program that goes on by itself, also after this process, as
// one with a window of its own does. It waits for settle to tell of one that
// fails at once, and for no longer. Every error is an *Error.
func Start(ctx context.Context, c Cmd, settle time.Duration) error {
	cmd, group, _, err := c.command(context.WithoutCancel(ctx))
	if err != nil {
		return c.fail(nil, err, nil)
	}
	defer group.close() // the program is never in it
	// A pipe would break when this process ends, and take the program along with
	// the next thing it says. The file has no name, so nothing is left of it, but
	// on Windows, where it keeps the name while it is open.
	said, err := os.CreateTemp(xdg.TempDir(c.Env), "rexiew-")
	if err != nil {
		return c.fail(nil, err, nil)
	}
	named := os.Remove(said.Name()) != nil
	done := func() {
		_ = said.Close()
		if named {
			_ = os.Remove(said.Name())
		}
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, said
	detach(cmd)
	if err := cmd.Start(); err != nil {
		done()
		return c.fail(nil, err, nil)
	}
	ended := make(chan error, 1)
	go func() {
		defer done()
		err := cmd.Wait()
		if _, exited := errors.AsType[*exec.ExitError](err); exited {
			b, _ := io.ReadAll(io.NewSectionReader(said, 0, maxStderr))
			err = c.fail(nil, err, &tail{b: b})
		}
		ended <- err
	}()
	wait := time.NewTimer(settle)
	defer wait.Stop()
	select {
	case err := <-ended:
		if err != nil && !errors.As(err, new(*Error)) {
			err = c.fail(nil, err, nil)
		}
		return err
	case <-wait.C:
	case <-ctx.Done():
	}
	return nil
}
