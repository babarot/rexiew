//go:build windows

// This stands in for a coding agent in a real Rex: it tells Rex how it is doing,
// writes what it is given to a log, and ends with the key q.
package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func main() {
	log, err := os.OpenFile(os.Args[1], os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	// Every key as it comes, and a paste with its brackets.
	if err := windows.SetConsoleMode(windows.Handle(os.Stdin.Fd()), windows.ENABLE_VIRTUAL_TERMINAL_INPUT); err != nil {
		panic(err)
	}
	out := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(out, &mode); err == nil {
		_ = windows.SetConsoleMode(out, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
	fmt.Print("\x1b[?2004h\x1b]7501;state=idle:app=standin\x1b\\the agent is ready\r\n")
	in := os.NewFile(os.Stdin.Fd(), "in")
	for b := make([]byte, 64<<10); ; {
		n, err := in.Read(b)
		if err != nil {
			return
		}
		if string(b[:n]) == "q" {
			fmt.Print("\x1b[?2004l\x1b]7501;state=done:app=standin\x1b\\the agent has ended\r\n")
			return
		}
		_, _ = log.Write(b[:n])
	}
}
