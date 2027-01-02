package gittest

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

// system are the folders with the programs of the system, and what else of the
// environment a program needs to run.
func system(git string) (dirs []string, env xdg.Env) {
	if sh := shOf(git); sh != "" {
		dirs = append(dirs, filepath.Dir(sh))
	}
	root := os.Getenv("SystemRoot")
	return append(dirs, filepath.Join(root, "System32")), xdg.Env{"SystemRoot=" + root, "TMP=" + os.TempDir(), "TEMP=" + os.TempDir()}
}

// shOf is the sh that came with git.
func shOf(git string) string {
	for dir := filepath.Dir(git); ; dir = filepath.Dir(dir) {
		sh := filepath.Join(dir, "usr", "bin", "sh.exe")
		if _, err := os.Stat(sh); err == nil {
			return sh
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}

//go:embed testdata/shim.go.txt
var shimSource []byte

// shim is the program that runs the script beside it. All packages share one, as
// it takes a moment to build.
var shim = sync.OnceValues(func() ([]byte, error) {
	git, err := run.LookPath(os.Environ(), "git")
	if err != nil {
		return nil, err
	}
	sh := shOf(git)
	if sh == "" {
		return nil, fmt.Errorf("there is no sh beside %s", git)
	}
	sum := sha256.Sum256(append([]byte(sh), shimSource...))
	path := filepath.Join(os.TempDir(), "rexiew-shim-"+hex.EncodeToString(sum[:8])+".exe")
	if b, err := os.ReadFile(path); err == nil {
		return b, nil
	}
	dir, err := os.MkdirTemp("", "rexiew-shim-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	src, exe := filepath.Join(dir, "shim.go"), filepath.Join(dir, "shim.exe")
	if err := os.WriteFile(src, shimSource, 0o600); err != nil {
		return nil, err
	}
	cmd := exec.Command("go", "build", "-ldflags=-s -w -X 'main.sh="+sh+"'", "-o", exe, src)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build the shim: %w: %s", err, out)
	}
	b, err := os.ReadFile(exe)
	if err == nil {
		_ = os.Rename(exe, path) // another package can have been first
	}
	return b, err
})

// Program writes a program of a test to path, as a script for sh, with an .exe
// beside it that runs it.
//
// The script has the functions pid, which writes the number of its process to a
// file, follow, which writes what comes into the Stream at its argument and ends
// with it, and hang, which writes the number of a process to a file and stays.
func Program(tb testing.TB, path, script string) {
	tb.Helper()
	exe, err := shim()
	if err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, withFuncs(script), 0o600); err != nil {
		tb.Fatal(err)
	}
	if b, err := os.ReadFile(path + ".exe"); err == nil && len(b) == len(exe) {
		return // it can be running
	}
	if err := os.WriteFile(path+".exe", exe, 0o600); err != nil {
		tb.Fatal(err)
	}
}

// Only gives a PATH that has the programs in dir, those of env with these names,
// and no others that a test could take for its own. Here it has the folders of Git
// and of its sh, as a program is not found through a link, and git does not work
// through one.
func Only(tb testing.TB, env xdg.Env, dir string, names ...string) string {
	tb.Helper()
	dirs := []string{dir}
	for _, name := range names {
		path, err := run.LookPath(env, name)
		if err != nil {
			tb.Fatal(err)
		}
		dirs = append(dirs, filepath.Dir(path))
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}

// Pipe makes a named pipe. The test is skipped where there are none.
func Pipe(tb testing.TB, _ string) {
	tb.Helper()
	tb.Skip("there are no named pipes among the files")
}

// NeedsModes skips the test where the mode of a file does not say who can read and
// write it, or where that does not hold for this user.
func NeedsModes(tb testing.TB) {
	tb.Helper()
	tb.Skip("the mode of a file does not say who can read and write it")
}

// Stream is what a test writes to a program that follows it, which ends when the
// stream is closed. It is a file here, and another beside it tells that it is
// closed.
type Stream struct{ *os.File }

// funcs are what the scripts of Program can use, see there. The sh of Git has
// numbers of its own for processes, and starts another one for exec. The first line
// takes the arguments from the shim.
const funcs = `eval "set -- $SHIM_ARGS"; unset SHIM_ARGS
pid() { cat /proc/$$/winpid > "$1"; }
hang() { sleep 300 & cat /proc/$!/winpid > "$1"; wait; }
follow() {
	while :; do
		while IFS= read -r line; do printf '%s\n' "$line"; done
		[ -e "$1.closed" ] && exit
		sleep 0.02
	done < "$1"
}
`

// Runs tells whether there is a process with this number.
func Runs(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid)) //nolint:gosec // it is one of a process
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	// One that was ended can take a moment for it.
	s, err := windows.WaitForSingleObject(h, 2000)
	return err == nil && s == uint32(windows.WAIT_TIMEOUT)
}

// NewStream makes a stream at path.
func NewStream(tb testing.TB, path string) Stream {
	tb.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		tb.Fatal(err)
	}
	s := Stream{f}
	tb.Cleanup(func() { _ = s.Close() })
	return s
}

// Close ends the program that follows the stream.
func (s Stream) Close() error {
	return errors.Join(s.File.Close(), os.WriteFile(s.Name()+".closed", nil, 0o600))
}
