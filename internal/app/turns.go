package app

import (
	"context"
	"log/slog"
	"sync"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/lastturn"
	"github.com/babarot/rexiew/internal/rex"
	"github.com/babarot/rexiew/internal/tui"
	"github.com/babarot/rexiew/internal/turn"
)

// feed gives what one Watcher tells to both who want it: the screen gets the
// agents as they are when it asks, and the turns get every step on the way there
// at once, since a turn can begin and end while the screen is busy.
type feed struct {
	turns *lastturn.Follower
	stop  context.CancelFunc
	jobs  sync.WaitGroup

	mu   sync.Mutex
	last *tui.AgentsUpdate // nil when the screen has it
	news chan struct{}     // holds one when last was set
}

// newFeed starts to follow the turns in repo. Close it before repo.
func newFeed(ctx context.Context, w *rex.Watcher, repo *git.Repo, log *slog.Logger) *feed {
	ctx, stop := context.WithCancel(ctx)
	f := &feed{turns: lastturn.New(repo, log), stop: stop, news: make(chan struct{}, 1)}
	f.jobs.Go(func() { f.turns.Run(ctx) })
	f.jobs.Go(func() {
		for {
			u, err := w.Next(ctx)
			if err != nil {
				return
			}
			f.turns.Tell(lastturn.Agents{At: u.At, Agents: toTurn(u.Agents), Err: u.Err})
			f.tell(tui.AgentsUpdate{Agents: toSend(u.Agents), Err: u.Err})
		}
	})
	return f
}

// Close ends it, and waits for what it runs.
func (f *feed) Close() {
	f.stop()
	f.jobs.Wait()
}

func (f *feed) tell(u tui.AgentsUpdate) {
	f.mu.Lock()
	f.last = &u
	f.mu.Unlock()
	select {
	case f.news <- struct{}{}:
	default:
	}
}

// next waits for agents that it did not give yet.
func (f *feed) next(ctx context.Context) (tui.AgentsUpdate, error) {
	for {
		select {
		case <-f.news:
		case <-ctx.Done():
			return tui.AgentsUpdate{}, context.Cause(ctx)
		}
		f.mu.Lock()
		u := f.last
		f.last = nil
		f.mu.Unlock()
		if u != nil {
			return *u, nil
		}
	}
}

func toTurn(agents []rex.Agent) []turn.Agent {
	out := make([]turn.Agent, len(agents))
	for i, a := range agents {
		out[i] = turn.Agent{State: turn.State(a.State), Folder: a.Dir, Root: a.Root, RootKnown: a.RootKnown}
	}
	return out
}
