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

// terminate tells p to end. SIGTERM lets git remove its lock files, which
// SIGKILL would leave.
func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }

// hangUp tells p that its terminal is gone.
func hangUp(p *os.Process) error { return p.Signal(syscall.SIGHUP) }

// ownGroup makes cmd start in a process group of its own.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// terminateGroup is terminate for the group of p, which ownGroup made.
func terminateGroup(p *os.Process) error {
	if syscall.Kill(-p.Pid, syscall.SIGTERM) != nil {
		return os.ErrProcessDone // it is all ours, so none of it is left
	}
	return nil
}

// killGroup kills what is left of the group of p.
func killGroup(p *os.Process) { _ = syscall.Kill(-p.Pid, syscall.SIGKILL) }

// detach makes cmd start without the terminal of this process.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
