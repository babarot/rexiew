package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
)

// is has an agent be in another state.
func (s *session) is(block, state string) {
	s.t.Helper()
	status := fmt.Sprintf(`{"state":%q,"app":"claude","effective_app":"claude","owner":{"pid":7,"name":"claude"},"updated_at":"2030-01-02T03:04:05Z"}`, state)
	s.write("program_status."+block, `{"records":[`+status+`]}`)
	s.tell("block_event", fmt.Sprintf(`{"block_id":%q,"creator_name":"com.superlogical.terminal","name":"program_status_changed","payload":{"id":"","record":%s}}`, block, status))
}

// logs waits until the log tells this so many times.
func (p *program) logs(s string, times int) {
	p.t.Helper()
	for until := time.Now().Add(patience); strings.Count(p.log(), s) < times; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			p.t.Fatalf("no %q in the log:\n%s", s, p.log())
		}
	}
}

// rests has the agent end its turn, and waits until rexiew knows. It is sure of
// what it saw until a second before that, so what the turn wrote has to be older
// for the next rexiew to not take it for something new.
func (s *session) rests(p *program) {
	s.t.Helper()
	time.Sleep(1500 * time.Millisecond)
	s.is("b1", "idle")
	s.caughtUp(p)
}

// begins has the agent begin a turn, and waits until its start is known.
func (s *session) begins(p *program, nth int) {
	s.t.Helper()
	// What the user wrote right before a turn could be of the turn.
	time.Sleep(2500 * time.Millisecond)
	s.is("b1", "working")
	p.logs("the start of a turn is taken", nth)
}

// toLastTurn goes there from the scope that is shown first. The next scope is
// that of the branch, once its base is known, and a key before that goes there
// as well.
func (p *program) toLastTurn() {
	p.t.Helper()
	p.types("\x1b[Z")
	p.wants("branch vs ")
	p.types("\x1b[Z")
}

// TestLastTurn has an agent go to work, write and rest, twice, with another
// rexiew after the first turn.
func TestLastTurn(t *testing.T) {
	t.Parallel()
	dir, home := t.TempDir(), t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "kept.go", "package main\n")
	gittest.Write(t, dir, "greeting.go", "package main\n\nconst word = \"good morning\"\n")
	gittest.Commit(t, dir, "start")
	gittest.Write(t, dir, "mine.go", "package main\n\nconst mine = \"of the user\"\n")
	gittest.Write(t, dir, "greeting.go", "package main\n\nconst word = \"good day\"\n")
	refs := gittest.Git(t, dir, "for-each-ref")
	s := newSession(t, 2)
	s.agent("b1", dir)
	p := s.start(dir, home, "--debug")
	p.wants("send → claude", "Changes (2)")
	p.toLastTurn()
	p.wants("Waiting for the first turn")

	s.begins(p, 1)
	gittest.Write(t, dir, "greeting.go", "package main\n\nconst word = \"good evening\"\n")
	gittest.Write(t, dir, "made.go", "package main\n\nconst made = \"by the agent\"\n")
	p.wants("Changes (2)", "A made.go", "M greeting.go", "good day", "good evening")
	s.is("b1", "idle")
	if got := p.still(); strings.Contains(got, "mine.go") || strings.Contains(got, "good morning") {
		t.Errorf("there is more than the turn:\n%s", got)
	}
	p.types("q")
	p.ends()

	// Nothing that began before the turn is taken for a part of it.
	p = s.start(dir, home, "--debug")
	p.wants("send → claude", "Changes (3)")
	p.toLastTurn()
	p.wants("Changes (2)", "A made.go", "M greeting.go", "good day", "good evening")
	started := strings.Count(p.log(), "the start of a turn is taken")
	s.begins(p, started+1)
	gittest.Write(t, dir, "made.go", "package main\n\nconst made = \"in the second turn\"\n")
	p.wants("● new turn")
	p.wants("good day") // what is read stays
	p.types("r")
	p.wants("Changes (1)", "by the agent", "in the second turn")
	s.is("b1", "done")
	p.types("q")
	p.ends()
	if got := gittest.Git(t, dir, "for-each-ref"); got != refs {
		t.Errorf("the refs were\n%sand are\n%s", refs, got)
	}
}

// TestTurnWhileLost has a turn go by while Rex cannot be reached.
func TestTurnWhileLost(t *testing.T) {
	t.Parallel()
	dir, home := t.TempDir(), t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "kept.go", "package main\n")
	gittest.Commit(t, dir, "start")
	s := newSession(t, 2)
	s.agent("b1", dir)
	p := s.start(dir, home, "--debug")
	p.wants("send → claude")
	p.toLastTurn()
	s.begins(p, 1)
	gittest.Write(t, dir, "one.go", "package main // turn one\n")
	p.wants("A one.go")
	s.rests(p)
	if got := p.still(); strings.Contains(got, unseen) {
		t.Errorf("there is nothing that was not seen:\n%s", got)
	}
	s.loses(1)
	p.logs("cannot follow the agents", 1)
	gittest.Write(t, dir, "two.go", "package main // turn two\n")
	p.wants("A one.go", "A two.go", unseen)
	s.waitsFor("started.2")
	s.caughtUp(p) // else it cannot tell that the next turn has only begun
	s.begins(p, 2)
	gittest.Write(t, dir, "three.go", "package main // turn three\n")
	p.wants("● new turn", unseen)
	p.types("r")
	p.wants("Changes (1)", "A three.go")
	p.gone(unseen) // the last turn is no more than that
	p.types("q")
	p.ends()
}

const unseen = "All since an earlier turn began ("

// TestTurnWhileClosed has a turn go by, or its first write, while no rexiew
// runs. What was kept is not the last turn alone any more.
func TestTurnWhileClosed(t *testing.T) {
	t.Parallel()
	for name, amid := range map[string]bool{"a whole turn": false, "the writes of a turn": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, home := t.TempDir(), t.TempDir()
			gittest.Init(t, dir)
			gittest.Write(t, dir, "kept.go", "package main\n")
			gittest.Commit(t, dir, "start")
			s := newSession(t, 3)
			s.agent("b1", dir)
			p := s.start(dir, home, "--debug")
			p.wants("send → claude")
			p.toLastTurn()
			p.wants("Waiting for the first turn")
			s.begins(p, 1)
			gittest.Write(t, dir, "one.go", "package main // turn one\n")
			p.wants("A one.go")
			s.rests(p)
			if amid {
				s.begins(p, 2)
			}
			p.types("q")
			p.ends()

			p = s.start(dir, home, "--debug")
			p.wants("send → claude")
			p.toLastTurn()
			p.wants("A one.go")
			time.Sleep(time.Second)
			// It can say so for a moment, when it takes long to look at the files.
			p.gone(unseen) // nothing was written while it was closed
			p.types("q")
			p.ends()

			gittest.Write(t, dir, "two.go", "package main // turn two\n")
			if amid {
				s.is("b1", "idle")
			}
			p = s.start(dir, home, "--debug")
			p.wants("send → claude")
			p.toLastTurn()
			p.wants("A one.go", "A two.go", unseen)
			s.begins(p, strings.Count(p.log(), "the start of a turn is taken")+1)
			gittest.Write(t, dir, "three.go", "package main // turn three\n")
			p.wants("● new turn", unseen)
			p.types("r")
			p.wants("Changes (1)", "A three.go")
			p.gone(unseen) // the last turn is no more than that
			p.types("q")
			p.ends()
		})
	}
}

// TestSecondAmidATurn starts another rexiew while a turn is on that the first
// one saw.
func TestSecondAmidATurn(t *testing.T) {
	t.Parallel()
	dir, home := t.TempDir(), t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "kept.go", "package main\n")
	gittest.Commit(t, dir, "start")
	s := newSession(t, 2)
	s.agent("b1", dir)
	p := s.start(dir, home, "--debug")
	p.wants("send → claude")
	p.toLastTurn()
	s.begins(p, 1)
	gittest.Write(t, dir, "one.go", "package main // turn one\n")
	p.wants("A one.go")
	s.rests(p)
	s.begins(p, 2)

	q := s.start(dir, home, "--debug")
	q.wants("send → claude")
	q.toLastTurn()
	q.wants("A one.go")
	// It goes by what the first one keeps, which is about the turn that is on. That
	// is of use once the first one is sure of a time at which this one ran too: it
	// is until a second before it last heard of the agents, and else would only be
	// a minute after it began.
	time.Sleep(2 * time.Second)
	s.caughtUp(p)
	gittest.Write(t, dir, "two.go", "package main // turn two\n")
	q.wants("● new turn")
	q.types("r")
	q.wants("Changes (1)", "A two.go")
	q.gone(unseen) // it is not told to be an earlier one
	for _, p := range []*program{p, q} {
		p.types("q")
		p.ends()
	}
}

// TestWrittenAgainAndAgain has an agent write one file all the time while a
// turn starts. The snapshot has some of that in it, and the file has only
// the time of its last write.
func TestWrittenAgainAndAgain(t *testing.T) {
	t.Parallel()
	dir, home := t.TempDir(), t.TempDir()
	gittest.Init(t, dir)
	for i := range 1000 {
		gittest.Write(t, dir, fmt.Sprintf("many/%d.txt", i), "x\n")
	}
	gittest.Write(t, dir, "zz/kept.go", "package main // as committed\n")
	gittest.Commit(t, dir, "start")
	s := newSession(t, 1)
	s.agent("b1", dir)
	p := s.start(dir, home, "--debug")
	p.wants("send → claude")
	p.toLastTurn()
	p.wants("Waiting for the first turn")
	time.Sleep(2500 * time.Millisecond)
	stop, stopped := make(chan struct{}), make(chan struct{})
	// Before the turn, as the snapshot can be over before the first one in there.
	gittest.Write(t, dir, "zz/kept.go", "package main // version 0\n")
	go func() {
		defer close(stopped)
		for i := 1; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
				gittest.Write(t, dir, "zz/kept.go", fmt.Sprintf("package main // version %d\n", i))
			}
		}
	}()
	s.is("b1", "working")
	p.logs("the start of a turn is taken", 1)
	close(stop)
	<-stopped
	p.wants("The last turn started before rexiew could see it")
	p.types("q")
	p.ends()
}

// TestLastTurnOutsideRex tells why there is nothing to show.
func TestLastTurnOutsideRex(t *testing.T) {
	t.Parallel()
	p := startProgram(t, repository(t), nil)
	p.wants("good morning")
	p.toLastTurn()
	p.wants("The last turn is not known here", "not in Rex")
	p.types("q")
	p.ends()
}

// TestAllFiles looks at files that did not change, and comments on one.
func TestAllFiles(t *testing.T) {
	t.Parallel()
	dir, home := t.TempDir(), t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, ".gitignore", "built/\n")
	gittest.Write(t, dir, "built/out.js", "made by a tool\n")
	gittest.Write(t, dir, "docs/notes.txt", "how it began\nand went on\n")
	gittest.Write(t, dir, "greeting.go", "package main\n")
	gittest.Commit(t, dir, "start")
	gittest.Write(t, dir, "greeting.go", "package main\n\nconst word = \"good morning\"\n")
	p := startAt(t, dir, home)
	p.wants("greeting.go  +2 -0", "Changes (1)")
	p.types("2")
	p.wants("Files (3)", "▸ built/", "docs/", "notes.txt", ".gitignore", "const word")
	p.types("\tkkkk\r") // to the list, up to its first row, and open that
	p.wants("▾ built/", "out.js")
	p.types("j\r")
	p.wants("made by a tool", "Files (3)")
	p.types("f")
	p.wants("how it began")
	p.types("jc")
	p.wants("enter save")
	p.types("where to\r")
	p.wants("● 1 unsent comment")
	gittest.Write(t, dir, "docs/notes.txt", "before all\nhow it began\nand went on\n")
	p.wants("before all", "1 comment followed its code")
	gittest.Write(t, dir, "new.txt", "just made\n")
	p.wants("Files (4)", "new.txt")
	p.types("1")
	p.wants("Changes (3)")
	p.types("q")
	p.ends()
}
