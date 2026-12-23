package turn

import (
	"errors"
	"testing"
	"time"
)

const root = "/shop"

var errGit = errors.New("git died")

// at is n seconds into a test.
func at(n int) time.Time { return time.Date(2030, 1, 2, 3, 4, n, 0, time.UTC) }

func in(s State) Agent { return Agent{State: s, Folder: "/shop/sub", Root: root, RootKnown: true} }

func away(s State) Agent { return Agent{State: s, Folder: "/other", Root: "/other", RootKnown: true} }

// somewhere is an agent whose working tree is still looked for.
func somewhere(s State) Agent { return Agent{State: s, Folder: "/shop/sub"} }

func nowhere(s State) Agent { return Agent{State: s} }

func agents(a ...Agent) []Agent { return a }

func want(t *testing.T, what string, got, want Do) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %+v, want %+v", what, got, want)
	}
}

func wantLast(t *testing.T, tr *Tracker, want Last) {
	t.Helper()
	if got := tr.Last(); got != want {
		t.Fatalf("the last turn is %+v, want %+v", got, want)
	}
}

// begun is a Tracker in its first turn, which began at 10, with the snapshot
// "a" taken.
func begun(t *testing.T) *Tracker {
	t.Helper()
	tr := New(root)
	want(t, "at rest", tr.Agents(at(0), agents(in(Idle))), Do{})
	want(t, "at work", tr.Agents(at(10), agents(in(Working))), Do{Snapshot: 1, From: at(9)})
	want(t, "the snapshot", tr.Taken(1, "a", false, nil), Do{})
	return tr
}

func TestWhenATurnBegins(t *testing.T) {
	type step struct {
		at     int
		agents []Agent
		lost   bool
	}
	lost := Agent{State: Working, Folder: "/lost"}
	rest := step{at: 0, agents: agents(in(Idle))}
	for _, tt := range []struct {
		name  string
		steps []step
		from  int // of the snapshot the last step asks for; 0 for none
	}{
		{"idle, then working", []step{rest, {at: 10, agents: agents(in(Working))}}, 9},
		{"done, then working", []step{{agents: agents(in(Done))}, {at: 10, agents: agents(in(Working))}}, 9},
		{"no agent, then one that works", []step{{}, {at: 10, agents: agents(in(Working))}}, 9},
		{"working when first seen", []step{{at: 10, agents: agents(in(Working))}}, 0},
		{"still working after it was first seen so", []step{{agents: agents(in(Working))}, {at: 10, agents: agents(in(Working))}}, 0},
		{"blocked when first seen", []step{{agents: agents(in("blocked"))}, {at: 10, agents: agents(in(Working))}}, 0},
		{"the second turn, when the first was not seen to begin", []step{
			{agents: agents(in(Working))}, {at: 5, agents: agents(in(Done))}, {at: 10, agents: agents(in(Working))},
		}, 9},
		{"after a lost connection", []step{rest, {lost: true}, {at: 10, agents: agents(in(Working))}}, 0},
		{"blocked after a lost connection", []step{
			rest, {lost: true}, {at: 5, agents: agents(in("blocked"))}, {at: 10, agents: agents(in(Working))},
		}, 0},
		{"at rest after a lost connection", []step{rest, {lost: true}, {at: 5, agents: agents(in(Idle))}, {at: 10, agents: agents(in(Working))}}, 9},
		// The time it worked was too short to be told of.
		{"blocked right after a rest", []step{rest, {at: 5, agents: agents(in("blocked"))}}, 0},
		{"working after that", []step{rest, {at: 5, agents: agents(in("blocked"))}, {at: 10, agents: agents(in(Working))}}, 4},
		{"stopped by a failure, then working", []step{rest, {at: 5, agents: agents(in("error"))}, {at: 10, agents: agents(in(Working))}}, 4},
		{"back to work after a question", []step{
			{agents: agents(in(Working))}, {at: 5, agents: agents(in("blocked"))}, {at: 10, agents: agents(in(Working))},
		}, 0},
		{"one in another working tree", []step{rest, {at: 10, agents: agents(in(Idle), away(Working))}}, 0},
		{"the second of two", []step{{agents: agents(in(Idle), in(Idle))}, {at: 10, agents: agents(in(Idle), in(Working))}}, 9},
		{"the second while the first works", []step{
			{agents: agents(in(Working), in(Idle))}, {at: 10, agents: agents(in(Working), in(Working))},
		}, 0},

		{"one that may be here", []step{rest, {at: 10, agents: agents(in(Idle), somewhere(Working))}}, 0},
		{"one that the terminal tells no folder of", []step{rest, {at: 10, agents: agents(in(Idle), nowhere(Working))}}, 0},
		{"one found to be here", []step{
			rest, {at: 5, agents: agents(in(Idle), somewhere(Working))}, {at: 10, agents: agents(in(Idle), in(Working))},
		}, 4},
		{"one found to be here that worked when first seen", []step{
			{agents: agents(in(Idle), somewhere(Working))}, {at: 10, agents: agents(in(Idle), in(Working))},
		}, 0},
		{"one found to be elsewhere", []step{
			{agents: agents(in(Idle), somewhere(Working))},
			{at: 5, agents: agents(in(Idle), away(Working))},
			{at: 10, agents: agents(in(Working), away(Working))},
		}, 9},
		{"one found to be here after it was given up", []step{
			rest, {at: 5, agents: agents(in(Idle), somewhere(Working))}, {at: 15, agents: agents(in(Idle), somewhere(Working))},
			{at: 20, agents: agents(in(Idle), in(Working))},
		}, 4},
		{"the same when it worked before it was first seen", []step{
			{agents: agents(in(Idle), somewhere(Working))}, {at: 10, agents: agents(in(Idle), somewhere(Working))},
			{at: 20, agents: agents(in(Idle), in(Working))},
		}, 0},
		{"one found to be here while it waits", []step{
			rest, {at: 5, agents: agents(in(Idle), somewhere("blocked"))}, {at: 8, agents: agents(in(Idle), in("blocked"))},
			{at: 10, agents: agents(in(Idle), in(Working))},
		}, 4},
		{"one that took over, found to be here", []step{
			rest, {at: 5, agents: agents(in("blocked"))}, {at: 8, agents: agents(in(Idle), lost)},
			{at: 10, agents: agents(in(Idle), Agent{State: Working, Folder: "/lost", Root: root, RootKnown: true})},
		}, 4},
		{"beside one given up", []step{
			rest, {at: 5, agents: agents(in(Idle), lost)}, {at: 15, agents: agents(in(Idle), lost)},
			{at: 20, agents: agents(in(Working), lost)},
		}, 19},
		{"beside one that has no folder and waits", []step{
			rest, {at: 5, agents: agents(in(Idle), nowhere("blocked"))}, {at: 20, agents: agents(in(Working), nowhere("blocked"))},
		}, 19},
		// It makes no difference where one at rest is.
		{"beside one at rest that may be here", []step{
			{agents: agents(in(Idle), nowhere(Idle))}, {at: 10, agents: agents(in(Working), nowhere(Idle))},
		}, 9},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := New(root)
			var do Do
			for _, s := range tt.steps {
				if s.lost {
					tr.Lost()
					continue
				}
				do = tr.Agents(at(s.at), s.agents)
			}
			if asked := do.Snapshot != 0; asked != (tt.from != 0) || asked && !do.From.Equal(at(tt.from)) {
				t.Errorf("got %+v, want a snapshot from second %d", do, tt.from)
			}
		})
	}
}

func TestWhenATurnEnds(t *testing.T) {
	for _, tt := range []struct {
		name   string
		agents []Agent
		ends   bool
	}{
		{"idle", agents(in(Idle)), true},
		{"done", agents(in(Done)), true},
		{"gone", nil, true},
		{"blocked", agents(in("blocked")), false},
		{"stopped by a failure", agents(in("error")), false},
		{"a state it does not know", agents(in("compacting")), false},
		{"another took over", agents(in(Idle), in(Working)), false},
		{"another waits for an answer", agents(in(Idle), in("blocked")), false},
		{"another works elsewhere", agents(in(Idle), away(Working)), true},
		{"another works, maybe here", agents(in(Idle), somewhere(Working)), false},
		{"another waits, on another machine", agents(in(Idle), nowhere("blocked")), true},
		{"another rests, maybe here", agents(in(Idle), somewhere(Done)), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := begun(t)
			do := tr.Agents(at(20), tt.agents)
			if ended := do.Compare != 0; ended != tt.ends {
				t.Errorf("got %+v, want the end %v", do, tt.ends)
			}
		})
	}
}

func TestTheEndWaitsForAPlaceOnlyForAWhile(t *testing.T) {
	tr := begun(t)
	with := agents(in(Idle), somewhere(Working))
	want(t, "the end, maybe", tr.Agents(at(20), with), Do{Again: at(30)})
	want(t, "the same before it is given up", tr.Agents(at(29), with), Do{Again: at(30)})
	want(t, "the end", tr.Agents(at(30), with), Do{Compare: 2})
}

func TestATurnThatChangesFiles(t *testing.T) {
	tr := begun(t)
	wantLast(t, tr, Last{})
	want(t, "a write", tr.Wrote(), Do{Compare: 2})
	want(t, "a write while it compares", tr.Wrote(), Do{})
	want(t, "the same files", tr.Compared(2, "a", nil), Do{Compare: 3})
	want(t, "other files", tr.Compared(3, "b", nil), Do{Changed: true})
	wantLast(t, tr, Last{Known: Ready, Tree: "a", Running: true})
	want(t, "a write after that", tr.Wrote(), Do{})
	want(t, "the end", tr.Agents(at(20), agents(in(Done))), Do{})
	wantLast(t, tr, Last{Known: Ready, Tree: "a"})
	want(t, "a write of the user", tr.Wrote(), Do{})
}

func TestATurnThatChangesNothingKeepsTheOneBefore(t *testing.T) {
	tr := New(root)
	tr.Saved("kept", time.Time{})
	wantLast(t, tr, Last{Known: Ready, Tree: "kept"})
	tr.Agents(at(0), agents(in(Idle)))
	want(t, "at work", tr.Agents(at(10), agents(in(Working))), Do{Snapshot: 1, From: at(9)})
	want(t, "the snapshot", tr.Taken(1, "a", false, nil), Do{})
	want(t, "a file written as it was", tr.Wrote(), Do{Compare: 2})
	want(t, "the same files", tr.Compared(2, "a", nil), Do{})
	want(t, "the end", tr.Agents(at(20), agents(in(Idle))), Do{Compare: 3})
	want(t, "the same files at the end", tr.Compared(3, "a", nil), Do{})
	wantLast(t, tr, Last{Known: Ready, Tree: "kept"})
}

func TestAChangeFoundOnlyAtTheEnd(t *testing.T) {
	tr := begun(t)
	want(t, "a write", tr.Wrote(), Do{Compare: 2})
	want(t, "the end", tr.Agents(at(20), agents(in(Idle))), Do{Compare: 3})
	want(t, "the comparison from before the end", tr.Compared(2, "a", nil), Do{})
	want(t, "other files at the end", tr.Compared(3, "b", nil), Do{Changed: true})
	wantLast(t, tr, Last{Known: Ready, Tree: "a"})
}

func TestASnapshotThatCannotBeTrusted(t *testing.T) {
	for _, tt := range []struct {
		name  string
		wrote bool
		err   error
	}{{"a write while it was taken", true, nil}, {"it failed", false, errGit}} {
		t.Run(tt.name, func(t *testing.T) {
			tr := New(root)
			tr.Saved("kept", time.Time{})
			tr.Agents(at(0), agents(in(Idle)))
			tr.Agents(at(10), agents(in(Working)))
			want(t, "the snapshot", tr.Taken(1, "a", tt.wrote, tt.err), Do{Changed: true})
			wantLast(t, tr, Last{Known: Missed, Running: true})
			want(t, "a write", tr.Wrote(), Do{})
			want(t, "the end", tr.Agents(at(20), agents(in(Idle))), Do{})
			wantLast(t, tr, Last{Known: Missed})
			// The next one is a turn like any other.
			want(t, "the next turn", tr.Agents(at(30), agents(in(Working))), Do{Snapshot: 2, From: at(29)})
		})
	}
}

func TestATurnMissedWhileTheConnectionWasLost(t *testing.T) {
	tr := New(root)
	tr.Saved("kept", time.Time{})
	tr.Agents(at(0), agents(in(Idle)))
	tr.Lost()
	want(t, "at work after it", tr.Agents(at(10), agents(in(Working))), Do{Changed: true})
	wantLast(t, tr, Last{Known: Missed, Running: true})
	want(t, "still at work", tr.Agents(at(11), agents(in(Working))), Do{})

	// When rexiew starts beside an agent at work, the turn may be the one the
	// saved snapshot is of.
	tr = New(root)
	tr.Saved("kept", time.Time{})
	want(t, "at work when first seen", tr.Agents(at(0), agents(in(Working))), Do{})
	wantLast(t, tr, Last{Known: Ready, Tree: "kept"})
}

func TestATurnGoesOnOverALostConnection(t *testing.T) {
	tr := begun(t)
	tr.Lost()
	want(t, "still at work", tr.Agents(at(15), agents(in(Working))), Do{})
	want(t, "the end", tr.Agents(at(20), agents(in(Idle))), Do{Compare: 2})
}

func TestATurnThatEndsBeforeItsSnapshotIsTold(t *testing.T) {
	for _, tt := range []struct {
		name  string
		wrote bool
		tree  string // at the end
		last  Last
	}{
		{"a write while it was taken", true, "", Last{Known: Missed}},
		{"a write after it was taken", false, "b", Last{Known: Ready, Tree: "a"}},
		{"no write", false, "a", Last{Known: Ready, Tree: "kept"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := New(root)
			tr.Saved("kept", time.Time{})
			tr.Agents(at(0), agents(in(Idle)))
			tr.Agents(at(10), agents(in(Working)))
			want(t, "the end", tr.Agents(at(11), nil), Do{})
			if do := tr.Taken(1, "a", tt.wrote, nil); tt.wrote {
				want(t, "the snapshot", do, Do{Changed: true})
			} else {
				want(t, "the snapshot", do, Do{Compare: 2})
				want(t, "the files at the end", tr.Compared(2, tt.tree, nil), Do{Changed: tt.tree != "a"})
			}
			wantLast(t, tr, tt.last)
		})
	}
}

func TestWhenTheEndCannotBeCompared(t *testing.T) {
	tr := begun(t)
	want(t, "a write", tr.Wrote(), Do{Compare: 2})
	want(t, "no snapshot", tr.Compared(2, "", errGit), Do{})
	want(t, "the end", tr.Agents(at(20), agents(in(Idle))), Do{Compare: 3})
	want(t, "no snapshot at the end", tr.Compared(3, "", errGit), Do{Changed: true})
	wantLast(t, tr, Last{Known: Ready, Tree: "a"})
}

func TestAnAnswerAboutAnEarlierTurnComesLate(t *testing.T) {
	tr := begun(t)
	want(t, "the end", tr.Agents(at(20), agents(in(Idle))), Do{Compare: 2})
	want(t, "the next turn", tr.Agents(at(21), agents(in(Working))), Do{Snapshot: 3, From: at(20)})
	want(t, "its snapshot", tr.Taken(3, "b", true, nil), Do{Changed: true})
	want(t, "the end of the first", tr.Compared(2, "b", nil), Do{})
	wantLast(t, tr, Last{Known: Missed, Running: true})
}

func TestAnswersToNothing(t *testing.T) {
	tr := begun(t)
	want(t, "a snapshot twice", tr.Taken(1, "x", true, nil), Do{})
	want(t, "a snapshot no one asked for", tr.Taken(7, "x", false, nil), Do{})
	want(t, "a comparison no one asked for", tr.Compared(7, "x", nil), Do{})
	wantLast(t, tr, Last{})
}

func TestAgentHere(t *testing.T) {
	tr := New(root)
	for _, tt := range []struct {
		name   string
		agents []Agent
		here   bool
	}{
		{"none", nil, false},
		{"one here", agents(away(Idle), in(Idle)), true},
		{"one elsewhere", agents(away(Idle)), false},
		{"one that may be", agents(somewhere(Working)), false},
		{"one here beside one that may be", agents(in(Idle), somewhere(Working)), true},
	} {
		tr.Agents(at(0), tt.agents)
		if got := tr.AgentHere(); got != tt.here {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
}

// TestCurrent follows whether a turn that Last does not have may have changed
// something.
func TestCurrent(t *testing.T) {
	tr := New(root)
	want := func(what string, current, another bool) {
		t.Helper()
		if tr.Current() != current || tr.OfAnother() != another {
			t.Errorf("%s: current is %v and of another run %v", what, tr.Current(), tr.OfAnother())
		}
	}
	agent := func(s State) []Agent { return []Agent{{State: s, Folder: root, Root: root, RootKnown: true}} }
	at := time.Now()
	if !tr.Saved("one", at) || tr.Saved("one", at) || tr.Saved("", at) {
		t.Error("Saved does not tell when Last is another one")
	}
	want("nothing told yet", false, true)
	tr.Agents(at, agent(Working))
	want("a turn that was on before", false, true)
	tr.Agents(at, agent(Idle))
	want("at rest", true, true)
	tr.Lost()
	want("the agents are lost", false, true)
	tr.Agents(at, agent(Idle))
	began := at.Add(time.Minute)
	do := tr.Agents(began, agent(Working))
	want("a turn began", false, true)
	tr.Taken(do.Snapshot, "two", false, nil)
	want("its start is known", false, true)
	do = tr.Wrote()
	tr.Compared(do.Compare, "three", nil)
	want("it changed something", true, false)
	if tr.Saved("four", at) || tr.Last().Tree != "two" || !tr.Began().Equal(began) {
		t.Errorf("the last turn is %+v from %v", tr.Last(), tr.Began())
	}
	tr.Agents(at, agent(Idle))
	want("it is over", true, false)
	do = tr.Agents(began, agent(Working))
	tr.Taken(do.Snapshot, "five", false, nil)
	do = tr.Agents(at, agent(Idle))
	want("one is over and not compared yet", false, false)
	tr.Compared(do.Compare, "five", nil)
	want("it changed nothing", true, false)
}
