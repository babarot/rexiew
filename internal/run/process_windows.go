package run

import (
	"os"
	"os/exec"
	"syscall"
)

// NonBlock is no flag here: a named pipe is not among the files.
const NonBlock = 0

// A program cannot be told to end here, only be ended. What it started goes on.

func terminate(p *os.Process) error { return p.Kill() }

func hangUp(p *os.Process) error { return p.Kill() }

// ownGroup makes cmd start in a process group of its own, which ctrl+c in the
// terminal does not reach.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

func terminateGroup(p *os.Process) error { return p.Kill() }

func killGroup(p *os.Process) { _ = p.Kill() }

// detach makes cmd start without the console of this process.
func detach(cmd *exec.Cmd) {
	const detachedProcess = 0x8
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess}
}
