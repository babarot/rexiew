// Package send is about sending the review comments to a coding agent: which
// agent they go to, the text it gets, the steps of a send, and what was sent
// since rexiew started. It knows neither the screen nor how text gets to an
// agent.
//
// Choose, History and the names of agents are plain memory. Review.Text
// computes, and Run reads and writes files and waits for the agent, so run
// those two beside the screen.
//
// The package logs nothing, and its errors never have the text of a comment or
// of a file in them. As in the comment package, its types leave that text out
// when they are logged, but not from within an unexported field of another.
package send

import (
	"path/filepath"
	"regexp"
	"slices"

	"github.com/babarot/rexiew/internal/text"
)

// State is what an agent says it does.
type State string

const (
	// Blocked is the state of an agent that waits for an answer. Text that is
	// pasted then ends up in the answer.
	Blocked State = "blocked"
	Working State = "working"
	// Finished is at rest, after something it did.
	Finished State = "done"
)

// Agent is a coding agent in the session of the terminal, as the terminal
// tells of it. All of its text is from others.
type Agent struct {
	// ID is that of its block, and is not shown.
	ID string
	// Label is that of the block, App the name the agent gives itself, and Tab
	// the label of its tab.
	Label, App, Tab string
	State           State
	// Folder is where it works. FolderKnown is false while that is not known.
	Folder      string
	FolderKnown bool
	// Root is the real path of the top folder of the worktree that Folder is
	// in, as Git tells it, and empty when it is in none. RootKnown is false
	// while that is not known.
	Root      string
	RootKnown bool
}

// noName are what the terminal calls a tab that nobody named.
var noName = regexp.MustCompile(`^Window [0-9a-f]+$`)

func line(s string) text.Line { return text.CleanAll(s).Line() }

// Name is what to call the agent: the label of its block when someone gave it
// one, and else its app. The terminal labels every block "shell" by itself.
func (a Agent) Name() text.Line {
	if l := line(a.Label); l != (text.Line{}) && l != text.Const("shell") {
		return l
	}
	if app := line(a.App); app != (text.Line{}) {
		return app
	}
	return text.Const("agent")
}

// AppBeside is the app, for where it is shown beside the name. It is empty
// when that is the name already.
func (a Agent) AppBeside() text.Line {
	if app := line(a.App); app != a.Name() {
		return app
	}
	return text.Line{}
}

// TabName is what tells agents of one name apart: the label of the tab when
// someone gave it one, and else the last part of the folder. The terminal
// labels a tab "Window 58934eac" by itself.
func (a Agent) TabName() text.Line {
	tab := line(a.Tab)
	if tab != (text.Line{}) && !noName.MatchString(tab.String()) {
		return tab
	}
	if a.FolderKnown && a.Folder != "" {
		return text.Name(filepath.Base(a.Folder))
	}
	return tab
}

// Title is the name with the tab, as in "claude · cart-total".
func (a Agent) Title() text.Line {
	if tab := a.TabName(); tab != (text.Line{}) {
		return text.Concat(a.Name(), text.Const(" · "), tab)
	}
	return a.Name()
}

// StateWords is the state in words.
func (a Agent) StateWords() text.Line {
	if a.State == Blocked {
		return text.Const("at a prompt")
	}
	return line(string(a.State))
}

// Where is where an agent works, seen from the worktree under review.
type Where uint8

// The order is that of the list.
const (
	Inside Where = iota
	// Unknown is for an agent whose folder or worktree is not known. It can be
	// at anything, so it never gets the comments unless it is picked.
	Unknown
	// Outside is also an agent in another worktree or repository that is in a
	// folder of this one.
	Outside
)

func (a Agent) where(worktree string) Where {
	switch {
	case !a.FolderKnown || !a.RootKnown || worktree == "":
		return Unknown
	case a.Root == worktree:
		return Inside
	}
	return Outside
}

// Option is an agent the user can pick.
type Option struct {
	Agent
	Where Where
	// Beside tells that rexiew was opened beside it.
	Beside bool
}

// Choice is where the comments go. The zero Choice is that there is no agent.
type Choice struct {
	// To is who gets the comments without asking, when One is set.
	To  Agent
	One bool
	// Options are the agents to pick from, also when One is set: the user can
	// ask for the list. There are none when there is no agent.
	Options []Option
	// NoneInside tells that no agent is known to work in the worktree. All
	// agents of the session are among the Options then.
	NoneInside bool
}

// Choose finds who gets the comments: the agent whose ID is beside, which
// rexiew was opened beside, and else the only one in the worktree.
//
// An agent that is not known to work in the worktree is never sent to without
// asking, not even the one beside: its block can have another agent by now, and
// one at other work is the worst to get the comments. When it is the one beside
// who is not known to be here, the user is asked, as the only other agent is
// not who rexiew was opened for.
//
// agents are all of the session in the order to show them, without this and
// any other program that only shows a diff. beside can be empty. worktree is
// the real path of its top folder.
func Choose(agents []Agent, beside, worktree string) Choice {
	var c Choice
	var all, here []Option
	besideAway := false
	for _, a := range agents {
		o := Option{Agent: a, Where: a.where(worktree), Beside: beside != "" && a.ID == beside}
		all = append(all, o)
		if o.Where == Inside {
			here = append(here, o)
		}
		if o.Beside {
			c.To, c.One = a, o.Where == Inside
			besideAway = !c.One
		}
	}
	if !c.One && !besideAway && len(here) == 1 {
		c.To, c.One = here[0].Agent, true
	}
	if !c.One {
		c.To = Agent{}
	}
	c.NoneInside = len(all) > 0 && len(here) == 0
	if len(here) > 0 {
		// Those at other work are of no use here, but the one beside is there
		// to be found.
		all = slices.DeleteFunc(all, func(o Option) bool { return o.Where == Outside && !o.Beside })
	}
	slices.SortStableFunc(all, func(a, b Option) int { return int(a.Where) - int(b.Where) })
	c.Options = all
	return c
}

// Cursor is the option to begin at: the agent last sent to, else the one
// beside, else the first.
func (c Choice) Cursor(last string) int {
	at := 0
	for n, o := range c.Options {
		switch {
		case last != "" && o.ID == last:
			return n
		case o.Beside:
			at = n
		}
	}
	return at
}

// Words is the choice for the header, after "send → ".
func (c Choice) Words() text.Line {
	switch {
	case c.One:
		return c.To.Title()
	case len(c.Options) == 0:
		return text.Const("no agent")
	}
	return text.Concat(text.Const("pick one of "), text.Int(len(c.Options)))
}
