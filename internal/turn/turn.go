// Package turn finds out what the last turn of the agents changed: when a turn
// begins and ends, and whether a snapshot of the working tree shows how it was
// when the turn began.
//
// A turn begins when the agents of a working tree go from resting to working,
// and ends when all of them rest again. The Tracker is told of what happens
// and answers with what to do. It has no clock and runs nothing, so every
// order of events can be tested.
package turn

import "time"

// before is how long an agent may have been writing when the terminal first
// tells that it works.
const before = time.Second

// patience is how long the lookup of an agent's working tree can hold back what
// depends on it. After that the agent counts as one elsewhere.
const patience = 10 * time.Second

// Do is what the caller has to do after it told the Tracker something. The
// zero value is nothing.
type Do struct {
	// Snapshot, unless zero, asks for a snapshot of the working tree, taken at
	// once, and whether a file was written from From until the snapshot was
	// done. The answer goes to Taken with this number.
	//
	// A file has only the time of its last write. One written while the snapshot
	// was taken and once more after it cannot be told from one written after it
	// alone, so any write from From on is to count. To look right after the
	// snapshot keeps those few that count for nothing.
	Snapshot int
	From     time.Time
	// Compare, unless zero, asks for a snapshot, taken from now on, to compare
	// with the start of the turn. It goes to Compared with this number.
	//
	// The Tracker asks for the next one as soon as it has the answer, for as
	// long as an agent writes the same files again. So the caller has to pace
	// them: when Wrote or Compared asks, it waits a while before it takes the
	// snapshot. When Agents or Taken asks, the turn is over, and the snapshot is
	// to be taken at once, before the user writes. A Compare that waits then is
	// of no use any more.
	Compare int
	// Again, unless zero, is when to call Agents again with the agents as they
	// are then, if nothing had them told before: it is not known yet where one
	// of them works, and by then that no longer holds anything back.
	Again time.Time
	// Changed tells that Last is another one than before: keep it for the next
	// run, and read again what is shown of the last turn.
	Changed bool
}

// Known is whether the start of the last turn is known.
type Known int

const (
	// None is that no turn that changed something was seen.
	None Known = iota
	// Missed is that the last turn was under way before a snapshot could be
	// taken, or that a file was written while it was.
	Missed
	// Ready is that Last.Tree is how the files were.
	Ready
)

// Last is the last turn that changed something, or that may have.
type Last struct {
	Known Known
	Tree  string // the snapshot of its start, with Ready only
	// Running is whether it still goes on.
	Running bool
}

// Tracker follows the turns in one working tree. It is for one goroutine.
type Tracker struct {
	root string

	// fresh is that the agents were not seen yet, or not since the connection
	// was lost: a turn may have begun in between.
	fresh bool
	phase phase
	// left is when the agents were first seen not to rest. It is zero while
	// they rest.
	left time.Time
	here bool
	// looked are the folders of which it is looked up what working tree they
	// are in, while an agent there does not rest.
	looked map[string]lookup

	turns int // the number of the last turn that was seen to begin, or missed
	now   *run
	jobs  int
	// starts and compares are the turns that wait for an answer.
	starts, compares map[int]*run

	last   Last
	began  time.Time // when the turn that last is about did, or zero
	lastOf int       // the number of that turn
	// another is that Saved told of it.
	another bool
	// gap is the number of the last turn that was on or over when the agents were
	// lost, or 0 before they were seen first. A turn that nobody saw may have come
	// after it.
	gap int
}

// lookup is about the agents in one folder.
type lookup struct {
	since time.Time // when one was first seen not to rest
	// fresh is that they may have begun before that, as Tracker.fresh.
	fresh bool
}

func (l lookup) over(now time.Time) bool { return !now.Before(l.since.Add(patience)) }

type phase int

const (
	unseen phase = iota
	rest
	// inTurn is in a turn that was seen to begin.
	inTurn
	// amid is in a turn that was not, or that there is none of yet.
	amid
	// unsure is not resting after a time without a connection, though they
	// rested before it.
	unsure
)

// run is a turn that was seen to begin.
type run struct {
	n     int
	began time.Time
	tree  string // the snapshot of its start; empty until it is taken
	ended bool
	// wrote is that files changed since the last comparison began.
	wrote     bool
	comparing int // the number of the comparison under way
	settled   bool
}

// New makes a Tracker for the working tree whose top folder is root, a real
// path.
func New(root string) *Tracker {
	return &Tracker{root: root, fresh: true, starts: map[int]*run{}, compares: map[int]*run{}, looked: map[string]lookup{}}
}

// Saved tells of the last turn that another run saw, with the tree it began
// with. It is of no use when this one saw a turn since it follows the agents. It
// reports whether Last is another one than before.
func (t *Tracker) Saved(tree string, began time.Time) (changed bool) {
	if t.Seen() || tree == "" {
		return false
	}
	l := Last{Known: Ready, Tree: tree}
	changed = t.last != l
	t.last, t.began, t.lastOf, t.another = l, began, t.gap, true
	return changed
}

// Began is when the turn of Last did, and zero when that is not known.
func (t *Tracker) Began() time.Time { return t.began }

// OfAnother tells whether Last is what Saved told.
func (t *Tracker) OfAnother() bool { return t.another }

// Seen tells whether Last is about a turn that began since the agents are
// followed without a gap, so that no other can have come after it unseen.
func (t *Tracker) Seen() bool { return t.last.Known != None && t.lastOf > t.gap }

// Unseen tells whether a turn may be on that was not seen to begin. After the
// agents were lost in a turn, one that works may be in another by now.
func (t *Tracker) Unseen() bool {
	return t.fresh || t.phase != rest && t.phase != inTurn || t.now != nil && t.now.n <= t.gap
}

// Current tells whether no turn after that of Last can have changed anything
// yet, as far as this Tracker followed the agents.
func (t *Tracker) Current() bool {
	if t.Unseen() || t.now != nil && !t.now.settled {
		return false
	}
	return len(t.starts) == 0 && len(t.compares) == 0
}

// Last is the last turn as far as it is known.
func (t *Tracker) Last() Last {
	l := t.last
	l.Running = l.Known != None && t.lastOf > 0 && t.lastOf == t.turns && (t.phase == inTurn || t.phase == amid)
	return l
}

// AgentHere tells whether an agent is known to work in this working tree.
func (t *Tracker) AgentHere() bool { return t.here }

// Lost tells that the agents cannot be followed for now. What they do next may
// have begun in the meantime.
func (t *Tracker) Lost() {
	t.fresh, t.gap = true, t.turns
	t.left = time.Time{}
	clear(t.looked)
}

// Agents tells of all agents of the session. now is when the terminal told of
// these states, and not when the caller comes to pass them on: a turn that is
// taken to begin too late has a snapshot that seems good and is not. Agents of
// other working trees may be among them, and none is an answer too.
func (t *Tracker) Agents(now time.Time, agents []Agent) Do {
	agents, reach, again := t.lookUp(now, agents)
	does, sure := together(t.root, agents)
	switch {
	case does == resting && sure:
		t.left = time.Time{}
	case does != resting:
		if t.left.IsZero() {
			t.left = now
		}
		if !reach.since.IsZero() && reach.since.Before(t.left) {
			t.left = reach.since
		}
	}
	if !sure {
		return Do{Again: again}
	}
	fresh := t.fresh || reach.fresh
	t.fresh = false
	switch does {
	case resting:
		was := t.phase
		t.phase = rest
		if was == inTurn {
			return t.end()
		}
	case held:
		// One that waits right after a rest was at work in between, too
		// shortly to be told of. Its turn begins when it is seen to work.
		switch {
		case t.phase == unseen:
			t.phase = amid
		case t.phase == rest && fresh:
			t.phase = unsure
		}
	case working:
		switch {
		case t.phase == rest && !fresh:
			return t.begin()
		case t.phase == rest || t.phase == unsure:
			t.phase = amid
			t.turns++
			return Do{Changed: t.settle(&run{n: t.turns, began: t.left}, Last{Known: Missed})}
		case t.phase == unseen:
			t.phase = amid
		}
	}
	return Do{}
}

// lookUp gives the agents without those whose working tree is not found in
// time, and sets t.here. reach is since when one that is found to be here now,
// or that may be, did not rest without being told of. again is when the next
// one is given up.
func (t *Tracker) lookUp(now time.Time, agents []Agent) (rest []Agent, reach lookup, again time.Time) {
	t.here = false
	looked := map[string]lookup{}
	add := func(l lookup) {
		if reach.since.IsZero() || l.since.Before(reach.since) {
			reach.since = l.since
		}
		reach.fresh = reach.fresh || l.fresh
	}
	for _, a := range agents {
		at := a.place(t.root)
		t.here = t.here || at == here
		l, known := t.looked[a.Folder]
		if at == here && known {
			add(l)
		}
		if at != unknown || a.State.activity() == resting {
			rest = append(rest, a)
			continue
		}
		if !known {
			l = lookup{now, t.fresh}
		}
		looked[a.Folder] = l
		if l.over(now) {
			continue
		}
		rest = append(rest, a)
		add(l)
		if end := l.since.Add(patience); again.IsZero() || end.Before(again) {
			again = end
		}
	}
	t.looked = looked
	return rest, reach, again
}

func (t *Tracker) begin() Do {
	t.phase = inTurn
	t.turns++
	t.now = &run{n: t.turns, began: t.left}
	t.jobs++
	t.starts[t.jobs] = t.now
	return Do{Snapshot: t.jobs, From: t.left.Add(-before)}
}

// end ends the turn. When its first snapshot is not there yet, there is
// nothing to compare with before it comes.
func (t *Tracker) end() Do {
	r := t.now
	t.now = nil
	r.ended = true
	if r.tree == "" || r.settled {
		return Do{}
	}
	return t.compare(r)
}

func (t *Tracker) compare(r *run) Do {
	delete(t.compares, r.comparing) // no answer to that one counts any more
	t.jobs++
	r.comparing, r.wrote = t.jobs, false
	t.compares[t.jobs] = r
	return Do{Compare: t.jobs}
}

// Taken answers Do.Snapshot. wrote is whether a file was written in the time
// it asked about. err is why one of the two is not known.
func (t *Tracker) Taken(job int, tree string, wrote bool, err error) Do {
	r := t.starts[job]
	if r == nil {
		return Do{}
	}
	delete(t.starts, job)
	if err != nil || wrote || tree == "" {
		r.settled = true
		return Do{Changed: t.settle(r, Last{Known: Missed})}
	}
	r.tree = tree
	// A turn that is over by now may have written after its snapshot.
	if r.wrote || r.ended {
		return t.compare(r)
	}
	return Do{}
}

// Wrote tells that files of the working tree may have changed.
func (t *Tracker) Wrote() Do {
	r := t.now
	if r == nil || r.settled {
		return Do{}
	}
	if r.tree == "" || r.comparing != 0 {
		r.wrote = true
		return Do{}
	}
	return t.compare(r)
}

// Compared answers Do.Compare. err is why there is no snapshot.
func (t *Tracker) Compared(job int, tree string, err error) Do {
	r := t.compares[job]
	if r == nil {
		return Do{}
	}
	delete(t.compares, job)
	if r.settled {
		return Do{}
	}
	r.comparing = 0
	failed := err != nil || tree == ""
	switch {
	case !failed && tree != r.tree, failed && r.ended:
		// When it cannot be told whether the turn changed anything, it is
		// still the last one, and its start is known.
		r.settled = true
		return Do{Changed: t.settle(r, Last{Known: Ready, Tree: r.tree})}
	case r.ended:
		r.settled = true
	case failed:
		// The next change or the end asks again.
	case r.wrote:
		return t.compare(r)
	}
	return Do{}
}

// settle makes l, which is about r, the last turn. The answers about an
// earlier turn may come after those about a later one.
func (t *Tracker) settle(r *run, l Last) (changed bool) {
	if r.n <= t.lastOf {
		return false
	}
	t.lastOf, t.began, t.another = r.n, r.began, false
	changed = t.last != l
	t.last = l
	return changed
}
