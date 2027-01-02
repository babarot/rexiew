package rex

import (
	"cmp"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/text"
)

// Agent is a coding agent in a pane of the session: a program that tells Rex
// how it is doing. Two are equal when nothing of them differs.
type Agent struct {
	// Block is the ID of its pane.
	Block string
	// Label is the name the user gave the pane, empty when it has only the one
	// that Rex gives.
	Label text.Line
	// App is what the program calls itself, and is never empty.
	App text.Line
	// Tab is the name the user gave the tab, empty as Label is.
	Tab   text.Line
	State State
	// Dir is the folder it works in, and empty when that is not known: for one
	// on another machine, and for one that Rex does not tell the process of,
	// since the folder may be that of something else. Such an agent may not
	// even be there, and is for the user to choose, not for rexiew. Dir is a
	// path to use; draw it through text.Name.
	Dir string
	// Root is the top folder of the working tree that Dir is in, a real path,
	// and empty when Dir is in none. It means something only with RootKnown.
	Root      string
	RootKnown bool
}

// State is what an agent is doing.
type State string

const (
	Idle    State = "idle"
	Working State = "working"
	Done    State = "done"  // idle, with a result the user has not looked at
	Failed  State = "error" // stopped by a failure
	// Blocked is waiting for an answer of the user, at a prompt that would
	// take a pasted text for it.
	Blocked State = "blocked"
)

// known is s, or Idle for a state this version does not know, as Rex asks its
// clients to take it.
func (s State) known() State {
	switch s {
	case Working, Done, Failed, Blocked:
		return s
	}
	return Idle
}

// notAgents are the programs that tell Rex how they are doing as an agent does
// and show a diff: rexiew itself, and the other one its users may have open
// beside it.
var notAgents = [...]string{"rexiew", "rexdiff"}

// record is a status that a program reported.
type record struct {
	ID           string `json:"id"` // empty for the program itself
	State        State  `json:"state"`
	App          string `json:"app"`
	EffectiveApp string `json:"effective_app"`
	// Owner is the process in the foreground when the report came.
	Owner *process `json:"owner"`
	// UpdatedAt is when it came, by the clock of the machine of the block.
	UpdatedAt string `json:"updated_at"`
}

// isAfter tells whether r came after a program began, which is known to the
// second. One that began in the second of the report counts, as an agent may
// report at once and then wait. When it is one that a script started right
// after the agent ended, it is still no shell that waits for a command.
func (r *record) isAfter(began time.Time) bool {
	at, err := time.Parse(time.RFC3339, r.UpdatedAt)
	return err == nil && !began.IsZero() && !at.Before(began)
}

// app is the name of the agent that r is from. ok is false when r, which may
// be nil, is from none.
func (r *record) app() (name text.Line, ok bool) {
	if r == nil {
		return text.Line{}, false
	}
	name = line(cmp.Or(r.EffectiveApp, r.App))
	for _, s := range notAgents {
		if name.String() == s {
			return name, false
		}
	}
	return name, name.String() != ""
}

// line is a name from Rex, fit for one row of the screen.
func line(s string) text.Line { return text.Clean(s).Line() }

type process struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

// processes are what runs in a block.
type processes struct {
	Foreground *process  `json:"foreground"`
	Ancestors  []process `json:"ancestors"` // of Foreground, nearest first
	Child      *process  `json:"child"`     // what the terminal started
}

// runs tells whether the program that reported r still has the terminal. Rex
// can keep a status after its program ended, and a text would then go to the
// shell. sure is false when Rex does not tell whose report it was: all that is
// known then is that something other than a shell is there.
//
// When a shell reported, began is when the program began that it runs, as
// shell.began. For a block on another machine, where that cannot be
// asked, local is false.
func (p processes) runs(r *record, local bool, began time.Time) (there, sure bool) {
	switch {
	case p.Foreground == nil:
		return false, false
	case r.Owner == nil:
		return !p.Foreground.isShell(), false
	case !p.shellReports(r):
		there = r.Owner.is(p.Foreground)
	case local:
		there = r.isAfter(began)
	default:
		there = p.inShell()
	}
	return there, there
}

// shellReports tells whether r is from a shell that has the terminal. It may
// run a script that started the agent. It may also be the shell of the user,
// which can seem to report what a program said as it ended.
func (p processes) shellReports(r *record) bool {
	return r != nil && r.Owner.is(p.Foreground) && p.Foreground.isShell()
}

// inShell tells whether the foreground was started from a shell. When it is one
// itself, it most likely runs a script then, as those that start an agent are.
// The shell of the pane is started by the terminal or by login.
func (p processes) inShell() bool {
	return slices.ContainsFunc(p.Ancestors, func(q process) bool { return q.isShell() && q.Name != "login" })
}

// is tells whether p and q are one process. The name counts too, as the system
// uses a number again.
func (p *process) is(q *process) bool {
	return p != nil && q != nil && p.PID == q.PID && p.Name == q.Name
}

// same is is, but holds for two that are not known as well.
func (p *process) same(q *process) bool { return p == nil && q == nil || p.is(q) }

// isShell tells whether p is a shell, or login, which starts one.
func (p *process) isShell() bool {
	switch strings.TrimSuffix(strings.ToLower(strings.TrimPrefix(p.Name, "-")), ".exe") {
	case "sh", "bash", "zsh", "fish", "dash", "ash", "busybox", "ksh", "mksh", "csh", "tcsh",
		"nu", "elvish", "xonsh", "pwsh", "powershell", "cmd", "login":
		return true
	}
	return false
}

// dir is the folder the program works in: its own, or else that of the shell
// it was started from, where that one knows. The child is not always that shell, as a login shell on
// macOS runs under login.
func (p processes) dir() string {
	from := []process{}
	if p.Foreground != nil {
		from = append(from, *p.Foreground)
	}
	if shellKnowsDir {
		from = append(from, p.Ancestors...)
		if p.Child != nil {
			from = append(from, *p.Child)
		}
	}
	for _, q := range from {
		if q.Cwd != "" {
			return path(q.Cwd)
		}
	}
	return ""
}

// path is a folder from Rex, which may be a file URL, and empty when it is not
// an absolute path.
func path(s string) string {
	if strings.HasPrefix(s, "file://") {
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		s = u.Path
		if drive := strings.TrimPrefix(s, "/"); filepath.VolumeName(drive) != "" {
			s = drive // file:///C:/work
		}
	}
	if !filepath.IsAbs(s) {
		return ""
	}
	return filepath.Clean(s)
}

// view is which blocks a session has, in the order of the screen.
type view struct {
	Session string `json:"session_id"`
	Windows []struct {
		ID     string `json:"window_id"`
		Label  string `json:"label"`
		Layers []struct {
			Blocks []struct {
				ID      string `json:"block_id"`
				Label   string `json:"label"`
				Creator string `json:"creator_name"`
				Host    string `json:"host_id"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

// pane is a terminal of a view.
type pane struct {
	id         string
	label, tab text.Line // empty for the ones that Rex gives
	local      bool      // on the machine that rexiew is on
}

const (
	terminal     = "com.superlogical.terminal"
	defaultLabel = "shell"
	defaultTab   = "Window " // and the end of the ID of the window
)

// panes are the terminals of v other than self.
func (v view) panes(self string) []pane {
	var out []pane
	var hosts []string
	here := ""
	for _, w := range v.Windows {
		tab := w.Label
		if id, ok := strings.CutPrefix(tab, defaultTab); ok && len(id) >= 4 && strings.HasSuffix(w.ID, id) {
			tab = ""
		}
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.ID == self {
					here = b.Host
				}
				if b.ID == self || b.ID == "" || b.Creator != terminal {
					continue
				}
				label := b.Label
				if label == defaultLabel {
					label = ""
				}
				out = append(out, pane{id: b.ID, label: line(label), tab: line(tab)})
				hosts = append(hosts, b.Host)
			}
		}
	}
	for i := range out {
		out[i].local = hosts[i] == here
	}
	return out
}
