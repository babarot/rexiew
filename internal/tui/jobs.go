package tui

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"runtime/debug"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/logging"
)

// jobs are the calls that run beside the screen. Bubble Tea does not wait for
// the commands it started, so they are counted here: a git left running would
// outlive the program.
type jobs struct {
	log *slog.Logger
	ctx context.Context
	end context.CancelFunc

	mu      sync.Mutex
	stopped bool
	running sync.WaitGroup
}

func newJobs(ctx context.Context, log *slog.Logger) *jobs {
	ctx, end := context.WithCancel(ctx)
	return &jobs{log: log, ctx: ctx, end: end}
}

// run makes a command of f. It gives no message when the program has ended.
func (j *jobs) run(f func() tea.Msg) tea.Cmd {
	return func() tea.Msg {
		j.mu.Lock()
		if j.stopped {
			j.mu.Unlock()
			return nil
		}
		j.running.Add(1)
		j.mu.Unlock()
		defer j.running.Done()
		defer logPanic(j.log)
		return f()
	}
}

// logPanic is deferred where the program can panic. Bubble Tea prints what
// happened to the terminal, which is gone when its pane closes with the
// program.
func logPanic(log *slog.Logger) {
	r := recover()
	if r == nil {
		return
	}
	// Only what Go itself says is known to hold no text of a file.
	what := fmt.Sprintf("%T", r)
	if err, ok := r.(runtime.Error); ok {
		what = err.Error()
	}
	log.Error("panic", logging.KeyWhat, what, logging.KeyStack, string(debug.Stack()))
	panic(r)
}

// cancel ends the calls, and has no more begin. They can take a while to
// return.
func (j *jobs) cancel() {
	j.mu.Lock()
	j.stopped = true
	j.mu.Unlock()
	j.end()
}

// stop is cancel, and waits for the calls to return.
func (j *jobs) stop() {
	j.cancel()
	j.running.Wait()
}
