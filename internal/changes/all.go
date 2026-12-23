package changes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/watch"
)

// MaxListed is how many files All tells of.
const MaxListed = 200_000

// AllUpdate is what All.Next has to tell.
type AllUpdate struct {
	// Files are the files there are. It is another pointer only when they are
	// others than before. After a failure they are those known before it, and
	// nil when none are.
	Files *git.Listing
	// Err is why the files could not be listed: Files may be out of date until
	// an update comes without it.
	Err error
}

// All tells of all files of the working tree, whether or not they changed. Of a
// folder that git ignores it tells what is in it only when asked for it. It
// has no goroutine: all is done by the one who waits in Next.
type All struct {
	repo  allRepo
	watch func() watcher
	log   *slog.Logger

	turn  chan struct{} // holds one while a Next runs, which guards these:
	w     watcher
	again bool // the next listing needs no change to begin
	due   time.Time
	retry time.Duration
	last  *git.Listing

	mu    sync.Mutex
	asked bool
	wake  context.CancelCauseFunc // ends the wait of Next
}

// allRepo is what an All needs of a *git.Repo.
type allRepo interface {
	Listing(ctx context.Context, most int) (git.Listing, error)
	InFolder(path string) (git.Inside, error)
	KindOf(path string) (k git.Kind, to string, err error)
	ReadFile(path string) (git.Content, git.Skip, error)
}

// NewAll makes an All for r. It does nothing until Next is called, and needs no
// closing.
func NewAll(r *git.Repo, log *slog.Logger) *All {
	return newAll(r, func() watcher { return watch.New(r, log) }, log)
}

func newAll(r allRepo, w func() watcher, log *slog.Logger) *All {
	return &All{repo: r, watch: w, log: log, turn: make(chan struct{}, 1), again: true}
}

// Next waits until a file of the working tree was written, made or removed, and
// tells which files there are then. The first call returns as soon as they are
// listed. It returns also when the files are the same ones, since the content of
// one is another then, and a failure is told each time.
//
// What happens while no one waits is not lost: the next call finds it. The
// error is for the end of ctx only, and is its cause. A second call at the same
// time waits for the first to return.
func (a *All) Next(ctx context.Context) (AllUpdate, error) {
	select {
	case a.turn <- struct{}{}:
		defer func() { <-a.turn }()
	case <-ctx.Done():
		return AllUpdate{}, context.Cause(ctx)
	}
	if err := a.wait(ctx); err != nil {
		return AllUpdate{}, err
	}
	start := time.Now()
	l, err := a.repo.Listing(ctx, MaxListed)
	if ctx.Err() != nil {
		a.again = true
		return AllUpdate{}, context.Cause(ctx)
	}
	if err != nil {
		a.again = true
		a.retry = min(max(2*a.retry, minRetry), maxRetry)
		a.due = time.Now().Add(a.retry)
		a.log.Warn("cannot list the files", logging.KeyError, err, logging.KeyStderr, run.Stderr(err))
		return AllUpdate{a.last, err}, nil
	}
	a.retry, a.due = 0, start.Add(min(restFactor*time.Since(start), maxRest))
	if a.last == nil || a.last.Left != l.Left || !slices.Equal(a.last.Paths, l.Paths) || !slices.Equal(a.last.Ignored, l.Ignored) {
		a.last = &l
	}
	return AllUpdate{Files: a.last}, nil
}

// Refresh has Next answer once more, now and even when nothing seems to have
// changed. It returns at once and may be called at any time.
func (a *All) Refresh() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked = true
	if a.wake != nil {
		a.wake(nil)
	}
}

// wait returns when it is time to list the files.
func (a *All) wait(ctx context.Context) error {
	wctx, wake := context.WithCancelCause(ctx)
	defer wake(nil)
	a.mu.Lock()
	a.wake = wake
	if a.asked {
		wake(nil)
	}
	a.mu.Unlock()
	err := sleepUntil(wctx, a.due)
	if err == nil {
		err = a.change(wctx)
	}
	a.mu.Lock()
	a.wake = nil
	asked := a.asked
	a.asked = false
	a.mu.Unlock()
	if err == nil || ctx.Err() == nil && !asked {
		return err
	}
	if ctx.Err() != nil {
		if asked { // for the next call
			a.Refresh()
		}
		return context.Cause(ctx)
	}
	a.again = true
	return a.change(ctx)
}

// change waits for a change since the last listing began. A watcher that knows
// nothing yet has one at once.
func (a *All) change(ctx context.Context) error {
	if a.again {
		a.w = a.watch()
	}
	// A look that failed is a reason to list them too, and is logged there.
	if _, err := a.w.Next(ctx); err != nil {
		return err
	}
	a.again = false
	return nil
}

// Entry is a file of the working tree as it is now, whatever it was before.
type Entry struct {
	// File has the file as both of its versions, so that nothing in it is
	// changed. Its text is left out as that of any File is.
	File
	Kind git.Kind
	To   string // where a link leads
	Gone bool   // there is nothing at the path any more
}

// InFolder tells what is in an ignored folder. Nothing tells when that changes:
// what git ignores is not watched.
func (a *All) InFolder(ctx context.Context, path string) (git.Inside, error) {
	f, err := a.repo.InFolder(path)
	if ctx.Err() != nil {
		return git.Inside{}, context.Cause(ctx)
	}
	return f, err
}

// Read reads the file at path as it is now. Neither a link nor what is no file
// is followed or read, and that is no error.
func (a *All) Read(ctx context.Context, path string) (Entry, error) {
	e := Entry{File: File{File: git.File{Path: path}}}
	kind, to, err := a.repo.KindOf(path)
	var c git.Content
	if err == nil && kind == git.Regular {
		c, e.Skip, err = a.repo.ReadFile(path)
	}
	switch {
	case ctx.Err() != nil:
		return Entry{}, context.Cause(ctx)
	case errors.Is(err, fs.ErrNotExist):
		e.Gone = true
		return e, nil
	case err != nil:
		return Entry{}, err
	}
	e.Kind, e.To = kind, to
	v := git.Version{Content: c}
	if kind == git.Regular && e.Skip == git.NotSkipped {
		// No ID of git's has this length with this in front, so what is
		// prepared for it is never taken for that of another.
		sum := sha256.Sum256([]byte(c.Text))
		v.ID = "now:" + hex.EncodeToString(sum[:])
	}
	e.Old, e.New = v, v
	return e, nil
}
