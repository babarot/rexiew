// Package lastturn follows the turns of the agents while rexiew runs. It takes
// a snapshot of the working tree when a turn begins, and keeps that of the last
// turn that changed something for the next run, along with until when it knew of
// every turn. What was written after that can be of a turn that no one saw, and
// then the kept one is told to be an earlier one. When a turn begins and ends is
// decided by the turn package, which runs nothing: this one does what it asks
// for.
package lastturn

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/turn"
	"github.com/babarot/rexiew/internal/watch"
)

const (
	// A snapshot that is only to find out whether a turn has changed anything
	// yet waits restFactor times as long as the one before took, at least
	// minRest and at most maxRest: an agent can write all the time.
	restFactor = 20
	minRest    = time.Second
	maxRest    = 30 * time.Second
	// lookTimeout is how long the look at the files after a snapshot can take.
	// When it takes longer, the start of the turn is not known.
	lookTimeout = time.Minute
	// keepEvery is how often it is kept until when nothing was missed, and
	// askEvery how often what is kept is read again while another rexiew may
	// have seen a turn that this one did not.
	keepEvery = time.Minute
	askEvery  = 2 * time.Second
	// before is how long an agent may have been writing when the terminal first
	// tells that it works.
	before = time.Second
	// held is how long the terminal's watcher may hold back what it was told,
	// while it finds out where an agent works.
	held = 10 * time.Second
	// firstLook is how long to wait for whether anything was written since the
	// turn that was kept, before that turn is told of without knowing it.
	firstLook = 3 * time.Second
	// saveTimeout is for keeping the snapshot. The end of rexiew waits for it.
	saveTimeout = 5 * time.Second
)

// Agents is what the terminal told of the agents.
type Agents struct {
	// At is when the terminal told it, which can be before it is passed on.
	At     time.Time
	Agents []turn.Agent
	// Err is why the agents cannot be followed, or not all of them.
	Err error
}

// Here is whether an agent works in the working tree.
type Here uint8

const (
	NotKnown Here = iota // nothing was told of the agents yet
	Nobody
	Somebody
)

// Update is the last turn as far as it is known.
type Update struct {
	turn.Last
	// Began is when the turn did, and zero when that is not known.
	Began time.Time
	// Earlier tells that a later turn may have changed something while rexiew
	// did not follow the agents, or did not run. What changed since the start of
	// this one has that in it.
	Earlier bool
	Here    Here
	// Err is why the agents cannot be followed for now. A turn that begins
	// meanwhile is missed.
	Err error
}

func (u Update) same(o Update) bool {
	return u.Last == o.Last && u.Began.Equal(o.Began) && u.Earlier == o.Earlier && u.Here == o.Here && message(u.Err) == message(o.Err)
}

func message(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// repo is what a Follower needs of a *git.Repo.
type repo interface {
	Snapshot(ctx context.Context) (git.Tree, error)
	SavedTurn(ctx context.Context) (git.Turn, error)
	SaveTurn(ctx context.Context, t git.Turn) error
}

// watcher is what a Follower needs of a *watch.Watcher.
type watcher interface {
	Next(ctx context.Context) (watch.Change, error)
	WrittenSince(ctx context.Context, from time.Time) (bool, error)
}

// Follower follows the turns in one working tree. Run does the work, and Tell
// and Next can be called from other goroutines.
type Follower struct {
	repo  repo
	watch watcher
	root  string
	log   *slog.Logger

	told chan struct{} // holds one when queue has something

	mu    sync.Mutex
	queue []Agents
	now   *Update       // nil until something is known
	news  chan struct{} // closed when now becomes another one

	given *Update // the last one Next gave, for Next only
}

// New makes a Follower for r. Nothing happens before Run.
func New(r *git.Repo, log *slog.Logger) *Follower {
	return newFollower(r, watch.New(r, log), r.Root(), log)
}

func newFollower(r repo, w watcher, root string, log *slog.Logger) *Follower {
	return &Follower{repo: r, watch: w, root: root, log: log, told: make(chan struct{}, 1), news: make(chan struct{})}
}

// Tell passes on what the terminal told, at once and in that order. It does not
// block. The agents are those of the whole session.
func (f *Follower) Tell(a Agents) {
	f.mu.Lock()
	f.queue = append(f.queue, a)
	f.mu.Unlock()
	select {
	case f.told <- struct{}{}:
	default:
	}
}

// Next waits until the last turn is not as Next last told, and returns it. The
// first call returns as soon as something is known. The error is for the end of
// ctx only, and is its cause. One call at a time.
func (f *Follower) Next(ctx context.Context) (Update, error) {
	for {
		f.mu.Lock()
		now, news := f.now, f.news
		f.mu.Unlock()
		if now != nil && (f.given == nil || !now.same(*f.given)) {
			f.given = now
			return *now, nil
		}
		select {
		case <-news:
		case <-ctx.Done():
			return Update{}, context.Cause(ctx)
		}
	}
}

func (f *Follower) tell(u Update) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.now != nil && u.same(*f.now) {
		return
	}
	f.now = &u
	close(f.news)
	f.news = make(chan struct{})
}

// Run follows the turns until ctx ends. When it returns, nothing it started is
// still running.
func (f *Follower) Run(ctx context.Context) {
	ctx, stop := context.WithCancel(ctx)
	l := &loop{Follower: f, ctx: ctx, done: make(chan func()), tracker: turn.New(f.root)}
	defer l.saveAtEnd()
	defer l.jobs.Wait()
	defer stop()
	saved, err := f.repo.SavedTurn(ctx)
	if err != nil && ctx.Err() == nil {
		f.log.Warn("cannot read how the last turn began", logging.KeyError, err)
	}
	l.tracker.Saved(string(saved.Tree), saved.Began)
	l.sure, l.unsure = saved.Sure, true
	start := time.Now()
	l.keepAt = start.Add(keepEvery)
	if saved.Tree != "" {
		l.waiting, l.waitEnd = true, start.Add(firstLook)
	}
	l.jobs.Go(l.watchFiles)
	for {
		waiting := l.waiting && l.tracker.OfAnother()
		if !waiting || l.waitEnd.IsZero() {
			f.tell(Update{Last: l.tracker.Last(), Began: l.tracker.Began(), Earlier: l.earlier || waiting, Here: l.here, Err: l.err})
		}
		if !l.step() {
			return
		}
	}
}

// loop is the one goroutine that has the Tracker. What takes time runs beside
// it, and comes back as a function for it to call.
type loop struct {
	*Follower
	ctx     context.Context
	tracker *turn.Tracker
	jobs    sync.WaitGroup
	done    chan func()

	here   Here
	err    error
	agents []turn.Agent
	again  time.Time // when to go over agents once more, or zero

	compare int       // the comparison that waits, or 0
	due     time.Time // when it begins
	rest    time.Duration
	halt    context.CancelFunc // ends one that did not wait for the end of the turn

	// What another run kept, or what was the last turn when the agents were lost,
	// still is that when nothing was written since sure, which is until when it is
	// known. unsure is that this is still to be found out, and earlier that
	// something was, or that there is no telling.
	began                time.Time // since when the agents are followed, or zero
	at                   time.Time // when the terminal told the last of them
	sure                 time.Time
	unsure, earlier      bool
	checking, checkAgain bool
	looked               bool      // the files are known
	waiting              bool      // the first look goes on
	waitEnd              time.Time // until when nothing is told because of that, or zero
	askAt                time.Time // when to read again what is kept, or zero
	asking               bool

	keepAt          time.Time
	saving, unsaved bool
}

// step does the next thing there is to do, and tells whether to go on.
func (l *loop) step() bool {
	next := l.keepAt
	sooner := func(at time.Time) {
		if !at.IsZero() && at.Before(next) {
			next = at
		}
	}
	sooner(l.again)
	sooner(l.askAt)
	sooner(l.waitEnd)
	if l.compare != 0 {
		sooner(l.due)
	}
	t := time.NewTimer(time.Until(next))
	defer t.Stop()
	select {
	case <-l.ctx.Done():
		return false
	case <-l.told:
		l.mu.Lock()
		queue := l.queue
		l.queue = nil
		l.mu.Unlock()
		for _, a := range queue {
			l.onAgents(a)
		}
	case take := <-l.done:
		take()
	case <-t.C:
		now := time.Now()
		if !now.Before(l.waitEnd) {
			l.waitEnd = time.Time{}
		}
		if l.compare != 0 && !now.Before(l.due) {
			l.stopComparing()
			ctx, halt := context.WithCancel(l.ctx)
			l.halt = halt
			l.begin(ctx, l.compare)
			l.compare = 0
		}
		if !l.again.IsZero() && !now.Before(l.again) {
			l.onAgents(Agents{At: now, Agents: l.agents})
		}
		if !l.askAt.IsZero() && !now.Before(l.askAt) {
			l.ask()
		}
		if !now.Before(l.keepAt) {
			l.keepAt = now.Add(keepEvery)
			if l.advance(l.followed()) {
				l.save()
			}
		}
	}
	return true
}

func (l *loop) onAgents(a Agents) {
	l.advance(a.At)
	l.at = a.At
	l.err, l.again = a.Err, time.Time{}
	if a.Err != nil {
		// Some may be missing among those that were told. One of these can be at
		// work here, and would seem to begin when it is found.
		l.tracker.Lost()
		l.unsure = !l.earlier
		l.checkAgain = true // the answer of one that runs is from before
		l.began = time.Time{}
		return
	}
	if l.began.IsZero() {
		l.began = time.Now()
	}
	l.agents = a.Agents
	do := l.tracker.Agents(a.At, a.Agents)
	l.again = do.Again
	l.here = Nobody
	if l.tracker.AgentHere() {
		l.here = Somebody
	}
	l.atOnce(do)
}

// atOnce does what the Tracker asks for when a turn has just begun or ended. A
// comparison from before that is of no use any more, and would hold this one up.
func (l *loop) atOnce(do turn.Do) {
	if do.Compare != 0 {
		l.compare = 0
		l.stopComparing()
		l.begin(l.ctx, do.Compare)
	}
	l.act(do)
}

func (l *loop) stopComparing() {
	if l.halt != nil {
		l.halt()
		l.halt = nil
	}
}

// inTime does it while the turn goes on.
func (l *loop) inTime(do turn.Do) {
	if do.Compare != 0 {
		l.compare, l.due = do.Compare, time.Now().Add(max(l.rest, minRest))
	}
	l.act(do)
}

func (l *loop) act(do turn.Do) {
	if do.Snapshot != 0 {
		l.log.Debug("a turn begins", logging.KeyJob, do.Snapshot)
		l.run(func() func() {
			tree, wrote, err := l.start(do.From)
			return func() {
				l.log.Debug("the start of a turn is taken", logging.KeyJob, do.Snapshot, logging.KeyWritten, wrote)
				if err != nil {
					l.log.Warn("cannot tell how the files were when a turn began", logging.KeyError, err, logging.KeyStderr, run.Stderr(err))
				}
				l.atOnce(l.tracker.Taken(do.Snapshot, string(tree), wrote, err))
			}
		})
	}
	if first := (l.unsure || l.earlier) && l.tracker.Seen(); do.Changed || first {
		if first { // it was seen, so there is no question any more
			l.unsure, l.earlier, l.askAt, l.sure = false, false, time.Time{}, time.Time{}
		}
		l.advance(l.followed())
		last := l.tracker.Last()
		l.log.Debug("another last turn", logging.KeyTree, last.Tree, logging.KeyRunning, last.Running)
		l.save()
	}
	l.check()
}

// start takes the snapshot of the start of a turn, and tells whether a file was
// written from from on. An agent that writes right after the snapshot, and not
// while it is taken, counts too: there is no telling the two apart.
func (l *loop) start(from time.Time) (tree git.Tree, wrote bool, err error) {
	tree, err = l.repo.Snapshot(l.ctx)
	if err != nil {
		return "", false, err
	}
	ctx, stop := context.WithTimeoutCause(l.ctx, lookTimeout, errors.New("no look at the files in "+lookTimeout.String()))
	defer stop()
	wrote, err = l.watch.WrittenSince(ctx, from)
	return tree, wrote, err
}

// begin takes a snapshot to compare with the start of the turn.
func (l *loop) begin(ctx context.Context, job int) {
	l.run(func() func() {
		start := time.Now()
		tree, err := l.repo.Snapshot(ctx)
		took := time.Since(start)
		return func() {
			if err == nil {
				l.rest = min(restFactor*took, maxRest)
			} else if ctx.Err() == nil {
				l.log.Warn("cannot tell whether a turn changed anything", logging.KeyError, err, logging.KeyStderr, run.Stderr(err))
			}
			l.inTime(l.tracker.Compared(job, string(tree), err))
		}
	})
}

// run does work beside the loop, and has the loop call what it gives.
func (l *loop) run(work func() func()) {
	l.jobs.Go(func() {
		take := work()
		select {
		case l.done <- take:
		case <-l.ctx.Done():
		}
	})
}

func (l *loop) watchFiles() {
	for {
		ch, err := l.watch.Next(l.ctx)
		if err != nil {
			return
		}
		if !ch.Files {
			continue
		}
		select {
		case l.done <- l.onFiles:
		case <-l.ctx.Done():
			return
		}
	}
}

func (l *loop) onFiles() {
	l.looked = true
	l.inTime(l.tracker.Wrote())
}

// own tells whether the last turn is one that this run saw, or missed.
func (l *loop) own() bool { return l.tracker.Last().Known != turn.None && !l.tracker.OfAnother() }

// check finds out whether anything was written after it was last sure that no
// turn began since the last one. With a turn on that was not seen to begin, the
// answer holds only until the next write.
func (l *loop) check() {
	if !l.unsure || !l.looked {
		return
	}
	if l.tracker.Last().Known != turn.Ready { // there is nothing to doubt
		l.unsure = !l.tracker.Current()
		return
	}
	if l.checking {
		l.checkAgain = true
		return
	}
	l.checking, l.checkAgain = true, false
	from, unseen := l.sure, l.tracker.Unseen()
	l.run(func() func() {
		wrote, err := true, error(nil)
		if !from.IsZero() && !from.After(time.Now()) {
			ctx, stop := context.WithTimeout(l.ctx, lookTimeout)
			defer stop()
			wrote, err = l.watch.WrittenSince(ctx, from)
		}
		return func() {
			l.checking, l.waiting = false, false
			switch {
			case !l.unsure:
			case l.sure != from:
				l.check()
			case wrote || err != nil:
				l.log.Debug("something was written after the last turn that is known", logging.KeyError, err)
				l.unsure, l.earlier = false, true
				l.askAt = time.Now()
			case l.checkAgain:
				l.check()
			default:
				l.unsure = unseen
			}
		}
	})
}

// ask reads again what is kept. Another rexiew that saw the turns since keeps it
// up to date. When it was sure of it at a time when this one followed the agents
// already, neither has missed a turn.
func (l *loop) ask() {
	l.askAt = time.Time{}
	if !l.earlier || l.asking {
		return
	}
	l.asking = true
	l.run(func() func() {
		kept, err := l.repo.SavedTurn(l.ctx)
		return func() {
			l.asking = false
			if !l.earlier {
				return
			}
			if err != nil || l.began.IsZero() || kept.Tree == "" || kept.Sure.Before(l.began) || kept.Sure.After(time.Now()) {
				l.askAt = time.Now().Add(askEvery)
				return
			}
			l.tracker.Saved(string(kept.Tree), kept.Began)
			l.sure, l.earlier = kept.Sure, false
		}
	})
}

// followed is until when all that the agents did is known. What the terminal told
// since can be held back.
func (l *loop) followed() time.Time {
	if from := time.Now().Add(-held); from.After(l.at) {
		return from
	}
	return l.at
}

// advance moves sure on to shortly before now, when no turn that is not known
// can have begun until then. It reports whether it did.
func (l *loop) advance(now time.Time) bool {
	to := now.Add(-before)
	if l.unsure || l.earlier || !l.tracker.Current() || !to.After(l.sure) {
		return false
	}
	l.sure = to
	return true
}

// kept is the last turn as it is to be kept.
func (l *loop) kept() git.Turn {
	return git.Turn{Tree: git.Tree(l.tracker.Last().Tree), Began: l.tracker.Began(), Sure: l.sure}
}

// save keeps the last turn for the next run, one after the other: the latest is
// to be what stays.
func (l *loop) save() {
	l.unsaved = true
	if l.saving {
		return
	}
	l.saving, l.unsaved = true, false
	t, own, doubt := l.kept(), l.own(), l.unsure || l.earlier
	l.run(func() func() {
		l.write(t, own, doubt)
		return func() {
			l.saving = false
			if l.unsaved {
				l.save()
			}
		}
	})
}

// saveAtEnd is save once nothing else runs any more.
func (l *loop) saveAtEnd() {
	if l.advance(l.followed()) || l.own() {
		l.write(l.kept(), l.own(), l.unsure || l.earlier)
	}
}

// write keeps t. The end of ctx does not stop it, since the next run would have
// an older turn then. One that is not of this run is not written over what
// another one keeps by now, and neither is one that may not be the last when the
// other is known to be so for longer.
func (l *loop) write(t git.Turn, own, doubt bool) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(l.ctx), saveTimeout)
	defer stop()
	if !own || doubt {
		now, err := l.repo.SavedTurn(ctx)
		if err != nil || now.Tree != t.Tree && (!own || now.Sure.After(t.Sure)) || !own && t.Tree == "" {
			return
		}
	}
	if err := l.repo.SaveTurn(ctx, t); err != nil {
		l.log.Warn("cannot keep how the last turn began", logging.KeyError, err)
	}
}
