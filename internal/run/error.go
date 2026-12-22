package run

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Error is why a program failed or was stopped. It wraps the error of the
// run and, when it was stopped, the cause of the context.
type Error struct {
	What   string // the work, such as "git add"
	Reason string // one short line
	Stderr string // what the program wrote to stderr, for the log

	stopped bool
	errs    []error
}

func (e *Error) Error() string { return e.What + ": " + e.Reason }

// Unwrap gives errors.Is and errors.As the errors behind e.
func (e *Error) Unwrap() []error { return e.errs }

// ExitCode is the exit code of the program err is about. ok is false when the
// program did not end by itself: it could not start, a signal ended it, or
// its context stopped it. A code that came with a stop is no answer.
func ExitCode(err error) (code int, ok bool) {
	if e, is := errors.AsType[*Error](err); is && e.stopped {
		return 0, false
	}
	return exitCode(err)
}

func exitCode(err error) (code int, ok bool) {
	ee, is := errors.AsType[*exec.ExitError](err)
	if !is || !ee.Exited() {
		return 0, false
	}
	return ee.ExitCode(), true
}

// Stderr is all that the program err is about wrote to stderr, for the log.
func Stderr(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Stderr
	}
	return ""
}

// timeoutError is the cause of a stop by the time limit of a Cmd.
type timeoutError time.Duration

func (d timeoutError) Error() string { return "timed out after " + time.Duration(d).String() }
func (d timeoutError) Unwrap() error { return context.DeadlineExceeded }

// stop is why a context ended: its cause, and its own error, by which
// errors.Is tells a cancel from a timeout whatever the cause is.
type stop struct{ cause, err error }

// stopOf is nil while ctx goes on.
func stopOf(ctx context.Context) *stop {
	if err := ctx.Err(); err != nil {
		return &stop{context.Cause(ctx), err}
	}
	return nil
}

// fail is the error of c for err. stopped is nil when no context stopped it,
// and stderr is nil when it did not start.
func (c Cmd) fail(stopped *stop, err error, stderr *tail) *Error {
	e := &Error{What: c.what(), errs: []error{err}}
	if stderr != nil {
		e.Stderr = stderr.String()
	}
	switch {
	case stopped != nil:
		e.stopped = true
		e.Reason = shorten(stopReason(stopped.cause))
		e.errs = append(e.errs, stopped.cause, stopped.err)
	case errors.Is(err, ErrNotFound):
		e.Reason = filepath.Base(c.Name) + " is not installed"
	default:
		e.Reason = shorten(mainLine(e.Stderr))
		if e.Reason == "" {
			e.Reason = shorten(err.Error())
		}
	}
	return e
}

func stopReason(cause error) string {
	if _, ok := errors.AsType[timeoutError](cause); ok {
		return cause.Error()
	}
	switch cause.Error() { // what a context says when it was given no cause
	case context.Canceled.Error():
		return "canceled"
	case context.DeadlineExceeded.Error():
		return "timed out"
	}
	return "stopped: " + cause.Error()
}

// mainLine is the line of stderr that tells what went wrong: the first that
// is marked as fatal, else as an error, else the last. Git writes warnings
// before the reason and hints after it.
func mainLine(stderr string) string {
	var lines []string
	for l := range strings.FieldsFuncSeq(stderr, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	for _, mark := range []string{"fatal: ", "error: ", "Error: "} {
		for _, l := range lines {
			if rest, ok := strings.CutPrefix(l, mark); ok {
				return rest
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

const maxReason = 300 // bytes

// shorten is s as one line of at most maxReason bytes.
func shorten(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }), " ")
	if len(s) <= maxReason {
		return s
	}
	n := maxReason
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

const maxStderr = 64 << 10 // bytes

// tail is a writer that keeps the last maxStderr bytes, where a program that
// writes a lot says why it ended.
type tail struct {
	b   []byte
	cut bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 2*maxStderr {
		t.b = append(t.b[:0], t.b[len(t.b)-maxStderr:]...)
		t.cut = true
	}
	return len(p), nil
}

func (t *tail) String() string {
	b := t.b
	if len(b) > maxStderr {
		b = b[len(b)-maxStderr:]
	} else if !t.cut {
		return string(b)
	}
	return "[cut] " + string(b)
}
