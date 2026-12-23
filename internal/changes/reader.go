package changes

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/watch"
)

const (
	// readTimeout is how long a read may take before it counts as failed. The
	// first one has only the limits of each run of git: in a large repository,
	// adding every file can take minutes, and one stopped halfway starts over.
	readTimeout = time.Minute
	// A read begins restFactor times as long after the one before began as
	// that one took, up to maxRest, so that a repository that changes all the
	// time costs about five percent of the time.
	restFactor = 20
	maxRest    = 30 * time.Second
	// After a failure the wait starts at minRetry and doubles up to maxRetry.
	minRetry = time.Second
	maxRetry = time.Minute
)

// Update is what Reader.Next has to tell.
type Update struct {
	// Scope is what State is of. It is not the one asked for last when that
	// was after the read: drop the Update then, another one comes.
	Scope Scope
	// State is what to show. After a failure it is the last one that was
	// read, and nil when there is none.
	State *State
	// Changed tells that State is not the one of the Update before.
	Changed bool
	// Asked tells that this answers Refresh. It can come with nothing
	// changed.
	Asked bool
	// Err is why the last read failed: State may be out of date until an
	// Update comes without it. The reads go on by themselves.
	Err error
}

// Reader reads the changes of one repository, and reads them again when it
// changed. It has no goroutine: all is done by the one who waits in Next.
type Reader struct {
	repo  repo
	watch func(Scope) watcher // makes one that knows nothing yet
	log   *slog.Logger

	turn  chan struct{} // holds one while a Next runs, which guards these:
	scope Scope         // what all below is of
	taken int           // what calls was when scope was taken over
	w     watcher
	// again tells that the next read needs no change to begin: the last one
	// failed, was stopped, or may have seen what w has not. A new watcher is
	// made for it, since w can only tell what changed since it looked.
	again bool
	due   time.Time // when the next read may begin
	retry time.Duration
	last  *State // the last one given; nil when there is none
	trees trees  // of last
	err   string // the failure last told of; empty after a success

	mu    sync.Mutex
	asked bool
	want  Scope                   // the one asked for last, which scope becomes
	calls int                     // how often one was asked for
	wake  context.CancelCauseFunc // ends the wait of Next; nil when it does not wait
	stop  context.CancelCauseFunc // ends the read of Next; nil when it does not read
}

// watcher is what a Reader needs of a *watch.Watcher.
type watcher interface {
	Next(ctx context.Context) (watch.Change, error)
	Written(ctx context.Context, from, to time.Time) (bool, error)
}

// NewReader makes a Reader for s in r. It does nothing until Next is called,
// and needs no closing.
func NewReader(r *git.Repo, s Scope, log *slog.Logger) *Reader {
	return newReader(r, s, func(s Scope) watcher { return watch.New(r, log, s.revs()...) }, log)
}

func newReader(r repo, s Scope, w func(Scope) watcher, log *slog.Logger) *Reader {
	return &Reader{repo: r, scope: s, want: s, watch: w, log: log, turn: make(chan struct{}, 1), again: true}
}

// Next waits until there is something new to show and returns it. The first
// call returns as soon as the changes are read. It returns when what is shown
// changed, when a read fails or the first one after that does not, and to
// answer Refresh. A failure that goes on is told of once.
//
// What happens while no one waits is not lost: the next call finds it, and
// reads once however much it was. The same goes for a call that ctx ended.
// So reading can be put off for as long as the State must stay as it is, by
// not calling Next or by ending its ctx.
//
// The error is for the end of ctx only, and is its cause. A second call at
// the same time waits for the first to return.
func (r *Reader) Next(ctx context.Context) (Update, error) {
	select {
	case r.turn <- struct{}{}:
		defer func() { <-r.turn }()
	case <-ctx.Done():
		return Update{}, context.Cause(ctx)
	}
	for {
		if err := r.wait(ctx); err != nil {
			return Update{}, err
		}
		rctx, asked, ok := r.begin(ctx)
		if !ok {
			continue
		}
		s, t, err := r.read(rctx, asked)
		if stopped := r.end(rctx); stopped || ctx.Err() != nil {
			r.again = true // the read may have been done, and is dropped here
			if asked {
				r.Refresh()
			}
			if ctx.Err() != nil {
				return Update{}, context.Cause(ctx)
			}
			continue
		}
		if u, ok := r.take(s, t, err); ok || asked {
			u.Scope, u.Asked = r.scope, asked
			return u, nil
		}
	}
}

// SetScope changes what is read. A read under way is ended, and all that is
// known of the scope before is dropped: the next Update is one of s, and comes
// as the first one of a Reader does. That is so for the scope there already is
// as well: whoever asks has dropped what it had, and may have been at another
// scope since, which the Reader never got to. It returns at once and may be
// called at any time.
func (r *Reader) SetScope(s Scope) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.want = s
	r.calls++
	for _, end := range []context.CancelCauseFunc{r.wake, r.stop} {
		if end != nil {
			end(nil)
		}
	}
}

// adopt makes the scope asked for the one to read.
func (r *Reader) adopt() {
	r.mu.Lock()
	want, calls := r.want, r.calls
	r.mu.Unlock()
	if calls == r.taken {
		return
	}
	r.scope, r.taken, r.again = want, calls, true
	r.last, r.trees, r.err = nil, trees{}, ""
	r.due, r.retry = time.Time{}, 0
}

// begin is for a read of scope, whose context SetScope ends. ok is false when
// a scope was asked for since.
func (r *Reader) begin(ctx context.Context) (rctx context.Context, asked, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.calls != r.taken {
		return nil, false, false
	}
	asked, r.asked = r.asked, false
	rctx, r.stop = context.WithCancelCause(ctx)
	return rctx, asked, true
}

// end is for after the read, and tells whether it was stopped: by the caller of
// Next, or as a scope was asked for since.
func (r *Reader) end(rctx context.Context) (stopped bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stopped = rctx.Err() != nil
	r.stop(nil)
	r.stop = nil
	return stopped
}

// Refresh has the changes read once more, now and even when nothing seems to
// have changed. The answer is an Update with Asked set, from a read that began
// after this call. It returns at once and may be called at any time.
func (r *Reader) Refresh() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = true
	if r.wake != nil {
		r.wake(nil)
	}
}

// wait returns when it is time to read: after a change, or at once when asked.
func (r *Reader) wait(ctx context.Context) error {
	r.adopt()
	if wctx, stop, ok := r.wakeable(ctx); ok {
		err := r.waitChange(wctx, r.due)
		stop()
		if err == nil {
			return nil
		}
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	r.adopt()
	r.again = true
	return r.waitChange(ctx, time.Time{})
}

// wakeable is ctx, but ended by Refresh and SetScope too. ok is false when one
// of them was called already.
func (r *Reader) wakeable(ctx context.Context) (wctx context.Context, stop func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asked || r.calls != r.taken {
		return nil, nil, false
	}
	wctx, r.wake = context.WithCancelCause(ctx)
	return wctx, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.wake(nil)
		r.wake = nil
	}, true
}

// waitChange rests until due and then waits for a change. The rest comes
// first, so that the look of the watcher is right before the read.
func (r *Reader) waitChange(ctx context.Context, due time.Time) error {
	if err := sleepUntil(ctx, due); err != nil {
		return err
	}
	if r.again {
		r.w = r.watch(r.scope)
	}
	// A failed look is a reason to read as well, and the watcher logs it.
	if _, err := r.w.Next(ctx); err != nil {
		return err
	}
	r.again = true // until the read is done
	return nil
}

func sleepUntil(ctx context.Context, due time.Time) error {
	if d := time.Until(due); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
		}
	}
	return context.Cause(ctx)
}

// read is the changes as they are now. It is the last State itself when the
// trees are the same, unless they are to be compared anyway.
func (r *Reader) read(ctx context.Context, anyway bool) (*State, trees, error) {
	start, caller := time.Now(), ctx
	if r.last != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeoutCause(ctx, readTimeout, timeoutError{})
		defer cancel()
	}
	s, t, err := r.readTrees(ctx, anyway)
	if err != nil && caller.Err() != nil {
		return nil, trees{}, err // stopped, which is no failure to wait after
	}
	if err != nil {
		r.retry = min(max(2*r.retry, minRetry), maxRetry)
		r.due = time.Now().Add(r.retry)
		return nil, trees{}, err
	}
	r.retry, r.due = 0, time.Time{}
	if r.last != nil { // the first has everything to read, and says little about the next
		r.due = start.Add(min(restFactor*time.Since(start), maxRest))
	}
	// A file made after the look and read here can be gone by the next look,
	// which then sees no difference. When the look failed there is no telling,
	// and the watcher gives a change once a look succeeds.
	written, _ := r.w.Written(ctx, start, time.Now())
	r.again = written || ctx.Err() != nil
	return s, t, nil
}

type timeoutError struct{}

func (timeoutError) Error() string { return "timed out after " + readTimeout.String() }
func (timeoutError) Unwrap() error { return context.DeadlineExceeded }

func (r *Reader) readTrees(ctx context.Context, anyway bool) (*State, trees, error) {
	t, err := r.scope.trees(ctx, r.repo)
	if err != nil {
		return nil, t, err
	}
	// With no file to show, the commit is shown, and it can be another one
	// with the same tree.
	if !anyway && r.last != nil && t == r.trees && !r.last.empty() {
		return r.last, t, nil
	}
	s, err := load(ctx, r.repo, t, r.last)
	return s, t, err
}

// take makes what was read the last State. ok is false when there is nothing
// to tell.
func (r *Reader) take(s *State, t trees, err error) (u Update, ok bool) {
	if err != nil {
		// Failed again in the same way: the one told of still stands.
		ok = err.Error() != r.err
		if ok {
			r.log.Warn("cannot read the changes", logging.KeyError, err, logging.KeyStderr, run.Stderr(err))
		}
		r.err = err.Error()
		return Update{State: r.last, Err: err}, ok
	}
	recovered := r.err != ""
	r.err, r.trees = "", t
	if s.equal(r.last) {
		return Update{State: r.last}, recovered
	}
	r.last = s
	return Update{State: s, Changed: true}, true
}
