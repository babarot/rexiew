package rex

import (
	"cmp"
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/run"
)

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

// look asks what all of the shells run, which have to be on this machine. It
// gives them back in their order.
//
// Only the processes in their terminals are asked for: ps takes many times as
// long for all there are, or for several by their numbers.
func (c *Client) look(ctx context.Context, shells []shell) ([]shell, error) {
	shells = slices.Clone(shells)
	var ttys []string
	for i := range shells {
		s := &shells[i]
		if s.tty == "" {
			out, err := c.ps(ctx, "-p", strconv.Itoa(s.pid), "-o", "tty=")
			if code, exited := run.ExitCode(err); exited && code == 1 && run.Stderr(err) == "" {
				continue // it has ended
			}
			if err != nil {
				return nil, err
			}
			s.tty = strings.TrimSpace(out)
		}
		if strings.Trim(s.tty, "?-") == "" {
			s.tty = "" // in none
		} else if !slices.Contains(ttys, s.tty) {
			ttys = append(ttys, s.tty)
		}
	}
	if len(ttys) == 0 {
		return shells, nil
	}
	// Every -o apart, as ps takes all after an equals sign for a heading.
	out, err := c.ps(ctx, "-t", strings.Join(ttys, ","), "-ww",
		"-o", "pid=", "-o", "ppid=", "-o", "pgid=", "-o", "stat=", "-o", "lstart=", "-o", "args=")
	if err != nil {
		return nil, err
	}
	t := parsePS(out)
	for i := range shells {
		shells[i].began = t.began(shells[i].pid)
	}
	return shells, nil
}

func (c *Client) ps(ctx context.Context, args ...string) (string, error) {
	out, err := run.Output(ctx, run.Cmd{
		Name: "ps",
		Args: args,
		// The time is written in the language and the time zone of the user.
		Env:     slices.Concat(c.env, []string{"LC_ALL=C", "TZ=UTC0"}),
		Timeout: c.limits.call,
	})
	return string(out), err
}

// running is a process as ps tells of it.
type running struct {
	pid, group int
	began      time.Time // to the second, rounded down
	args       []string  // cut at every space, also at those within one
}

// table is what runs, by the number of the parent. The key 0 also has the
// first process, which has no parent.
type table map[int][]running

// parsePS reads what ps wrote. A line it cannot read is left out, and so is a
// process that ended and only waits for its parent to notice.
func parsePS(out string) table {
	t := table{}
	for l := range strings.Lines(out) {
		// The time is five words, as in "Wed Jan  2 03:04:05 2030".
		const stat, date, args = 3, 4, 9
		f := strings.Fields(l)
		if len(f) <= args || strings.HasPrefix(f[stat], "Z") {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		parent, err2 := strconv.Atoi(f[1])
		group, err3 := strconv.Atoi(f[2])
		began, err4 := time.Parse("Jan 2 15:04:05 2006", strings.Join(f[date+1:args], " "))
		if err1 == nil && err2 == nil && err3 == nil && err4 == nil {
			t[parent] = append(t[parent], running{pid, group, began, f[args:]})
		}
	}
	return t
}

// began is shell.began for the process pid.
func (t table) began(pid int) time.Time {
	for _, all := range t {
		for _, p := range all {
			if p.pid == pid {
				return maps.Clone(t).under(p)
			}
		}
	}
	return time.Time{}
}

// under is when the program began that p waits for in a script. It uses t up.
//
// Only a child counts, or one of a script that p runs in turn: what a program
// started can go on after the program ended, and then belongs to no shell. Of
// several it is the last, since a script goes on to the next only when the one
// before ended or was put in the background.
func (t table) under(p running) time.Time {
	if !p.runsScript() {
		return time.Time{}
	}
	children := slices.DeleteFunc(slices.Clone(t[p.pid]), func(q running) bool {
		return q.group != p.group // not in the foreground
	})
	delete(t, p.pid) // so that it ends, whatever ps wrote
	if len(children) == 0 {
		return time.Time{}
	}
	last := slices.MaxFunc(children, func(a, b running) int {
		return cmp.Or(a.began.Compare(b.began), cmp.Compare(a.pid, b.pid))
	})
	if last.isShell() {
		return t.under(last)
	}
	return last.began
}

func (p running) isShell() bool {
	return (&process{Name: filepath.Base(p.args[0])}).isShell()
}

// runsScript tells whether p is a shell that was given its commands when it was
// started, by -c or as a file, and so never waits for one at a prompt. A shell
// that such a script became by exec has arguments of its own.
//
// After its options comes the command or the file, and a shell at a prompt has
// neither. An option that is not known to take no value is a no, since its
// value would pass for them.
func (p running) runsScript() bool {
	known := "acefhklmnprtuvxBCEHP"
	switch strings.TrimPrefix(filepath.Base(p.args[0]), "-") {
	case "sh", "bash", "zsh", "dash", "ash", "ksh", "mksh":
	case "fish":
		known = "cl"
	default:
		return false // the arguments of others mean something else
	}
	for args := p.args[1:]; len(args) > 0; args = args[1:] {
		switch args[0] {
		case "--":
			return len(args) > 1
		case "--login", "--norc", "--noprofile":
			continue
		}
		flags, ok := strings.CutPrefix(args[0], "-")
		if !ok {
			return !strings.HasPrefix(args[0], "+") // which turns an option off
		}
		// The o can only be the last, which also leaves out the long options
		// that bash takes with one dash, as -norc.
		flags, named := strings.CutSuffix(flags, "o")
		if flags == "" && !named || strings.Trim(flags, known) != "" {
			return false
		}
		if named {
			if known == "cl" || len(args) == 1 {
				return false
			}
			args = args[1:]
			// Zsh reads a name in any case and with any underscores.
			name := strings.ToLower(strings.ReplaceAll(args[0], "_", ""))
			if strings.Contains(name, "interactive") || strings.Contains(name, "stdin") {
				return false
			}
		}
	}
	return false
}
