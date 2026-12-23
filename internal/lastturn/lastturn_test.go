package lastturn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/turn"
	"github.com/babarot/rexiew/internal/watch"
)

const root = "/shop"

func agents(states ...turn.State) []turn.Agent {
	var out []turn.Agent
	for _, s := range states {
		out = append(out, turn.Agent{State: s, Folder: root, Root: root, RootKnown: true})
	}
	return out
}

// shop is a working tree whose files are one number, with a Follower of it. The
// watcher looks every rest, or sooner when it is asked to.
type shop struct {
	*Follower
	t *testing.T

	mu     sync.Mutex
	files  int
	writes []time.Time
	saved  git.Turn
	ctxs   []context.Context // of the snapshots
	saves  int
	took   time.Duration // of a snapshot
	saving time.Duration
	fail   error
	rest   time.Duration
	asked  []time.Time
	taken  []time.Time   // when snapshots began
	onTake func()        // called when a snapshot has seen the files and is not done
	slow   time.Duration // from when it looks for writes until it answers
}

func (s *shop) Snapshot(ctx context.Context) (git.Tree, error) {
	s.mu.Lock()
	tree, took, fail, onTake := git.Tree(fmt.Sprint("tree", s.files)), s.took, s.fail, s.onTake
	s.taken = append(s.taken, time.Now())
	s.ctxs = append(s.ctxs, ctx)
	s.mu.Unlock()
	if onTake != nil {
		onTake()
	}
	select {
	case <-time.After(took):
	case <-ctx.Done():
		return "", context.Cause(ctx)
	}
	return tree, fail
}

func (s *shop) SavedTurn(context.Context) (git.Turn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved, nil
}

func (s *shop) SaveTurn(_ context.Context, t git.Turn) error {
	s.mu.Lock()
	wait := s.saving
	s.mu.Unlock()
	time.Sleep(wait)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = t
	s.saves++
	return nil
}

func (s *shop) write() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files++
	s.writes = append(s.writes, time.Now())
}

func (s *shop) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// looker is the watcher of a shop.
type looker struct {
	*shop
	seen int
	next bool
}

func (l *looker) Next(ctx context.Context) (watch.Change, error) {
	for {
		l.mu.Lock()
		rest := l.rest
		l.mu.Unlock()
		select {
		case <-time.After(rest):
		case <-ctx.Done():
			return watch.Change{}, context.Cause(ctx)
		}
		l.mu.Lock()
		n := len(l.writes)
		l.mu.Unlock()
		if n != l.seen || !l.next {
			l.seen, l.next = n, true
			return watch.Change{Files: true}, nil
		}
	}
}

// WrittenSince is asked right after a snapshot, and knows at once.
func (l *looker) WrittenSince(_ context.Context, from time.Time) (bool, error) {
	l.mu.Lock()
	l.asked = append(l.asked, time.Now())
	wrote, slow := slices.ContainsFunc(l.writes, func(at time.Time) bool { return !at.Before(from) }), l.slow
	l.mu.Unlock()
	time.Sleep(slow)
	return wrote, nil
}

// in runs f with a Follower that runs, in a bubble whose time jumps ahead.
func in(t *testing.T, saved git.Turn, f func(s *shop)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := &shop{t: t, saved: saved, rest: time.Second, took: 100 * time.Millisecond}
		s.Follower = newFollower(s, &looker{shop: s}, root, slog.New(slog.DiscardHandler))
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.Run(ctx)
		}()
		defer func() {
			stop()
			<-done
		}()
		f(s)
	})
}

func (s *shop) say(states ...turn.State) {
	s.Tell(Agents{At: time.Now(), Agents: agents(states...)})
}

// want fails unless this is what Next comes to tell once all is quiet.
func (s *shop) want(what string, known turn.Known, tree string, running bool) Update {
	s.t.Helper()
	time.Sleep(time.Minute)
	synctest.Wait()
	s.Follower.mu.Lock()
	u := *s.now
	s.Follower.mu.Unlock()
	if want := (turn.Last{Known: known, Tree: tree, Running: running}); u.Last != want {
		s.t.Fatalf("%s: the last turn is %+v, want %+v", what, u.Last, want)
	}
	return u
}

func TestTurns(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		u, err := s.Next(s.t.Context())
		if err != nil || u != (Update{}) {
			t.Fatalf("at first: %+v, %v", u, err)
		}
		s.say()
		if u := s.want("no agent", turn.None, "", false); u.Here != Nobody {
			t.Errorf("no agent: %+v", u)
		}
		s.say(turn.Idle)
		if u := s.want("one at rest", turn.None, "", false); u.Here != Somebody {
			t.Errorf("one at rest: %+v", u)
		}
		s.say(turn.Working)
		s.want("at work, with nothing written", turn.None, "", false)
		s.write()
		s.want("the first turn", turn.Ready, "tree0", true)
		s.write()
		s.say(turn.Done)
		s.want("over", turn.Ready, "tree0", false)
		s.write() // the user
		time.Sleep(3 * time.Second)
		s.say(turn.Working)
		time.Sleep(time.Minute)
		s.say(turn.Idle)
		s.want("a turn that changed nothing", turn.Ready, "tree0", false)
		if s.saved.Tree != "tree0" {
			t.Errorf("%q is kept", s.saved.Tree)
		}
		s.say(turn.Working)
		time.Sleep(10 * time.Second)
		s.write()
		s.say(turn.Idle) // before the watcher could see that
		s.want("the second", turn.Ready, "tree3", false)
		if s.saved.Tree != "tree3" {
			t.Errorf("%q is kept", s.saved.Tree)
		}
	})
}

// ago is what an earlier run kept, which was sure of it until some time before
// now.
func ago(d time.Duration) git.Turn {
	now := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC) // when a bubble begins
	return git.Turn{Tree: "tree7", Began: now.Add(-d - time.Hour), Sure: now.Add(-d)}
}

func (s *shop) writtenAgo(d time.Duration) {
	s.set(func() { s.writes = append(s.writes, time.Now().Add(-d)) })
}

func (s *shop) wantEarlier(what string, want bool) {
	s.t.Helper()
	if u := s.want(what, turn.Ready, "tree7", false); u.Earlier != want || !u.Began.Equal(s.saved.Began) {
		s.t.Fatalf("%s: %+v, want earlier: %v", what, u, want)
	}
}

func TestSavedTurn(t *testing.T) {
	for name, test := range map[string]struct {
		saved   git.Turn
		written time.Duration
		earlier bool
	}{
		"nothing was written":    {ago(time.Hour), 2 * time.Hour, false},
		"something was":          {ago(time.Hour), time.Minute, true},
		"it is not known when":   {git.Turn{Tree: "tree7"}, 2 * time.Hour, true},
		"the clock was set back": {ago(-time.Hour), 2 * time.Hour, true},
	} {
		t.Run(name, func(t *testing.T) {
			in(t, test.saved, func(s *shop) {
				s.writtenAgo(test.written)
				if u, err := s.Next(s.t.Context()); err != nil || u.Last != (turn.Last{Known: turn.Ready, Tree: "tree7"}) || u.Earlier != test.earlier {
					t.Errorf("at first: %+v, %v, want earlier: %v", u, err, test.earlier)
				}
				s.say(turn.Idle)
				s.wantEarlier("at rest", test.earlier)
				s.write() // the user, which rexiew sees
				s.wantEarlier("written by the user", test.earlier)
				if same := s.saved.Sure.Equal(test.saved.Sure); same != test.earlier {
					t.Errorf("sure until %v at %v", s.saved.Sure, time.Now())
				}
				s.say(turn.Working)
				time.Sleep(time.Minute)
				s.write()
				if u := s.want("one that is seen", turn.Ready, "tree1", true); u.Earlier || time.Since(u.Began) > 3*time.Minute {
					t.Errorf("one that is seen: %+v", u)
				}
				if d := time.Since(s.saved.Sure); d < 0 || d > 2*time.Minute {
					t.Errorf("sure of that until %v ago", d)
				}
			})
		})
	}
}

// TestFirstLook has the first look at the files take long. Until there is no use
// in waiting any more, nothing is told.
func TestFirstLook(t *testing.T) {
	in(t, ago(time.Hour), func(s *shop) {
		s.set(func() { s.rest = 20 * time.Second })
		time.Sleep(firstLook - time.Millisecond)
		synctest.Wait()
		s.Follower.mu.Lock()
		now := s.now
		s.Follower.mu.Unlock()
		if now != nil {
			t.Errorf("told before anything is known: %+v", *now)
		}
		if u, err := s.Next(s.t.Context()); err != nil || u.Tree != "tree7" || !u.Earlier {
			t.Errorf("the look goes on: %+v, %v", u, err)
		}
		s.say(turn.Idle)
		s.wantEarlier("nothing was written", false)
	})
}

// TestTwoAtTheStart has another rexiew keep a turn after this one began, and
// before it was told of the agents.
func TestTwoAtTheStart(t *testing.T) {
	in(t, ago(time.Minute), func(s *shop) {
		s.writtenAgo(time.Second)
		time.Sleep(10 * time.Second)
		s.set(func() { s.saved = git.Turn{Tree: "tree8", Sure: time.Now()} })
		time.Sleep(10 * time.Second)
		s.write()
		s.say(turn.Working)
		if u := s.want("one can have begun since", turn.Ready, "tree7", false); !u.Earlier {
			t.Errorf("one can have begun since: %+v", u)
		}
		s.set(func() { s.saved.Sure = time.Now() })
		if u := s.want("both follow the agents", turn.Ready, "tree8", false); u.Earlier {
			t.Errorf("both follow the agents: %+v", u)
		}
	})
}

// TestSavedTurnAmidAnother starts in the middle of a turn: what was kept is the
// last one only until the agent writes.
func TestSavedTurnAmidAnother(t *testing.T) {
	in(t, ago(time.Minute), func(s *shop) {
		s.say(turn.Working)
		s.wantEarlier("nothing written yet", false)
		time.Sleep(10 * time.Minute)
		s.wantEarlier("nothing written for long", false)
		s.write()
		s.wantEarlier("written", true)
		s.say(turn.Idle)
		s.wantEarlier("over", true)
	})
	in(t, ago(time.Minute), func(s *shop) {
		s.set(func() { s.rest = 30 * time.Second })
		time.Sleep(time.Minute)
		s.say(turn.Working)
		time.Sleep(31 * time.Second)
		s.write()
		s.say(turn.Idle) // before the watcher could see that
		s.wantEarlier("written at the end", true)
	})
}

// TestTwo has another rexiew that has seen the turn that is on.
func TestTwo(t *testing.T) {
	in(t, ago(time.Minute), func(s *shop) {
		s.say(turn.Working)
		time.Sleep(time.Minute)
		s.write()
		s.wantEarlier("the other one has not kept it yet", true)
		began := time.Now().Add(-time.Hour)
		s.set(func() { s.saved = git.Turn{Tree: "tree8", Began: began, Sure: time.Now()} })
		if u := s.want("kept by the other", turn.Ready, "tree8", false); u.Earlier || !u.Began.Equal(began) {
			t.Errorf("kept by the other: %+v", u)
		}
		s.write()
		if u := s.want("more of the same turn", turn.Ready, "tree8", false); u.Earlier {
			t.Errorf("more of the same turn: %+v", u)
		}
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.set(func() { s.saved = git.Turn{Tree: "tree9", Sure: time.Now()} })
		time.Sleep(5 * time.Minute)
		s.set(func() {
			if s.saved.Tree != "tree9" {
				t.Errorf("%q is written over what the other keeps", s.saved.Tree)
			}
		})
	})
}

// TestSure ends rexiew at some point of a turn, and wants what the next run is
// told to be true.
func TestSure(t *testing.T) {
	for name, test := range map[string]struct {
		do   func(s *shop) time.Time
		tree git.Tree
	}{
		"at rest": {func(*shop) time.Time { return time.Now().Add(-held) }, "tree0"},
		"a turn began": {func(s *shop) time.Time {
			at := time.Now()
			s.say(turn.Working)
			time.Sleep(150 * time.Second)
			return at
		}, "tree0"},
		"a turn wrote": {func(s *shop) time.Time {
			s.say(turn.Working)
			time.Sleep(time.Minute)
			s.write()
			time.Sleep(time.Minute)
			return time.Now().Add(-held)
		}, "tree1"},
		"a turn changed nothing": {func(s *shop) time.Time {
			s.say(turn.Working)
			time.Sleep(time.Minute)
			s.say(turn.Idle)
			time.Sleep(time.Minute)
			return time.Now().Add(-held)
		}, "tree0"},
		"a turn began, and that was held back": {func(s *shop) time.Time {
			time.Sleep(45 * time.Second) // it was kept five seconds ago
			at := time.Now().Add(-8 * time.Second)
			s.Tell(Agents{At: at, Agents: agents(turn.Working)})
			time.Sleep(2 * time.Second)
			return at
		}, "tree0"},
		"the agents are lost": {func(s *shop) time.Time {
			at := time.Now()
			s.Tell(Agents{At: at, Err: errors.New("rex died")})
			time.Sleep(150 * time.Second)
			return at
		}, "tree0"},
	} {
		t.Run(name, func(t *testing.T) {
			var end *shop
			var sure time.Time
			in(t, git.Turn{}, func(s *shop) {
				end = s
				s.say(turn.Idle)
				time.Sleep(time.Minute)
				s.say(turn.Working)
				time.Sleep(time.Minute)
				s.write()
				s.say(turn.Idle)
				time.Sleep(200 * time.Second)
				synctest.Wait()
				s.set(func() {
					if last := s.saved.Sure; time.Since(last) > 62*time.Second {
						t.Errorf("sure until %v before it ends", time.Since(last))
					}
				})
				sure = test.do(s).Add(-time.Second)
			})
			if end.saved.Tree != test.tree || !end.saved.Sure.Equal(sure) {
				t.Errorf("kept %+v, want %s and sure until %v", end.saved, test.tree, sure)
			}
		})
	}
}

// TestWrittenDuringTheSnapshot has an agent make a file before the snapshot of
// the start is done. The watcher learns of that only when it looks once more.
func TestWrittenDuringTheSnapshot(t *testing.T) {
	in(t, git.Turn{Tree: "tree7"}, func(s *shop) {
		s.set(func() { s.rest = 30 * time.Second })
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.set(func() {
			s.onTake = func() { time.AfterFunc(50*time.Millisecond, s.write) }
		})
		s.say(turn.Working)
		s.want("a write under way", turn.Missed, "", true)
		if s.saved.Tree != "" {
			t.Errorf("%q is still kept", s.saved.Tree)
		}
		if at := s.asked[len(s.asked)-1]; !at.Equal(s.taken[0].Add(s.took)) {
			t.Errorf("asked what was written at %v, with a snapshot from %v", at, s.taken)
		}
	})
}

// TestToldLate has the terminal's word come some time after it was said: the
// agent wrote in between.
func TestToldLate(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		said := time.Now()
		time.Sleep(3 * time.Second)
		s.write()
		time.Sleep(5 * time.Second)
		s.Tell(Agents{At: said, Agents: agents(turn.Working)})
		s.want("told late", turn.Missed, "", true)
	})
}

func TestLost(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.Tell(Agents{At: time.Now(), Err: errors.New("rex died")})
		if u := s.want("not connected", turn.None, "", false); u.Err == nil || u.Here != Somebody {
			t.Errorf("not connected: %+v", u)
		}
		s.say(turn.Working)
		if u := s.want("at work when it is back", turn.Missed, "", true); u.Err != nil {
			t.Errorf("connected again: %+v", u)
		}
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.say(turn.Working)
		time.Sleep(time.Minute)
		s.write()
		s.want("the turn after", turn.Ready, "tree0", true)
	})
}

// TestLostInBetween loses the agents after a turn that was seen, and finds them
// again after some time.
func TestLostInBetween(t *testing.T) {
	for name, test := range map[string]struct {
		before, after turn.State
		meanwhile     bool // something is written while they are lost
		later         bool // and once they are found
		want          bool
	}{
		"nothing was written":                 {turn.Idle, turn.Idle, false, false, false},
		"something was":                       {turn.Idle, turn.Idle, true, false, true},
		"the user writes later":               {turn.Idle, turn.Idle, false, true, false},
		"amid a turn":                         {turn.Working, turn.Working, true, false, true},
		"amid a turn that may be another":     {turn.Working, turn.Working, false, true, true},
		"amid a turn that went on without it": {turn.Working, turn.Idle, false, false, false},
		"to the end of a turn":                {turn.Working, turn.Idle, true, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			in(t, git.Turn{}, func(s *shop) {
				s.say(turn.Idle)
				time.Sleep(time.Minute)
				s.say(turn.Working)
				time.Sleep(time.Minute)
				s.write()
				time.Sleep(time.Minute)
				s.say(test.before)
				time.Sleep(time.Minute)
				for range 3 {
					s.Tell(Agents{At: time.Now(), Err: errors.New("rex died")})
					time.Sleep(20 * time.Second)
				}
				if test.meanwhile {
					s.write()
				}
				time.Sleep(20 * time.Second)
				s.say(test.after)
				time.Sleep(time.Minute)
				if test.later {
					s.write()
				}
				if u := s.want("found again", turn.Ready, "tree0", test.after == turn.Working); u.Earlier != test.want {
					t.Errorf("earlier is %v, want %v", u.Earlier, test.want)
				}
				if old := time.Since(s.saved.Sure) > 2*time.Minute; old != (test.want || test.after == turn.Working) {
					t.Errorf("sure until %v ago", time.Since(s.saved.Sure))
				}
				s.say(turn.Idle)
				time.Sleep(time.Minute)
				next := fmt.Sprint("tree", s.files)
				s.say(turn.Working)
				time.Sleep(time.Minute)
				s.write()
				if u := s.want("the next one", turn.Ready, next, true); u.Earlier {
					t.Error("the next one is told to be an earlier one")
				}
			})
		})
	}
}

// TestLostDuringACheck loses the agents while it looks whether something was
// written before that. What is written after it is not among it.
func TestLostDuringACheck(t *testing.T) {
	in(t, ago(time.Hour), func(s *shop) {
		s.set(func() { s.slow = 10 * time.Second })
		s.say(turn.Idle)
		time.Sleep(5 * time.Second)
		s.Tell(Agents{At: time.Now(), Err: errors.New("rex died")})
		time.Sleep(20 * time.Second)
		s.write()
		time.Sleep(20 * time.Second)
		s.say(turn.Idle)
		if u := s.want("found again", turn.Ready, "tree7", false); !u.Earlier {
			t.Error("nothing tells that there may have been another turn")
		}
	})
}

// TestLostAtItsStart loses the agents in a turn that has not written yet, so
// that it settles while no one can tell whether it is still the same.
func TestLostAtItsStart(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.say(turn.Working)
		time.Sleep(time.Minute)
		s.Tell(Agents{At: time.Now(), Err: errors.New("rex died")})
		time.Sleep(time.Minute)
		s.write()
		time.Sleep(time.Minute)
		s.say(turn.Idle)
		if u := s.want("found again", turn.Ready, "tree0", false); !u.Earlier {
			t.Error("it is told to be the last turn")
		}
	})
}

// TestLostBesideAnother has another rexiew see a turn while this one lost the
// agents, in a turn that it finds to have written only afterwards.
func TestLostBesideAnother(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.say(turn.Working)
		time.Sleep(time.Minute)
		s.Tell(Agents{At: time.Now(), Err: errors.New("rex died")})
		time.Sleep(time.Minute)
		s.write()
		s.set(func() { s.saved = git.Turn{Tree: "tree8", Sure: time.Now()} })
		time.Sleep(time.Minute)
		s.say(turn.Idle)
		if u := s.want("found again", turn.Ready, "tree0", false); !u.Earlier {
			t.Error("it is told to be the last turn")
		}
		s.set(func() {
			if s.saved.Tree != "tree8" {
				t.Errorf("%q is written over what the other keeps", s.saved.Tree)
			}
			s.saved.Sure = time.Now()
		})
		if u := s.want("the other is sure", turn.Ready, "tree8", false); u.Earlier {
			t.Error("the turn that the other saw is told to be an earlier one")
		}
	})
}

// TestFolderNotFound has an agent whose working tree is not found. It holds
// back the others for a while only, though nothing more is told of the agents.
func TestFolderNotFound(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.Tell(Agents{At: time.Now(), Agents: append(agents(turn.Idle), turn.Agent{State: turn.Working, Folder: "/lost"})})
		time.Sleep(time.Minute)
		s.Tell(Agents{At: time.Now(), Agents: append(agents(turn.Working), turn.Agent{State: turn.Working, Folder: "/lost"})})
		time.Sleep(time.Minute)
		s.write()
		s.want("another is not found", turn.Ready, "tree0", true)
	})
}

// TestFolderGivenUp has a turn end beside an agent whose working tree is looked
// for, and that could be a part of the turn. Nothing more is told after that, and
// the turn is over all the same once the other is waited for no longer.
func TestFolderGivenUp(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.say(turn.Working)
		time.Sleep(time.Minute)
		s.write()
		s.want("under way", turn.Ready, "tree0", true)
		s.Tell(Agents{At: time.Now(), Agents: append(agents(turn.Idle), turn.Agent{State: turn.Working, Folder: "/lost"})})
		synctest.Wait()
		s.Follower.mu.Lock()
		if !s.now.Running {
			t.Error("the turn is over while an agent of it may still work")
		}
		s.Follower.mu.Unlock()
		s.want("nothing more was told", turn.Ready, "tree0", false)
	})
}

// TestPace has an agent write the same file all the time, which leaves the
// files as they were.
func TestPace(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		s.set(func() { s.took = time.Second })
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.say(turn.Working)
		time.Sleep(time.Minute)
		s.set(func() { s.taken = nil })
		for range 200 {
			s.set(func() { s.writes = append(s.writes, time.Now()) })
			time.Sleep(time.Second)
		}
		s.set(func() {
			if n := len(s.taken); n < 5 || n > 12 {
				t.Errorf("%d snapshots of a second in 200 seconds", n)
			}
			// The first is that of the start, which has the context of Run.
			open := 0
			for _, ctx := range s.ctxs {
				if ctx != s.ctxs[0] && ctx.Err() == nil {
					open++
				}
			}
			if open > 1 {
				t.Errorf("%d contexts of comparisons are left", open)
			}
			s.writes = append(s.writes, time.Now())
		})
		time.Sleep(3 * time.Second) // one waits now
		s.write()
		end := time.Now()
		s.say(turn.Idle)
		time.Sleep(time.Millisecond)
		s.set(func() {
			if last := s.taken[len(s.taken)-1]; last.Before(end) {
				t.Errorf("at the end of the turn the last snapshot was %v before", end.Sub(last))
			}
		})
		s.write() // the user, and no part of the turn
		s.want("over", turn.Ready, "tree0", false)
	})
}

// TestEndWhileComparing ends the turn while a comparison runs, which is not to
// hold up the one that counts.
func TestEndWhileComparing(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.say(turn.Working)
		time.Sleep(time.Minute)
		s.set(func() {
			s.took = 20 * time.Second
			s.writes = append(s.writes, time.Now())
		})
		time.Sleep(10 * time.Second)
		s.write()
		s.set(func() { s.took = 0 })
		end := time.Now()
		s.say(turn.Idle)
		time.Sleep(time.Second)
		s.set(func() {
			if last := s.taken[len(s.taken)-1]; last.Before(end) || last.After(end.Add(10*time.Millisecond)) {
				t.Errorf("the snapshot at the end came %v after it", last.Sub(end))
			}
		})
		s.want("over", turn.Ready, "tree0", false)
	})
}

func TestSnapshotFails(t *testing.T) {
	in(t, git.Turn{Tree: "tree7"}, func(s *shop) {
		s.say(turn.Idle)
		time.Sleep(time.Minute)
		s.set(func() { s.fail = errors.New("no room") })
		s.say(turn.Working)
		s.want("the start is not known", turn.Missed, "", true)
	})
}

// TestSavesTheLast has saving take longer than a turn, and rexiew end while it
// goes on.
func TestSavesTheLast(t *testing.T) {
	var last *shop
	in(t, git.Turn{}, func(s *shop) {
		last = s
		s.set(func() { s.saving = 2 * time.Second })
		s.say(turn.Idle)
		for range 5 {
			time.Sleep(5 * time.Second)
			s.say(turn.Working)
			time.Sleep(2 * time.Second)
			s.write()
			s.say(turn.Idle)
		}
		time.Sleep(3 * time.Second)
	})
	if last.saved.Tree != "tree4" {
		t.Errorf("%q is kept after %d saves", last.saved.Tree, last.saves)
	}
}

// TestAnyOrder has turns of any length. What is told is never a snapshot that
// lacks a write from before the turn or has one from within it.
func TestAnyOrder(t *testing.T) {
	ready, missed := 0, 0
	for seed := range uint64(150) {
		in(t, git.Turn{}, func(s *shop) {
			r := rand.New(rand.NewPCG(seed, 1))
			some := func(most time.Duration) time.Duration { return time.Duration(r.Int64N(int64(most))) }
			s.set(func() { s.took, s.rest = some(3*time.Second), time.Second+some(10*time.Second) })
			s.say(turn.Idle)
			time.Sleep(20 * time.Second)
			starts := map[string]bool{}
			lastStart, wrote := "", false
			for range 6 {
				begin := fmt.Sprint("tree", s.files)
				s.say(turn.Working)
				changed := false
				for range r.IntN(4) {
					time.Sleep(some(8 * time.Second))
					s.write()
					changed = true
				}
				time.Sleep(some(8 * time.Second))
				s.say([]turn.State{turn.Idle, turn.Done}[r.IntN(2)])
				if changed {
					starts[begin], lastStart, wrote = true, begin, true
				}
				time.Sleep(12*time.Second + some(20*time.Second))
				if r.IntN(3) == 0 {
					s.write()
				}
				time.Sleep(12 * time.Second)
			}
			time.Sleep(2 * time.Minute)
			synctest.Wait()
			switch u := *s.now; {
			case u.Known == turn.Ready && u.Tree != lastStart:
				t.Errorf("seed %d: the last turn is told to begin at %q, and began at %q", seed, u.Tree, lastStart)
			case u.Known == turn.Ready:
				ready++
				if d := time.Since(s.saved.Sure); d > 2*time.Minute {
					t.Errorf("seed %d: sure only until %v ago", seed, d)
				}
			case u.Known == turn.Missed:
				missed++
			case wrote:
				t.Errorf("seed %d: no turn is told of, and there were %v", seed, starts)
			}
		})
	}
	if ready < 30 || missed < 10 {
		t.Errorf("%d were seen and %d missed, which tests too little", ready, missed)
	}
}

func TestNextEnds(t *testing.T) {
	in(t, git.Turn{}, func(s *shop) {
		if _, err := s.Next(s.t.Context()); err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithTimeout(s.t.Context(), time.Hour)
		defer stop()
		if u, err := s.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Next = %+v, %v with nothing new", u, err)
		}
	})
}
