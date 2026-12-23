package turn

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

// world is a working tree with agents, and the caller of a Tracker. It knows
// what the Tracker can only find out.
type world struct {
	r     *rand.Rand
	tr    *Tracker
	now   time.Time
	files int // stands for all contents
	wrote []time.Time
	seen  []Agent   // as last told
	again time.Time // as asked for
	up    bool      // connected

	agents []Agent
	real   []Agent // the same with the places they are really in
	turns  []turnOf
	busy   bool
	rested bool // the rest before the next turn was seen
	jobs   []job
	log    []noted
	// trouble is that the connection is lost and snapshots fail at times.
	trouble bool
}

// turnOf is a turn as it really was.
type turnOf struct {
	began   time.Time
	start   int  // the files when it began
	changed bool // files differed from start at some time in it
	worked  bool // one known to be here was seen to work in it
	// hidden is that no one could tell: an agent of it was never found to be
	// here, or the rest before it was not seen for one that might have been.
	hidden bool
}

type job struct {
	Do
	tree  string // empty until taken
	done  time.Time
	wrote bool
}

// noted is a line of the log, which is only written out when a test fails.
type noted struct {
	at     time.Time
	format string
	args   []any
}

func (w *world) told() string {
	var b strings.Builder
	for _, n := range w.log {
		fmt.Fprintf(&b, n.at.Format("05.0 ")+n.format+"\n", n.args...)
	}
	return b.String()
}

func (w *world) note(format string, args ...any) {
	w.log = append(w.log, noted{w.now, format, args})
}

func (w *world) tree() string { return fmt.Sprint("tree", w.files) }

func (w *world) do(d Do) {
	if d != (Do{}) {
		w.note("  do %+v, last %+v", d, w.tr.Last())
	}
	if d.Snapshot != 0 || d.Compare != 0 {
		w.jobs = append(w.jobs, job{Do: d})
	}
}

// states moves the real turns on. A turn is over when all agents that are
// really here rest.
func (w *world) states() {
	does, _ := together(root, w.real)
	switch {
	case does == resting && w.busy:
		w.busy = false
		w.hide(w.agents)
	case does != resting && !w.busy:
		w.busy = true
		defer func() { w.rested = false }()
		w.turns = append(w.turns, turnOf{began: w.now, start: w.files, hidden: !w.rested})
	}
}

// hide notes the ones of agents that the Tracker will not learn the place of
// before the turn is over.
func (w *world) hide(agents []Agent) {
	for i, a := range agents {
		if a.place(root) == unknown && w.real[i].place(root) == here && len(w.turns) > 0 {
			w.turns[len(w.turns)-1].hidden = true
		}
	}
}

func (w *world) tell() {
	if w.up {
		w.seen = slices.Clone(w.agents)
		w.note("told of %+v", slices.Clone(w.seen))
		does, sure := together(root, w.seen)
		if does == working {
			w.turns[len(w.turns)-1].worked = true
		}
		w.rested = w.rested || does == resting && sure
		d := w.tr.Agents(w.now, w.seen)
		w.again = d.Again
		w.do(d)
	}
}

func (w *world) step() {
	w.now = w.now.Add(time.Duration(1+w.r.Intn(1500)) * time.Millisecond)
	if !w.again.IsZero() && !w.now.Before(w.again) {
		w.tell()
	}
	// The place of one that is here is found in time. One that is not leaves
	// what it did unknown, which is no rule that could be checked.
	for i, a := range w.agents {
		if l, ok := w.tr.looked[a.Folder]; ok && w.real[i].place(root) == here && l.over(w.now.Add(2*time.Second)) {
			w.agents[i] = w.real[i]
			w.tell()
		}
	}
	switch n := w.r.Intn(20); {
	case n < 7 && len(w.agents) > 0: // another state
		i := w.r.Intn(len(w.agents))
		s := []State{Idle, Done, Working, Working, "blocked", "error"}[w.r.Intn(6)]
		w.agents[i].State, w.real[i].State = s, s
		w.states()
		w.tell()
	case n < 9 && len(w.agents) < 3: // one more
		a := []Agent{in(Idle), in(Working), away(Working), nowhere("blocked")}[w.r.Intn(4)]
		w.real = append(w.real, a)
		if w.r.Intn(2) == 0 && a.Folder != "" {
			a.Root, a.RootKnown = "", false
		}
		w.agents = append(w.agents, a)
		w.states()
		w.tell()
	case n < 11: // the places are found, but at times not of one elsewhere
		for i := range w.agents {
			if w.real[i].place(root) == here || w.r.Intn(2) == 0 {
				w.agents[i] = w.real[i]
			}
		}
		w.tell()
	case n < 12 && len(w.agents) > 0: // one goes away
		i := w.r.Intn(len(w.agents))
		w.hide(w.agents)
		w.agents, w.real = slices.Delete(w.agents, i, i+1), slices.Delete(w.real, i, i+1)
		w.states()
		w.tell()
	case n < 13 && w.trouble: // the connection
		if w.up = !w.up; w.up {
			w.tell()
		} else {
			w.note("lost")
			w.tr.Lost()
		}
	case n < 16:
		w.files += w.r.Intn(3) // 0 is the same text again
		w.wrote = append(w.wrote, w.now)
		if w.busy && w.files != w.turns[len(w.turns)-1].start {
			w.turns[len(w.turns)-1].changed = true
		}
		w.note("wrote %s", w.tree())
		w.do(w.tr.Wrote())
	default:
		w.work()
	}
}

// work moves one of the jobs on: its snapshot is taken, or its answer given.
func (w *world) work() {
	if len(w.jobs) == 0 {
		return
	}
	i := w.r.Intn(len(w.jobs))
	j := &w.jobs[i]
	if j.tree == "" {
		j.tree, j.done = w.tree(), w.now
		j.wrote = slices.ContainsFunc(w.wrote, func(at time.Time) bool { return !at.Before(j.From) && !at.After(j.done) })
		return
	}
	done := *j
	w.jobs = slices.Delete(w.jobs, i, i+1)
	var err error
	if w.trouble && w.r.Intn(12) == 0 {
		err = errGit
	}
	w.note("answer %+v %v", done, err)
	if done.Snapshot != 0 {
		w.do(w.tr.Taken(done.Snapshot, done.tree, done.wrote, err))
	} else {
		w.do(w.tr.Compared(done.Compare, done.tree, err))
	}
}

// check looks at what the Tracker says against how it was. saved is the tree
// it was made with.
func (w *world) check(t *testing.T, seed int64, saved string) {
	t.Helper()
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf("seed %d: %s\n%s", seed, fmt.Sprintf(format, args...), w.told())
	}
	l := w.tr.Last()
	if (l.Known == Ready) != (l.Tree != "") {
		fail("%+v has a tree and is not ready, or the other way round", l)
	}
	if l.Known == Ready && l.Tree != saved &&
		!slices.ContainsFunc(w.turns, func(o turnOf) bool { return fmt.Sprint("tree", o.start) == l.Tree }) {
		fail("%+v is not how the files were when a turn began", l)
	}
}

// lastChange is the number of the last turn that changed something, or -1.
func (w *world) lastChange() int {
	last := -1
	for i, o := range w.turns {
		if o.changed && o.worked {
			last = i
		}
	}
	return last
}

// known tells whether the Tracker is right about the last turn that changed
// something: it knows how that or a later one began, or that it does not.
func (w *world) known() bool {
	l, last := w.tr.Last(), w.lastChange()
	return last < 0 || w.turns[last].hidden || l.Known == Missed || l.Known == Ready &&
		slices.ContainsFunc(w.turns[last:], func(o turnOf) bool { return fmt.Sprint("tree", o.start) == l.Tree })
}

// TestRandom has things happen in any order, and checks that a tree is never
// taken for the start of a turn when it is not, and that once all is quiet the
// last turn is not an earlier one than the last that changed something.
func TestRandom(t *testing.T) {
	ready, missed, hidden := 0, 0, 0
	for seed := range int64(1200) {
		w := &world{r: rand.New(rand.NewSource(seed)), now: at(0), up: true, files: 1, trouble: seed%2 == 0}
		const saved = "saved"
		w.tr = New(root)
		w.tr.Saved(saved, time.Time{})
		// All of it is seen from the start, so that no turn can pass unseen
		// but in a time without a connection.
		w.tell()
		for range 60 {
			w.step()
			w.check(t, seed, saved)
		}
		// Then all rest, and every answer comes.
		w.now = w.now.Add(time.Minute)
		w.up = true
		for i := range w.agents {
			w.agents[i] = w.real[i]
			w.agents[i].State, w.real[i].State = Idle, Idle
		}
		w.states()
		w.tell()
		for len(w.jobs) > 0 {
			w.work()
		}
		w.check(t, seed, saved)
		if !w.trouble && !w.known() {
			t.Fatalf("seed %d: the last turn is %+v, and really was number %d of %+v\n%s", seed, w.tr.Last(), w.lastChange(), w.turns, w.told())
		}
		if last := w.lastChange(); last >= 0 && w.turns[last].hidden {
			hidden++
		}
		switch w.tr.Last().Known {
		case Ready:
			ready++
		case Missed:
			missed++
		}
		if w.tr.Last().Running {
			t.Fatalf("seed %d: the last turn runs, and all agents rest\n%s", seed, w.told())
		}
	}
	if ready < 120 || missed < 120 || hidden > 300 {
		t.Errorf("%d ended with a snapshot, %d without and %d with a hidden turn, which tests too little", ready, missed, hidden)
	}
}

// TestRandomGoesOnWithoutAPlace leaves agents at work whose places are never
// found, after anything that may have happened. That ends no later than the
// Tracker says itself, and leaves no trace in the next turn.
func TestRandomGoesOnWithoutAPlace(t *testing.T) {
	waited := 0
	for seed := range int64(800) {
		w := &world{r: rand.New(rand.NewSource(seed)), now: at(0), up: true, files: 1}
		w.tr = New(root)
		w.tell()
		for range 30 {
			w.step()
		}
		lost := somewhere(Working)
		lost.Folder = "/lost"
		w.now = w.now.Add(time.Second)
		w.agents = agents(in(Idle), lost, nowhere("blocked"))
		w.real = agents(in(Idle), away(Working), nowhere("blocked"))
		w.states()
		w.tell()
		if !w.again.IsZero() {
			if w.again.After(w.now.Add(patience)) {
				t.Fatalf("seed %d: it waits until %v\n%s", seed, w.again, w.told())
			}
			waited++
			w.now = w.again
			w.tell()
		}
		if !w.again.IsZero() || w.tr.Last().Running {
			t.Fatalf("seed %d: it still waits, until %v, or the turn still runs\n%s", seed, w.again, w.told())
		}
		w.now = w.now.Add(time.Hour)
		w.agents[0].State = Working
		if d := w.tr.Agents(w.now, w.agents); d.Snapshot == 0 || !d.From.Equal(w.now.Add(-before)) {
			t.Fatalf("seed %d: an hour later at %v it wants %+v\n%s", seed, w.now, d, w.told())
		}
	}
	if waited < 400 {
		t.Errorf("it waited in %d runs, which tests too little", waited)
	}
}

// TestRandomFindsTheLastTurn is TestRandom for a connection that is never lost
// and snapshots that never fail: then the last turn that changed something is
// known, or known to be missed.
func TestRandomFindsTheLastTurn(t *testing.T) {
	for seed := range int64(1200) {
		w := &world{r: rand.New(rand.NewSource(seed)), now: at(0), up: true, files: 1}
		w.tr = New(root)
		w.tell()
		for range 12 {
			w.turn()
		}
		last, l := w.lastChange(), w.tr.Last()
		ok := w.known()
		if last < 0 {
			ok = l == Last{}
		}
		if !ok {
			t.Fatalf("seed %d: the last turn is %+v, and really was number %d of %+v\n%s", seed, l, last, w.turns, w.told())
		}
	}
}

// turn has agents take one turn, each step of it at a time of its own.
func (w *world) turn() {
	pass := func() {
		w.now = w.now.Add(time.Duration(1+w.r.Intn(3000)) * time.Millisecond)
		if w.r.Intn(2) == 0 {
			w.work()
		}
	}
	set := func(a ...Agent) {
		a = append(a, nowhere("blocked")) // on another machine
		w.agents, w.real = a, slices.Clone(a)
		w.states()
		w.tell()
	}
	pass()
	set(in(Working), in(Idle))
	for range w.r.Intn(4) {
		pass()
		switch w.r.Intn(3) {
		case 0:
			set(in("blocked"), in(Idle))
		case 1:
			set(in(Idle), in(Working))
		}
		pass()
		if w.r.Intn(3) == 0 {
			w.files++
			w.wrote = append(w.wrote, w.now)
			w.turns[len(w.turns)-1].changed = true
			w.do(w.tr.Wrote())
		}
	}
	pass()
	set(in(Done))
	// The answers come before the next turn begins.
	for len(w.jobs) > 0 {
		w.work()
	}
}
