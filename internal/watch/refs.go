package watch

import (
	"context"
	"time"
)

// Refs tells when a few files changed, such as those git writes when a branch
// moves or is pushed. It looks at nothing else, so it costs next to nothing
// however large the repository is. It is for one goroutine.
type Refs struct {
	files func() []string
	stat  statFunc
	last  marks
	known bool
}

// NewRefs makes a Refs for the files that files gives, which is asked for them
// at every look. It does nothing until Next is called.
func NewRefs(files func() []string) *Refs { return &Refs{files: files, stat: statPath} }

// Next waits until one of the files is not as it was when the last call
// returned. The first call returns at once. The error is for the end of ctx
// only, and is its cause.
func (r *Refs) Next(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		var now marks
		for _, p := range r.files() {
			now = append(now, mark{p, stampOf(r.stat, p, true)})
		}
		if !r.known || now.differ(r.last) {
			r.last, r.known = now, true
			return nil
		}
		t := time.NewTimer(interval)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
		}
	}
}
