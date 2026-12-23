// Package watch finds out that a repository changed, so that the screen can
// be read again. It looks at the times and sizes of the files every second
// and compares them with what they were. Git runs only when something moved.
//
// It takes no notifications of the operating system: those need a descriptor
// for each file on some systems, have limits that a large repository goes
// over, and get lost when many come at once. A look costs little and misses
// nothing for good, since each one compares all of it.
package watch

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/run"
)

const (
	// interval is the time between two checks.
	interval = time.Second
	// A check that takes long is followed by a rest restFactor times as long,
	// up to maxRest, so that a large repository costs about one percent of a
	// processor.
	restFactor = 100
	maxRest    = 30 * time.Second
	// After a failure the wait starts at interval and doubles up to maxRetry.
	maxRetry = time.Minute
)

// Change is what may have changed. A change that makes no difference to what
// is compared is reported too, such as a file written again with the same
// text, so compare the trees before drawing.
type Change struct {
	// Files is for the files of the working tree, and what git takes from
	// them: the index and the rules of what to ignore.
	Files bool
	// Refs is for HEAD, the branch it is on, the other commits looked at, a
	// fetch, and the settings of the repository.
	Refs bool
	// Err is why the check failed. It is not known what changed then, so both
	// of the others are set.
	Err error
}

// Watcher finds the changes of one repository. It has no goroutine and keeps
// no file open: the checks are made by the one who waits in Next.
type Watcher struct {
	repo repo
	log  *slog.Logger
	stat statFunc
	revs []string

	// These are only for Next.
	due   time.Time     // when the next check may start
	retry time.Duration // the wait after the last failure; zero after a success

	hurry chan struct{} // holds one when the next check is not to wait

	mu   sync.Mutex
	last *look // nil until a check succeeds; never changed once it is here
	// looked is closed when last becomes another one.
	looked chan struct{}
}

// repo is what a Watcher needs of a *git.Repo.
type repo interface {
	Places(ctx context.Context) (git.Places, error)
	RefFiles(revs ...string) []string
}

// New makes a Watcher for r. It does nothing until Next is called, and needs
// no closing. revs are names of commits to look at besides HEAD, as branches
// that another worktree or a push moves.
func New(r *git.Repo, log *slog.Logger, revs ...string) *Watcher { return newWatcher(r, log, revs...) }

func newWatcher(r repo, log *slog.Logger, revs ...string) *Watcher {
	return &Watcher{repo: r, log: log, stat: statPath, revs: revs, hurry: make(chan struct{}, 1), looked: make(chan struct{})}
}

// Next waits until something changed since the last call returned, and tells
// what. All that happened since comes as one Change, also when it was during
// the time no one waited. The first call returns as soon as it has something
// to compare with later, with both Files and Refs set: what is read after it
// misses no change.
//
// A check that fails is given as a Change with Err set. Call Next again as
// after any other; it waits longer after each failure in a row. The error is
// for the end of ctx only, and is its cause.
//
// One call at a time.
func (w *Watcher) Next(ctx context.Context) (Change, error) {
	for {
		if err := w.sleep(ctx); err != nil {
			return Change{}, err
		}
		start := time.Now()
		ch, listing, err := w.check(ctx)
		end := time.Now()
		if err != nil {
			if ctx.Err() != nil {
				return Change{}, context.Cause(ctx)
			}
			w.retry = min(max(2*w.retry, interval), maxRetry)
			w.due = end.Add(w.retry)
			w.log.Warn("cannot tell what changed", logging.KeyError, err, logging.KeyStderr, run.Stderr(err))
			return Change{Files: true, Refs: true, Err: err}, nil
		}
		w.retry = 0
		w.due = end.Add(rest(end.Sub(start) - listing))
		if ch != (Change{}) {
			return ch, nil
		}
	}
}

// rest is how long to wait after a check that took this long.
func rest(took time.Duration) time.Duration {
	return min(max(restFactor*took, interval), maxRest)
}

// sleep waits until the next check is due, or Looked asks for it.
func (w *Watcher) sleep(ctx context.Context) error {
	if d := time.Until(w.due); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-w.hurry:
		case <-ctx.Done():
		}
	}
	return context.Cause(ctx)
}

// check compares how things are with the last look. listing is the part of its
// time spent asking git, which is not to count for the rest: it happens only
// after a change.
func (w *Watcher) check(ctx context.Context) (ch Change, listing time.Duration, err error) {
	at := time.Now()
	last := w.lastLook()
	first := last == nil
	if first {
		last = &look{}
	}
	now, err := w.again(ctx, last)
	if err != nil {
		return Change{}, 0, err
	}
	ch = Change{
		Files: now.files.differ(last.files) || now.rules.differ(last.rules),
		Refs:  now.refs.differ(last.refs),
	}
	// An edit of a .gitignore changes which files count, so a file that
	// changed is a reason to list them again as well.
	if ch.Files || !last.settled || now.dirs.differ(last.dirs) {
		start := time.Now()
		places, err := w.repo.Places(ctx)
		listing = time.Since(start)
		if err != nil {
			return Change{}, listing, err
		}
		listed, err := w.adopt(ctx, now, places)
		if err != nil {
			return Change{}, listing, err
		}
		ch.Files = ch.Files || listed.files.differ(now.files)
		now = listed
	}
	if first {
		ch = Change{Files: true, Refs: true}
	}
	now.at = at
	w.mu.Lock()
	w.last = now
	close(w.looked)
	w.looked = make(chan struct{})
	w.mu.Unlock()
	return ch, listing, nil
}

func (w *Watcher) lastLook() *look {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last
}

// Looked waits until a check that began at at or later has succeeded, and has
// Next make one now rather than after its rest. Whoever wants to know what was
// written until some moment waits for that first: a file that was made since
// the last check is not known to Written. It waits for ever while no one is in
// Next. The error is for the end of ctx only, and is its cause.
func (w *Watcher) Looked(ctx context.Context, at time.Time) error {
	for {
		w.mu.Lock()
		last, looked := w.last, w.looked
		w.mu.Unlock()
		if last != nil && !last.at.Before(at) {
			return nil
		}
		select {
		case w.hurry <- struct{}{}:
		default:
		}
		select {
		case <-looked:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

// Written tells whether a file or folder that counts was written at from, at
// to, or between them, going by the times the file system has. Only what the
// last check knew of is looked at. A file made since shows in the time of its
// folder, but a write to it does not, so when the last check was before from,
// anything written since that check gives true as well. A file written once
// more after to is seen with that later time only, so ask soon after it. The
// error is ErrNotReady before the first check has succeeded.
//
// It may be called while another goroutine is in Next.
func (w *Watcher) Written(ctx context.Context, from, to time.Time) (bool, error) {
	last := w.lastLook()
	if last == nil {
		return false, ErrNotReady
	}
	return w.written(ctx, last, from, to)
}

// WrittenSince tells whether a file or folder that counts was written at from
// or later, up to now. A file that is written again and again has only the last
// time, so there is no telling of a write before some later moment: whoever
// wants to know that asks at that moment, and a write right after it counts as
// well.
//
// It looks at once at all that the last check knew of, and at what is new in the
// folders that changed since, so that the answer is about hardly more than the
// moment it was asked. Only when it is not clear whether something new is
// ignored, or there is very much of it, it waits for the next check, and for the
// first when there was none. It waits for ever while no one is in Next.
func (w *Watcher) WrittenSince(ctx context.Context, from time.Time) (bool, error) {
	asked, last := time.Now(), w.lastLook()
	if last == nil {
		if err := w.Looked(ctx, time.Time{}); err != nil {
			return false, err
		}
		asked, last = time.Now(), w.lastLook()
	}
	wrote, dirs, sure, err := w.writtenSince(ctx, last, from)
	if err != nil || wrote {
		return wrote, err
	}
	var paths map[string]bool
	if sure {
		paths, sure, err = w.unknownSince(ctx, last, dirs, from)
		if err != nil || sure && len(paths) == 0 {
			return false, err
		}
	}
	if err := w.Looked(ctx, asked); err != nil {
		return false, err
	}
	now := w.lastLook()
	if sure {
		return now.has(paths), nil
	}
	return w.newSince(ctx, now, last, from)
}
