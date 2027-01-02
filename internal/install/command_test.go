package install

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// The command of a layout, and of a session on another machine, looks for
// rexiew where it runs, so it is run here by a real sh.
func TestCommandFindsRexiew(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the command is for the sh of macOS and Linux")
	}
	for _, tt := range []struct {
		name           string
		atPath, inPATH bool
		want           string
	}{
		{"at the path of the module", true, false, "path"},
		{"in PATH", false, true, "PATH"},
		{"the path comes first", true, true, "path"},
		{"nowhere", false, false, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			program := filepath.Join(t.TempDir(), `a "quoted" \ $(name)`)
			dir := t.TempDir()
			fake := func(path, says string) {
				script := "#!/bin/sh\nprintf '%s\\n' " + says + " \"$@\"\n"
				if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if tt.atPath {
				fake(program, "path")
			}
			if tt.inPATH {
				fake(filepath.Join(dir, "rexiew"), "PATH")
			}

			argv := append(layoutCommand(t, program), "--agent", "a b")
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin"}
			var stdout, stderr strings.Builder
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()

			if tt.want != "" {
				if want := tt.want + "\n--agent\na b\n"; err != nil || stdout.String() != want {
					t.Errorf("it printed %q with the error %v (%s), want %q", stdout.String(), err, stderr.String(), want)
				}
				return
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 127 {
				t.Errorf("the error is %v, want the exit code 127", err)
			}
			if !strings.Contains(stderr.String(), "rexiew was not found on ") || !strings.Contains(stderr.String(), program) {
				t.Errorf("it says %q, want that rexiew was not found, and the path", stderr.String())
			}
		})
	}
}

// layoutCommand is what command() of the module for program returns.
func layoutCommand(t *testing.T, program string) []string {
	t.Helper()
	l := lua.NewState()
	defer l.Close()
	if err := l.DoString(moduleFor(program)); err != nil {
		t.Fatal(err)
	}
	if err := l.CallByParam(lua.P{Fn: l.GetField(l.Get(-1), "command"), NRet: 1, Protect: true}); err != nil {
		t.Fatal(err)
	}
	var argv []string
	l.CheckTable(-1).ForEach(func(_, word lua.LValue) { argv = append(argv, word.String()) })
	return argv
}
