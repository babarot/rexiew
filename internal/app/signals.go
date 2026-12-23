package app

import (
	"context"
	"math"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
)

// lease tells whether an editor has the terminal.
type lease struct{ ends atomic.Int64 } // as time.Time.UnixNano

// late is how long after an editor a signal can arrive that was sent while it
// had the terminal. ctrl+c ends both at one moment, and the end of the editor
// can be known first.
const late = 500 * time.Millisecond

func (l *lease) begin() { l.ends.Store(math.MaxInt64) }

func (l *lease) end() { l.ends.Store(time.Now().Add(late).UnixNano()) }

func (l *lease) covers(t time.Time) bool { return t.UnixNano() < l.ends.Load() }

// untilSignal is a context that ends with a signal that is to end the program.
// ctrl+c in an editor that has the terminal reaches rexiew as well, and is for
// the editor: while lent covers it an interrupt ends nothing. Call stop at the end.
func untilSignal(lent *lease) (ctx context.Context, stop func()) {
	ctx, end := context.WithCancel(context.Background())
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for {
			select {
			case s := <-signals:
				if s != os.Interrupt || !lent.covers(time.Now()) {
					end()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return ctx, func() {
		signal.Stop(signals)
		end()
	}
}
