package rex

import (
	"bufio"
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/run"
)

// Update is what Watcher.Next has to tell.
type Update struct {
	// Agents are the agents of the session in the order of the screen.
	Agents []Agent
	// At is when Rex told the first of what is different from the Update before.
	// To find out more about an agent can take a while after that.
	At time.Time
	// Err is why Agents may be out of date or lack some, until an Update
	// comes without it. The Watcher goes on by itself.
	Err error
}

// Watcher tells when the agents of the session change. It has rex events
// running all the time, and starts it again when it stops.
type Watcher struct {
	c    *Client
	m    *model
	life context.Context
	end  context.CancelCauseFunc
	done chan struct{} // closed when rex events has ended for good
	wake chan struct{} // holds one when m changed

	slots chan struct{} // holds one for each job that runs

	turn  chan struct{}  // holds one while a Next runs, which guards these:
	jobs  sync.WaitGroup // Close waits for those that were begun
	last  Update
	given bool      // last was given
	heard time.Time // when Rex told the first thing that last does not have
}

var errClosed = errors.New("the watcher is closed")

// Watch starts a Watcher. Close it when done with it, also after ctx, whose
// end stops it as well.
func (c *Client) Watch(ctx context.Context) *Watcher {
	w := &Watcher{
		c: c, m: newModel(c.self, c.limits),
		done:  make(chan struct{}),
		wake:  make(chan struct{}, 1),
		slots: make(chan struct{}, parallel),
		turn:  make(chan struct{}, 1),
	}
	w.life, w.end = context.WithCancelCause(ctx)
	go w.listen()
	return w
}

// Close stops the Watcher and waits until every rex it runs has ended, so that
// none is left behind. A Next that waits returns.
func (w *Watcher) Close() {
	w.end(errClosed)
	<-w.done
	w.turn <- struct{}{} // no Next begins a job from here on
	defer func() { <-w.turn }()
	w.jobs.Wait()
}

// Next waits until the agents are not as the last Update told, and returns
// them. The first call returns as soon as they are known. A failure is told of
// once, with the agents known before it, and so is its end.
//
// What happens while no one waits is not lost: the next call finds how it is
// by then. States that came and went in between are not told of.
//
// The error is for the end of ctx or of the Watcher only, and is its cause. A
// second call at the same time waits for the first to return.
func (w *Watcher) Next(ctx context.Context) (Update, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer context.AfterFunc(w.life, func() { cancel(context.Cause(w.life)) })()
	select {
	case w.turn <- struct{}{}:
		defer func() { <-w.turn }()
	case <-ctx.Done():
		return Update{}, context.Cause(ctx)
	}
	for ctx.Err() == nil {
		next, hold := w.begin()
		// Before the look, so that an event right after it is told of too early
		// and never too late.
		if at := w.m.takeHeard(); w.heard.IsZero() {
			w.heard = at
		}
		u, ok := w.look()
		if ok && !hold {
			if u.At = w.heard; u.At.IsZero() { // nothing told of it: it was found out
				u.At = time.Now()
			}
			w.heard = time.Time{}
		}
		if ok && !hold && (!w.given || !u.same(w.last)) {
			if u.Err != nil && message(u.Err) != message(w.last.Err) {
				w.c.log.Warn("cannot follow the agents", logging.KeyError, u.Err, logging.KeyStderr, run.Stderr(u.Err))
			}
			w.given, w.last = true, u
			return u, nil
		}
		w.wait(ctx, next)
	}
	return Update{}, context.Cause(ctx)
}

func (u Update) same(v Update) bool {
	return slices.Equal(u.Agents, v.Agents) && message(u.Err) == message(v.Err)
}

func message(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// begin starts the jobs that are due. They run beside Next, which goes on with
// what is known: a pane that does not answer must not keep the others from
// being told of. next and hold are as of model.work.
func (w *Watcher) begin() (next time.Time, hold bool) {
	if conn, down := w.m.connection(); conn == 0 || down != nil {
		return time.Time{}, false
	}
	jobs, next, hold := w.m.work()
	for _, j := range jobs {
		w.jobs.Go(func() {
			w.slots <- struct{}{}
			defer func() { <-w.slots }()
			w.c.do(w.life, w.m, j)
			w.changed()
		})
	}
	return next, hold
}

// look is how it is now. ok is false when nothing is known yet.
func (w *Watcher) look() (u Update, ok bool) {
	_, down := w.m.connection()
	agents, viewed, err := w.m.list()
	if !viewed {
		agents = w.last.Agents
	}
	if down != nil {
		err = down
	}
	return Update{Agents: agents, Err: err}, viewed || err != nil
}

// wait waits until something changed, and no longer than until next unless
// that is zero.
func (w *Watcher) wait(ctx context.Context, next time.Time) {
	var due <-chan time.Time
	if !next.IsZero() {
		t := time.NewTimer(time.Until(next))
		defer t.Stop()
		due = t.C
	}
	select {
	case <-w.wake:
	case <-due:
	case <-ctx.Done():
	}
}

func (w *Watcher) changed() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// listen runs rex events until the end of the Watcher.
func (w *Watcher) listen() {
	defer close(w.done)
	for {
		err := w.events(w.life)
		if w.life.Err() != nil {
			return
		}
		w.m.disconnect(err)
		w.changed()
		select {
		case <-time.After(w.c.limits.restart):
		case <-w.life.Done():
			return
		}
	}
}

var (
	errStopped = errors.New("rex events: stopped")
	errSilent  = errors.New("rex events: no answer")
)

// unlimited is the time limit of rex events, which is to run as long as
// rexiew does.
const unlimited = 100 * 365 * 24 * time.Hour

// events runs rex events once. It never returns nil.
func (w *Watcher) events(ctx context.Context) error {
	ctx, drop := context.WithCancelCause(ctx)
	defer drop(nil)
	silent := time.AfterFunc(w.c.limits.call, func() { drop(errSilent) })
	defer silent.Stop()
	cmd := w.c.cmd("events", "--json")
	cmd.What = "rex events"
	cmd.Timeout = unlimited
	connected := false
	err := run.Stream(ctx, cmd, func(stdout io.Reader) error {
		return lines(stdout, func(line []byte) {
			// Rex tells of the client that rex events is as soon as it is
			// connected. Before that, a change could be missed between a list
			// and the first event.
			first := !connected
			if first {
				connected = true
				silent.Stop()
				w.m.connect(drop)
			}
			if w.m.apply(line) || first {
				w.changed()
			}
		})
	})
	if cause := context.Cause(ctx); errors.Is(cause, errMoved) || errors.Is(cause, errSilent) {
		return cause
	}
	if err == nil {
		return errStopped
	}
	return err
}

// maxLine is the longest event that is read, in bytes. A longer one is
// skipped: a status is limited by Rex to much less.
const maxLine = 1 << 20

// lines calls do for each line of r. The bytes are good only during the call.
func lines(r io.Reader, do func(line []byte)) error {
	b := bufio.NewReaderSize(r, maxLine)
	skip := false
	for {
		line, err := b.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			skip = true
			continue
		}
		if !skip && len(line) > 0 {
			do(line)
		}
		skip = false
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
