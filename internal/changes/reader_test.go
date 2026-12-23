package changes

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/watch"
)

// world is a repository made up of one number: its only file has that many
// lines. The tests with it run in synctest, on a clock that jumps ahead when
// all wait.
//
// mu is for what a timer changes while the Reader runs.
type world struct {
	mu    sync.Mutex
	lines int
	head  string
	mark  int           // what a look sees of the files
	marks int           // how many marks there were
	at    time.Time     // of the last write, which the folder keeps
	took  time.Duration // how long a snapshot takes
	fail  error

	reads, diffs, running int
	looks                 int
	lookFails             error
	lost                  string // the base that cannot be found
	watched               Scope  // of the last watcher that was made
	onHead                func() // called when a read begins
	onSnapshot            func() // called when one has seen the files and is not done
	onWritten             func() // called when a read is done but for its last question
}

func (w *world) write(lines int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lines, w.at = lines, time.Now()
	w.marks++
	w.mark = w.marks
}

// briefly has other lines until undo is called, in a file that is then gone:
// a look from after that sees no more than one from before.
func (w *world) briefly(lines int) (undo func()) {
	was, mark := w.lines, w.mark
	w.write(lines)
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.lines, w.mark, w.at = was, mark, time.Now()
	}
}

// set changes how things go from now on.
func (w *world) set(took time.Duration, fail error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.took, w.fail = took, fail
}

func (w *world) now() (lines int, took time.Duration, fail error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.lines, w.took, w.fail
}

func (w *world) look() (mark int, written time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.mark, w.at
}

func (w *world) HeadTree(context.Context) (git.Tree, error) {
	if w.onHead != nil {
		w.onHead()
	}
	return "0", nil
}

// The tree of a branch or a commit has its name.

func (w *world) MergeBaseTree(_ context.Context, base string) (git.Tree, error) {
	if base == w.lost {
		return "", errors.New("no " + base)
	}
	return git.Tree(base), nil
}

func (w *world) ParentTree(_ context.Context, rev string) (git.Tree, error) {
	return git.Tree("before " + rev), nil
}

func (w *world) CommitTree(_ context.Context, rev string) (git.Tree, error) {
	return git.Tree(rev), nil
}

func (w *world) WholeTree(_ context.Context, t git.Tree) (git.Tree, error) {
	if string(t) == w.lost {
		return "", git.ErrTreeGone
	}
	return t, nil
}

func (w *world) HeadCommit(context.Context) (git.Commit, error) {
	return git.Commit{ID: "1", Subject: w.head}, nil
}

func (w *world) Snapshot(ctx context.Context) (git.Tree, error) {
	w.reads++
	w.running++
	defer func() { w.running-- }()
	if w.running > 1 {
		panic("two reads at once")
	}
	seen, took, fail := w.now()
	if w.onSnapshot != nil {
		w.onSnapshot()
	}
	if err := sleepUntil(ctx, time.Now().Add(took)); err != nil {
		return "", err
	}
	return git.Tree(strconv.Itoa(seen)), fail
}

func (w *world) Diff(ctx context.Context, from, to git.Tree) ([]git.File, error) {
	w.diffs++
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if to == "0" {
		return nil, nil
	}
	n, err := strconv.Atoi(string(to))
	if err != nil {
		return nil, err
	}
	if n > 1000 {
		return nil, &git.TooManyFilesError{Count: n}
	}
	text := ""
	for i := range n {
		text += fmt.Sprintln(i)
	}
	return []git.File{{Path: "since " + string(from), Status: git.Added, New: git.Version{ID: string(to), Content: git.Content{Text: text, Lines: n}}}}, nil
}

// worldWatch looks at a world every second, as the real watcher does.
type worldWatch struct {
	w      *world
	looked bool
	mark   int
	at     time.Time
	due    time.Time
}

func (l *worldWatch) Next(ctx context.Context) (watch.Change, error) {
	for {
		if err := sleepUntil(ctx, l.due); err != nil {
			return watch.Change{}, err
		}
		l.w.looks++
		l.due = time.Now().Add(time.Second)
		if err := l.w.lookFails; err != nil {
			return watch.Change{Files: true, Refs: true, Err: err}, nil
		}
		first, was := !l.looked, l.mark
		l.looked, l.at = true, time.Now()
		l.mark, _ = l.w.look()
		if first || was != l.mark {
			return watch.Change{Files: true}, nil
		}
	}
}

func (l *worldWatch) Written(context.Context, time.Time, time.Time) (bool, error) {
	if !l.looked {
		return false, watch.ErrNotReady
	}
	_, at := l.w.look()
	if l.w.onWritten != nil {
		l.w.onWritten()
	}
	return at.After(l.at), nil
}

func inWorld(t *testing.T, test func(t *testing.T, w *world, r *Reader)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := &world{took: 10 * time.Millisecond, head: "h"}
		w.write(1)
		test(t, w, newReader(w, Uncommitted{}, func(s Scope) watcher { w.watched = s; return &worldWatch{w: w} }, quiet))
	})
}

var errQuiet = errors.New("nothing to tell")

// nothing fails when r has something to tell within d.
func nothing(t *testing.T, r *Reader, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeoutCause(t.Context(), d, errQuiet)
	defer cancel()
	if u, err := r.Next(ctx); !errors.Is(err, errQuiet) {
		t.Errorf("Next = %+v, %v, want nothing", u, err)
	}
}

func added(u Update) int {
	if u.State == nil || len(u.State.Files) == 0 {
		return 0
	}
	return u.State.Files[0].Added
}

func TestChangeDuringRead(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		reads := w.reads
		w.write(2)
		n := 2
		w.onSnapshot = func() {
			w.onSnapshot = nil
			for range 50 {
				n++
				w.write(n)
			}
		}
		if got := added(next(t, r)); got != 2 {
			t.Errorf("the first read gave %d", got)
		}
		if got := added(next(t, r)); got != n {
			t.Errorf("the second read gave %d, want %d", got, n)
		}
		nothing(t, r, time.Minute)
		if got := w.reads - reads; got != 2 {
			t.Errorf("%d reads, want 2", got)
		}
	})
}

// TestGoneAfterRead makes a file between the look and the read, and removes it
// before the next look, so that the two looks see the same.
func TestGoneAfterRead(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		w.write(2)
		var remove func()
		w.onHead = func() {
			w.onHead = nil
			time.Sleep(time.Millisecond)
			remove = w.briefly(7)
		}
		if got := added(next(t, r)); got != 7 {
			t.Fatalf("the read gave %d, want 7", got)
		}
		remove()
		if got := added(next(t, r)); got != 2 {
			t.Errorf("after the file is gone: %d, want 2", got)
		}
		nothing(t, r, time.Minute)
	})
}

func TestNothingNew(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		nothing(t, r, time.Hour)
		if w.reads != 1 {
			t.Errorf("%d reads while nothing changed, want 1", w.reads)
		}
		w.write(1) // the same text again
		nothing(t, r, time.Hour)
		if w.reads != 2 || w.diffs != 1 {
			t.Errorf("%d reads and %d diffs, want 2 and 1", w.reads, w.diffs)
		}
	})
}

func TestRefresh(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		first := next(t, r)
		r.Refresh()
		r.Refresh()
		if u := next(t, r); !u.Asked || u.Changed || u.State != first.State {
			t.Errorf("with nothing new: %+v", u)
		}
		nothing(t, r, time.Minute) // two in a row are one

		// It does not wait for the next look or the rest after a slow read.
		w.took = 10 * time.Second
		r.Refresh()
		next(t, r)
		start := time.Now()
		time.AfterFunc(time.Millisecond, func() { w.write(5); r.Refresh() })
		if u := next(t, r); !u.Asked || added(u) != 5 || time.Since(start) > 11*time.Second {
			t.Errorf("after %v: %+v", time.Since(start), u)
		}

		// The read under way began before the call, so it is no answer.
		w.write(6)
		w.onSnapshot = func() { w.onSnapshot = nil; w.write(7); r.Refresh() }
		if u := next(t, r); u.Asked || added(u) != 6 {
			t.Errorf("the read under way gave %+v", u)
		}
		if u := next(t, r); !u.Asked || added(u) != 7 {
			t.Errorf("the read after it gave %+v", u)
		}
	})
}

func TestRest(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		w.took = time.Second
		var starts []time.Time
		for n := range 4 {
			w.write(10 + n)
			next(t, r)
			starts = append(starts, time.Now())
		}
		for i := range starts[1:] {
			if d := starts[i+1].Sub(starts[i]); d < 20*time.Second || d > 22*time.Second {
				t.Errorf("%v between two reads of a second", d)
			}
		}
		w.took = 10 * time.Second
		w.write(20)
		next(t, r)
		start := time.Now()
		w.write(21)
		next(t, r)
		if d := time.Since(start); d > maxRest+time.Second {
			t.Errorf("a rest of %v", d)
		}
	})
}

func TestFailure(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		w.fail = errors.New("no luck")
		if u := next(t, r); !errors.Is(u.Err, w.fail) || u.State != nil {
			t.Errorf("a failure at the start gave %+v", u)
		}
		w.fail = nil
		good := next(t, r)
		if good.Err != nil || !good.Changed || added(good) != 1 {
			t.Fatalf("after it: %+v", good)
		}

		w.fail = errors.New("bad luck")
		w.write(2)
		if u := next(t, r); !errors.Is(u.Err, w.fail) || u.State != good.State || u.Changed {
			t.Errorf("a failure later gave %+v", u)
		}
		reads := w.reads
		nothing(t, r, 10*time.Minute) // the same failure is no news
		// After 1, 2, 4 ... seconds, and then each minute.
		if n := w.reads - reads; n < 12 || n > 16 {
			t.Errorf("%d tries in ten minutes", n)
		}
		r.Refresh()
		if u := next(t, r); !u.Asked || !errors.Is(u.Err, w.fail) {
			t.Errorf("asked while it fails: %+v", u)
		}
		w.write(1)
		w.fail = nil
		if u := next(t, r); u.Err != nil || u.Changed || u.State != good.State {
			t.Errorf("back to where it was: %+v", u)
		}
		nothing(t, r, time.Hour)
	})
}

func TestReadThatHangs(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		w.took = 90 * time.Second
		if u := next(t, r); u.Err != nil {
			t.Errorf("the first read has more time, but: %v", u.Err)
		}
		w.write(2)
		start := time.Now()
		u := next(t, r)
		if !errors.Is(u.Err, context.DeadlineExceeded) || time.Since(start) > 2*time.Minute {
			t.Errorf("after %v: %v", time.Since(start), u.Err)
		}
	})
}

func TestWatcherFails(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		w.lookFails = errors.New("cannot look")
		if u := next(t, r); added(u) != 1 || u.Err != nil {
			t.Errorf("the first read: %+v", u)
		}
		w.write(2)
		if u := next(t, r); added(u) != 2 || u.Err != nil {
			t.Errorf("a change while the look fails: %+v", u)
		}
		w.lookFails = nil
		w.write(3)
		if u := next(t, r); added(u) != 3 {
			t.Errorf("a change after: %+v", u)
		}
	})
}

// TestStopped ends a call at each of the moments it can be in, and checks that
// the change it knew of comes with the next one.
func TestStopped(t *testing.T) {
	for _, after := range []time.Duration{0, 500 * time.Millisecond, 995 * time.Millisecond} {
		t.Run(after.String(), func(t *testing.T) {
			inWorld(t, func(t *testing.T, w *world, r *Reader) {
				next(t, r)
				w.write(2)
				cause := errors.New("a comment is being written")
				ctx, cancel := context.WithCancelCause(t.Context())
				time.AfterFunc(after, func() { cancel(cause) })
				if u, err := r.Next(ctx); !errors.Is(err, cause) {
					t.Fatalf("Next = %+v, %v", u, err)
				}
				reads := w.reads
				time.Sleep(time.Hour)
				if w.reads != reads {
					t.Error("it reads though no one waits")
				}
				if u := next(t, r); added(u) != 2 || !u.Changed {
					t.Errorf("the call after gave %+v", u)
				}
			})
		})
	}
}

// endedLate is a context at the moment it ends: it says so itself, and those
// made from it do not know yet.
type endedLate struct {
	context.Context
	ended atomic.Bool
}

func (c *endedLate) Err() error {
	if c.ended.Load() {
		return context.Canceled
	}
	return c.Context.Err()
}

// A read that is done when the stop comes is dropped, so it has to be made
// again.
func TestStoppedAtTheEnd(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		w.write(2)
		ctx := &endedLate{Context: t.Context()}
		w.onWritten = func() { w.onWritten = nil; ctx.ended.Store(true) }
		if u, err := r.Next(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Next = %+v, %v", u, err)
		}
		if u := next(t, r); added(u) != 2 || !u.Changed {
			t.Errorf("the call after gave %+v", u)
		}
	})
}

// To be stopped is no failure, so the next read does not wait longer for it.
func TestStoppedOften(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		w.write(2)
		for range 7 {
			ctx, cancel := context.WithCancel(t.Context())
			w.onSnapshot = cancel
			if u, err := r.Next(ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("Next = %+v, %v", u, err)
			}
		}
		w.onSnapshot = nil
		start := time.Now()
		if u := next(t, r); added(u) != 2 {
			t.Errorf("the call after gave %+v", u)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("it came after %v", took)
		}
	})
}

func TestStoppedWhenAsked(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		r.Refresh()
		ctx, cancel := context.WithCancel(t.Context())
		w.onSnapshot = func() { w.onSnapshot = nil; cancel() }
		if _, err := r.Next(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if u := next(t, r); !u.Asked {
			t.Errorf("the answer got lost: %+v", u)
		}
	})
}

func TestTwoCalls(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error)
		go func() { _, err := r.Next(ctx); done <- err }()
		synctest.Wait()
		// The second waits, and can be ended while it does.
		nothing(t, r, time.Second)
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
		w.write(2)
		if u := next(t, r); added(u) != 2 {
			t.Errorf("after both: %+v", u)
		}
	})
}

// TestOnce reads what Next has not told of, and leaves that for Next.
func TestOnce(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		once := func() int {
			t.Helper()
			got := r.Once(t.Context(), Uncommitted{})[0]
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			return got.Files[0].New.Lines
		}
		if n := once(); n != 1 {
			t.Errorf("before Next it has %d lines", n)
		}
		next(t, r)
		w.write(5)
		if n := once(); n != 5 {
			t.Errorf("after a change it has %d lines", n)
		}
		if u := next(t, r); added(u) != 5 || !u.Changed {
			t.Errorf("Next = %+v", u)
		}
		nothing(t, r, time.Minute)
		w.write(20_431)
		if got := r.Once(t.Context(), Uncommitted{})[0]; got.Err == nil || got.Files != nil {
			t.Errorf("of too many it has %+v", got)
		}
		w.set(0, errors.New("no luck"))
		if got := r.Once(t.Context(), Uncommitted{})[0]; got.Err == nil {
			t.Error("a failure is not told")
		}
		w.set(time.Hour, nil)
		if got := r.Once(t.Context(), Uncommitted{})[0]; !errors.Is(got.Err, context.DeadlineExceeded) {
			t.Errorf("a read that hangs gave %v", got.Err)
		}
	})
}

// TestOnceOfSeveral reads the working tree a single time, so that the scopes
// cannot tell of two different ones.
func TestOnceOfSeveral(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		w.lost = "gone"
		w.onSnapshot = func() { w.write(w.lines + 1) }
		got := r.Once(t.Context(), Branch{"gone"}, Branch{"main"}, Commits{"6", "7"}, Uncommitted{})
		var is []string
		for _, g := range got {
			if g.Err != nil {
				is = append(is, g.Err.Error())
				continue
			}
			is = append(is, fmt.Sprint(g.Files[0].Path, " ", g.Files[0].New.Lines))
		}
		if want := []string{"no gone", "since main 1", "since before 6 7", "since 0 1"}; !slices.Equal(is, want) {
			t.Errorf("Once = %q, want %q", is, want)
		}
		if w.reads != 1 {
			t.Errorf("the working tree was read %d times", w.reads)
		}
	})
}

func TestTooMany(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		w.write(20_431)
		if u := next(t, r); u.State.TooMany != 20_431 || len(u.State.Files) != 0 || u.Err != nil || !u.Changed {
			t.Errorf("Next = %+v", u)
		}
		w.write(20_431)
		nothing(t, r, time.Minute)
		if w.diffs != 1 {
			t.Errorf("the same trees were compared %d times", w.diffs)
		}
	})
}

func TestCommitWithSameTree(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		w.write(0)
		if u := next(t, r); u.State.Head.Subject != "h" {
			t.Errorf("Next = %+v", u.State)
		}
		w.head = "amended"
		w.write(0)
		if u := next(t, r); u.State.Head.Subject != "amended" || !u.Changed {
			t.Errorf("after another commit: %+v", u.State)
		}
	})
}

// TestAnyOrder lets writes, failures, refreshes and stops come at random, and
// checks that nothing goes back in time and that the last write is shown.
func TestAnyOrder(t *testing.T) {
	for seed := range uint64(200) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			rnd := rand.New(rand.NewPCG(seed, 0))
			var mu sync.Mutex // for rnd
			scopes := []Scope{Uncommitted{}, Branch{"main"}, Branch{"old"}, Commits{"2", "1"}}
			// check tells that u is one scope from its beginning to its end.
			check := func(u Update) {
				t.Helper()
				from := map[Scope]string{scopes[0]: "since 0", scopes[1]: "since main", scopes[2]: "since old", scopes[3]: "since before 2"}[u.Scope]
				if u.State != nil && len(u.State.Files) > 0 && u.State.Files[0].Path != from {
					t.Fatalf("seed %d: %q is told of as %+v", seed, u.State.Files[0].Path, u.Scope)
				}
			}
			ms := func(n int) time.Duration { return time.Duration(rnd.IntN(n)) * time.Millisecond }
			for i := range 40 {
				time.AfterFunc(ms(60_000), func() {
					mu.Lock()
					defer mu.Unlock()
					lines, took, fail := w.now()
					switch rnd.IntN(7) {
					case 0:
						r.Refresh()
					case 1:
						w.set(took, errors.New("no luck"))
					case 2:
						w.set(ms(3000), fail)
					case 3, 4:
						r.SetScope(scopes[rnd.IntN(len(scopes))])
					default:
						w.set(took, nil)
						w.write(lines + 1 + i%2)
					}
				})
			}
			shown := 0
			for start := time.Now(); time.Since(start) < 70*time.Second; {
				mu.Lock()
				patience := ms(20_000)
				mu.Unlock()
				ctx, cancel := context.WithTimeout(t.Context(), patience)
				u, err := r.Next(ctx)
				cancel()
				if err != nil {
					continue
				}
				check(u)
				if u.Scope == scopes[3] {
					continue
				}
				if u.Err == nil && added(u) < shown {
					t.Fatalf("seed %d: %d lines are shown after %d", seed, added(u), shown)
				}
				shown = max(shown, added(u))
			}
			w.set(0, nil)
			want, _, _ := w.now()
			scope := scopes[rnd.IntN(3)]
			// No Refresh: the change of scope alone has to bring them.
			r.SetScope(scope)
			var at Scope
			for shown != want || at != scope {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
				u, err := r.Next(ctx)
				cancel()
				if err != nil {
					t.Fatalf("seed %d: %d lines of %+v are shown, want %d of %+v", seed, shown, at, want, scope)
				}
				check(u)
				shown, at = added(u), u.Scope
			}
		})
	}
}
