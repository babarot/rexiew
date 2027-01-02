//go:build unix

package gittest

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

// system are the folders with the programs of the system, and what else of the
// environment a program needs to run.
func system(string) (dirs []string, env xdg.Env) {
	return []string{"/usr/bin", "/bin"}, xdg.Env{"TMPDIR=" + os.TempDir()}
}

// funcs are what the scripts of Program can use, see there.
const funcs = `pid() { echo $$ > "$1"; }
follow() { exec cat "$1"; }
hang() { pid "$1"; exec sleep 300; }
`

// Runs tells whether there is a process with this number.
func Runs(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

// Program writes a program of a test to path, as a script for sh. No other process
// begins meanwhile: it would have the file open until it is a program of its own,
// and Linux runs none that somebody can write to.
//
// The script has the functions pid, which writes the number of its process to a
// file, follow, which writes what comes into the Stream at its argument and ends
// with it, and hang, which writes the number of a process to a file and stays.
func Program(tb testing.TB, path, script string) {
	tb.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, withFuncs(script), 0o755); err != nil {
		tb.Fatal(err)
	}
}

// Only gives a PATH that has the programs in dir, those of env with these names,
// and no others that a test could take for its own.
func Only(tb testing.TB, env xdg.Env, dir string, names ...string) string {
	tb.Helper()
	for _, name := range names {
		path, err := run.LookPath(env, name)
		if err != nil {
			tb.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(dir, name)); err != nil {
			tb.Fatal(err)
		}
	}
	return dir
}

// Pipe makes a named pipe. The test is skipped where there are none.
func Pipe(tb testing.TB, path string) {
	tb.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		tb.Fatal(err)
	}
}

// NeedsModes skips the test where the mode of a file does not say who can read and
// write it, or where that does not hold for this user.
func NeedsModes(tb testing.TB) {
	tb.Helper()
	if os.Getuid() == 0 {
		tb.Skip("root can do everything")
	}
}

// Stream is what a test writes to a program that follows it, which ends when the
// stream is closed.
type Stream struct{ *os.File }

// NewStream makes a stream at path.
func NewStream(tb testing.TB, path string) Stream {
	tb.Helper()
	Pipe(tb, path)
	f, err := os.OpenFile(path, os.O_RDWR, 0) // both ways, so as not to wait for a reader
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = f.Close() })
	return Stream{f}
}
