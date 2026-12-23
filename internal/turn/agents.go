package turn

// State is what an agent says it does.
type State string

const (
	Idle    State = "idle"
	Done    State = "done"
	Working State = "working"
)

// Agent is a coding agent in the session of the terminal.
type Agent struct {
	State State
	// Folder is where it works, and empty when the terminal does not tell, as
	// for an agent on another machine. Such an agent counts as one elsewhere.
	Folder string
	// Root is the top folder of the working tree that Folder is in, and empty
	// when it is in none. RootKnown is false while it is looked up. That holds
	// back what depends on it, but only for a while: see Do.Again.
	Root      string
	RootKnown bool
}

// place is whether an agent works in the working tree under review.
type place int

const (
	unknown place = iota
	here
	elsewhere
)

func (a Agent) place(root string) place {
	switch {
	case a.Folder == "":
		return elsewhere
	case !a.RootKnown:
		return unknown
	case a.Root == root:
		return here
	}
	return elsewhere
}

// activity is what the agents of a working tree do together. The order counts:
// more agents can only raise it.
type activity int

const (
	resting activity = iota // or there is no agent
	// held is that none works, but one is not done either, such as one that
	// waits for an answer. It goes on with what it was at.
	held
	working
)

func (s State) activity() activity {
	switch s {
	case Working:
		return working
	case Idle, Done:
		return resting
	}
	return held
}

// together is what the agents of root do. An agent whose place is not known
// may be one of them or not. When that makes a difference sure is false, and
// the answer has to wait: to count it out would take the moment its place is
// found for the moment it began to work.
func together(root string, agents []Agent) (a activity, sure bool) {
	least, most := resting, resting
	for _, one := range agents {
		does := one.State.activity()
		switch one.place(root) {
		case here:
			least, most = max(least, does), max(most, does)
		case unknown:
			most = max(most, does)
		}
	}
	return least, least == most
}
