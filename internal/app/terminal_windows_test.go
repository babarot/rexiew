package app

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// allowed is what rexiew needs in its environment to run at all.
var allowed = []string{previewEnv + "=1"}

// homeName is the variable that is named when there is no home.
const homeName = "%USERPROFILE%"

// notAFolder is why nothing can be made below a file.
const notAFolder = ""

// homeKey is that variable, and configIn where the settings are below it.
const (
	homeKey  = "USERPROFILE"
	configIn = "AppData/Roaming"
)

// homeEnv has rexiew keep its files in home and tmp, in the folders they are in on
// Unix, where the tests look for them.
func homeEnv(t *testing.T, home, tmp string) []string {
	t.Helper()
	return []string{"USERPROFILE=" + home, "TMP=" + tmp, "TEMP=" + tmp, "SystemRoot=" + os.Getenv("SystemRoot"), previewEnv + "=1",
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state")}
}

// terminal is the one that a program of a test runs in: a pseudo console, as Rex
// has for a pane. Closing it ends the programs in it at once.
type terminal struct {
	console windows.Handle
	in, out *os.File
	closes  func()
}

func (t *terminal) Read(b []byte) (int, error)  { return t.out.Read(b) }
func (t *terminal) Write(b []byte) (int, error) { return t.in.Write(b) }

// startIn starts cmd in a new terminal. The os/exec package knows of no pseudo
// console, so the process is made here and given to cmd to wait for.
func startIn(cmd *exec.Cmd, cols, rows int) (*terminal, error) {
	var inRead, inWrite, outRead, outWrite windows.Handle
	if err := errors.Join(windows.CreatePipe(&inRead, &inWrite, nil, 0), windows.CreatePipe(&outRead, &outWrite, nil, 0)); err != nil {
		return nil, err
	}
	t := &terminal{in: os.NewFile(uintptr(inWrite), "in"), out: os.NewFile(uintptr(outRead), "out")}
	err := windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, inRead, outWrite, 0, &t.console) //nolint:gosec // small
	// The console has its own of these.
	_, _ = windows.CloseHandle(inRead), windows.CloseHandle(outWrite)
	if err != nil {
		return nil, err
	}
	t.closes = sync.OnceFunc(func() { windows.ClosePseudoConsole(t.console) })

	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, err
	}
	defer attrs.Delete()
	// The value is the handle itself, and not where it is.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&t.console)), unsafe.Sizeof(t.console)); err != nil {
		return nil, err
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES // none, else it has those of the tests
	program, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		return nil, err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(cmd.Args))
	if err != nil {
		return nil, err
	}
	dir, err := windows.UTF16PtrFromString(cmd.Dir)
	if err != nil {
		return nil, err
	}
	env := environment(cmd.Env)
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(program, line, nil, nil, false, windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT,
		&env[0], dir, &si.StartupInfo, &pi); err != nil {
		return nil, err
	}
	cmd.Process, err = os.FindProcess(int(pi.ProcessId))
	_, _ = windows.CloseHandle(pi.Thread), windows.CloseHandle(pi.Process)
	return t, err
}

// environment is env as CreateProcess takes it: the last of two counts, in order,
// and each ends with a zero, as does the whole.
func environment(env []string) []uint16 {
	last := map[string]string{}
	for _, v := range env {
		name, _, _ := strings.Cut(v, "=")
		last[strings.ToUpper(name)] = v
	}
	var names []string
	for name := range last {
		names = append(names, name)
	}
	slices.Sort(names)
	var out []uint16
	for _, name := range names {
		out = append(append(out, utf16.Encode([]rune(last[name]))...), 0)
	}
	return append(out, 0)
}

func (t *terminal) resize(cols, rows int) error {
	return windows.ResizePseudoConsole(t.console, windows.Coord{X: int16(cols), Y: int16(rows)}) //nolint:gosec // small
}

// left tells nothing: a pseudo console writes what it makes of the output, with
// modes of its own.
func (*terminal) left(*program) []string { return nil }

// close ends the reading of it too. What is read is not closed here, as that
// would wait for a read that goes on.
func (t *terminal) close() {
	t.closes()
	_ = t.in.Close()
}

var _ io.ReadWriter = (*terminal)(nil)

// terminates skips the test, as nothing asks a program to end here.
func (p *program) terminates() {
	p.t.Helper()
	p.t.Skip("there is no signal that asks a program to end")
}

// fromOutside are the ways to end a program from outside after which it tidies
// up. There are none: one whose terminal closes is ended at once.
var fromOutside = map[string]func(*program){}

func hangUpAll(p *program) { p.terminates() }

// link has the program at path be found by the name in dir. A link to a program
// is none here.
func link(t *testing.T, path, dir, name string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, name+".exe"), b, 0o700)
	}
	if err != nil {
		t.Fatal(err)
	}
}
