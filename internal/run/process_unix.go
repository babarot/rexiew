//go:build unix

package run

import (
	"os"
	"os/exec"
	"syscall"
)

// NonBlock is a flag for os.OpenFile that opens a named pipe without waiting
// for another program to open its other end.
const NonBlock = syscall.O_NONBLOCK

// group is a program with what it started, to stop them.
type group struct {
	cmd *exec.Cmd
	own bool // it has a process group of its own
}

// newGroup is to be made before cmd starts.
func newGroup(cmd *exec.Cmd, own bool) *group {
	if own {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	return &group{cmd, own}
}

// started is to be called once the program runs.
func (g *group) started() {}

// stop tells the program to end, and with a group of its own also what it
// started. SIGTERM lets git remove its lock files, which SIGKILL would leave.
func (g *group) stop() error {
	if !g.own {
		return g.cmd.Process.Signal(syscall.SIGTERM)
	}
	if syscall.Kill(-g.cmd.Process.Pid, syscall.SIGTERM) != nil {
		return os.ErrProcessDone // it is all ours, so none of it is left
	}
	return nil
}

// killRest kills what is left of a group that was stopped.
func (g *group) killRest() {
	if g.own && g.cmd.Process != nil {
		_ = syscall.Kill(-g.cmd.Process.Pid, syscall.SIGKILL)
	}
}

// close is for the end, whatever still runs.
func (g *group) close() {}

// executable tells whether path is a program, and gives the path of its file.
func executable(path string) (string, bool) {
	fi, err := os.Stat(path)
	return path, err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0
}

// hangUp tells p that its terminal is gone.
func hangUp(p *os.Process) error { return p.Signal(syscall.SIGHUP) }

// detach makes cmd start without the terminal of this process.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
