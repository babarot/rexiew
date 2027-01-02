package rex

import "time"

// A shell without job control, as one that runs a script, keeps the programs
// it starts in its own process group. Rex then takes the shell for what is in
// the foreground, and does not tell of the program. Only the system does.

// shell is a shell that has the terminal of a block, and what is found out about
// it.
type shell struct {
	block string
	pid   int
	// tty is the terminal it is in, which stays the same. It is asked for when
	// it is empty.
	tty string
	// began is when the program began that the shell waits for in a script. It
	// is zero when the shell takes its commands from the terminal, whatever
	// else it runs, and when it runs nothing.
	began time.Time
}
