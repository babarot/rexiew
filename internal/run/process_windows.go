package run

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"
)

// NonBlock is no flag here: a named pipe is not among the files.
const NonBlock = 0

// group is a program with what it started, to stop them. A program cannot be
// told to end here, only be ended, and what it started would go on. So it is put
// in a job, where all it starts is from then on.
type group struct {
	cmd *exec.Cmd
	mu  sync.Mutex
	job windows.Handle // 0 when there is none
	in  bool           // the program is in it
}

// newGroup is to be made before cmd starts. With own, ctrl+c in the terminal does
// not reach the program.
func newGroup(cmd *exec.Cmd, own bool) *group {
	if own {
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	}
	g := &group{cmd: cmd}
	// Without a job the program itself can still be ended.
	g.job, _ = windows.CreateJobObject(nil, nil)
	return g
}

// started is to be called once the program runs. What it started before that is
// not in the job.
func (g *group) started() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job == 0 {
		return
	}
	_ = g.cmd.Process.WithHandle(func(h uintptr) {
		g.in = windows.AssignProcessToJobObject(g.job, windows.Handle(h)) == nil
	})
}

// stop ends the program and all it started.
func (g *group) stop() error {
	err := g.cmd.Process.Kill()
	g.killRest()
	return err
}

// killRest ends what is left.
func (g *group) killRest() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.in {
		_ = windows.TerminateJobObject(g.job, 1)
	}
}

// close is for the end, whatever still runs: that goes on without the job.
func (g *group) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job != 0 {
		_ = windows.CloseHandle(g.job)
	}
	g.job, g.in = 0, false
}

// executable tells whether path is a program, and gives the path of its file.
func executable(path string) (string, bool) {
	const ending = ".exe"
	if !strings.EqualFold(filepath.Ext(path), ending) {
		path += ending
	}
	fi, err := os.Stat(path)
	return path, err == nil && fi.Mode().IsRegular()
}

func hangUp(p *os.Process) error { return p.Kill() }

// detach makes cmd start without the console of this process.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
}
