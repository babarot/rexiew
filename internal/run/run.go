// Package run runs other programs. Every run has a time limit, is given its
// environment, and fails with one short line that says why, with all the
// program wrote to stderr kept for the log.
//
// Start is the exception: what it starts belongs to the user, such as a browser,
// and goes on when this process ends.
package run

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/babarot/rexiew/internal/xdg"
)

// DefaultTimeout is the time limit of a Cmd that gives none.
const DefaultTimeout = time.Minute

// stopWait is how long a program told to stop has before it is killed. It is
// also how long something it left behind can keep its output open.
const stopWait = time.Second

// NonBlock is a flag for os.OpenFile that opens a named pipe without waiting
// for another program to open its other end.
const NonBlock = syscall.O_NONBLOCK

// ErrNotFound is wrapped by the error of a program that is not in PATH.
var ErrNotFound = exec.ErrNotFound

// Cmd is a program to run.
type Cmd struct {
	Name string
	Args []string
	// Dir is where it runs; the current directory when empty.
	Dir string
	// Env is its whole environment. Name is looked for in the PATH of it.
	Env xdg.Env
	// Stdin is what it reads; nothing when nil.
	Stdin io.Reader
	// What is how an error calls the work, such as "git add"; Name when
	// empty.
	What string
	// Timeout is the time limit; DefaultTimeout when zero.
	Timeout time.Duration
	// OwnGroup keeps the signals that a terminal sends to all of its foreground
	// programs, as for ctrl+c or when it closes, from the program: they would
	// end it halfway. A stop then goes to it and to all it started. When this
	// process is killed, nothing stops the program any more, and it goes on to
	// its own end.
	OwnGroup bool
	// Stderr gets the end of what it wrote there from Stream, also when it
	// ended well: git tells there of what it had to leave out.
	Stderr *string
}

// Output runs c and returns what it wrote to stdout. Every error is an
// *Error.
func Output(ctx context.Context, c Cmd) ([]byte, error) {
	ctx, cancel := c.limit(ctx)
	defer cancel()
	cmd, stderr, err := c.command(ctx)
	if err != nil {
		return nil, c.fail(stopOf(ctx), err, nil)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	err = finished(ctx, cmd.Run())
	c.killRest(ctx, cmd)
	if err != nil {
		return nil, c.fail(stopOf(ctx), err, stderr)
	}
	return out.Bytes(), nil
}

// Stream runs c and gives read what it writes to stdout as it comes. read
// must read to the end; when it fails, the program is stopped. Every error is
// an *Error, and wraps the one of read.
func Stream(ctx context.Context, c Cmd, read func(stdout io.Reader) error) error {
	ctx, cancel := c.limit(ctx)
	defer cancel()
	cmd, stderr, err := c.command(ctx)
	if err != nil {
		return c.fail(stopOf(ctx), err, nil)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return c.fail(stopOf(ctx), err, nil)
	}
	if err := cmd.Start(); err != nil {
		return c.fail(stopOf(ctx), err, nil)
	}
	rerr := read(out) // ends stopWait after a stop, whatever holds the pipe
	stopped := stopOf(ctx)
	if rerr != nil && stopped == nil {
		// A read often fails because the program did, and the program's own
		// error says more. So let it end by itself first.
		_ = out.Close()
		defer time.AfterFunc(stopWait, cancel).Stop()
	}
	werr := finished(ctx, cmd.Wait())
	c.killRest(ctx, cmd)
	if c.Stderr != nil {
		*c.Stderr = stderr.String()
	}
	if rerr == nil {
		if werr == nil {
			return nil
		}
		stopped = stopOf(ctx)
	}
	if _, exited := exitCode(werr); stopped == nil && rerr != nil && !exited {
		return &Error{What: c.what(), Reason: shorten(rerr.Error()), Stderr: stderr.String(), errs: []error{rerr}}
	}
	return c.fail(stopped, errors.Join(werr, rerr), stderr)
}

func (c Cmd) limit(ctx context.Context) (context.Context, context.CancelFunc) {
	d := c.Timeout
	if d <= 0 {
		d = DefaultTimeout
	}
	return context.WithTimeoutCause(ctx, d, timeoutError(d))
}

func (c Cmd) what() string {
	if c.What != "" {
		return c.What
	}
	return filepath.Base(c.Name)
}

// command is c ready to start, and where its stderr goes.
func (c Cmd) command(ctx context.Context) (*exec.Cmd, *tail, error) {
	path, err := LookPath(c.Env, c.Name)
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.CommandContext(ctx, path, c.Args...)
	cmd.Args[0] = c.Name
	cmd.Dir = c.Dir
	// Never nil, which would mean the environment of this process.
	cmd.Env = append([]string{}, c.Env...)
	if path := c.Env.Get("PATH"); path != "" {
		cmd.Env = append(cmd.Env, "PATH="+AbsolutePath(path))
	}
	if c.Dir != "" {
		cmd.Env = append(cmd.Env, "PWD="+c.Dir)
	}
	cmd.Stdin = c.Stdin
	stderr := &tail{}
	cmd.Stderr = stderr
	// SIGTERM lets git remove its lock files, which SIGKILL would leave.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopWait
	if c.OwnGroup {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			if syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) != nil {
				return os.ErrProcessDone // it is all ours, so none of it is left
			}
			return nil
		}
	}
	return cmd, stderr, nil
}

// killRest kills what is left of a group that was stopped, once its program has
// ended. What a program leaves behind by itself is let be, as without a group.
func (c Cmd) killRest(ctx context.Context, cmd *exec.Cmd) {
	if c.OwnGroup && ctx.Err() != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// finished is err without exec.ErrWaitDelay, which tells that the program
// ended well and only something it left behind kept its output open.
func finished(ctx context.Context, err error) error {
	if errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
		return nil
	}
	return err
}

// AbsolutePath is a PATH without its relative entries, for the programs that
// the program runs in turn, as git runs filters.
func AbsolutePath(path string) string {
	dirs := slices.DeleteFunc(filepath.SplitList(path), func(dir string) bool { return !filepath.IsAbs(dir) })
	if len(dirs) == 0 {
		return os.DevNull // an empty PATH means the current directory
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}

// LookPath is the full path of the program name, looked for only in the
// absolute entries of the PATH in env. A relative one, such as ".", can point
// into the repository under review, which must not choose what runs. A name
// with a slash is a path already.
func LookPath(env xdg.Env, name string) (string, error) {
	if strings.ContainsRune(name, filepath.Separator) {
		if filepath.IsAbs(name) && executable(name) {
			return name, nil
		}
		return "", &exec.Error{Name: name, Err: ErrNotFound}
	}
	for _, dir := range filepath.SplitList(env.Get("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if path := filepath.Join(dir, name); executable(path) {
			return path, nil
		}
	}
	return "", &exec.Error{Name: name, Err: ErrNotFound}
}

func executable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0
}
