package tui

import (
	"context"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/match"
)

// finder searches the files of a tree, a file at a time.
type finder struct {
	tree *tree
	// wait is how long a file takes, and slow how long the list of them does.
	wait, slow time.Duration
	err        error
	fails      error     // once all is found
	left       int       // the files besides those that are listed
	ends       git.Ended // when all was searched

	mu       sync.Mutex
	searched []string // the words of every search
	now      int      // how many run
	most     int      // and how many did at one time
}

// takes changes how long a file and the list of them take.
func (f *finder) takes(wait, slow time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wait, f.slow = wait, slow
}

func (f *finder) paths() []string {
	f.tree.mu.Lock()
	defer f.tree.mu.Unlock()
	var out []string
	for p := range f.tree.files {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func (f *finder) Listing(ctx context.Context, most int) (git.Listing, error) {
	f.mu.Lock()
	slow := f.slow
	f.mu.Unlock()
	select {
	case <-time.After(slow):
	case <-ctx.Done():
		return git.Listing{}, context.Cause(ctx)
	}
	if f.err != nil {
		return git.Listing{}, f.err
	}
	names := f.paths()
	left := max(len(names)-most, 0)
	return git.Listing{Paths: names[:len(names)-left], Left: left + f.left}, nil
}

func (f *finder) Search(ctx context.Context, words string, most int, patience time.Duration, found func([]git.Hit)) (git.Ended, error) {
	f.mu.Lock()
	f.searched = append(f.searched, words)
	f.now++
	f.most = max(f.most, f.now)
	wait := f.wait
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.now--
		f.mu.Unlock()
	}()
	if f.err != nil {
		return 0, f.err
	}
	n := 0
	for _, p := range f.paths() {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return 0, context.Cause(ctx)
		}
		f.tree.mu.Lock()
		s := f.tree.files[p]
		f.tree.mu.Unlock()
		var hits []git.Hit
		for i, l := range strings.Split(s, "\n") {
			if match.Index(l, words) < 0 {
				continue
			}
			if n == most {
				found(hits)
				return git.FoundMost, nil
			}
			hits = append(hits, git.Hit{Path: p, Line: i + 1, Text: l})
			n++
		}
		if len(hits) > 0 {
			found(hits)
		}
	}
	return f.ends, f.fails
}

// edited is a file that was opened in the editor.
type edited struct{ inEditor }

// desktop is the editor of the user. When run is set it needs the terminal.
type desktop struct {
	mu    sync.Mutex
	files []edited
	run   *handed
	err   error
	taken int // how often the terminal was given away
	wait  time.Duration
}

func (d *desktop) Open(_ context.Context, path string, line int) (Handover, error) {
	return d.open(inEditor{path: path, line: line})
}

func (d *desktop) OpenConfig(_ context.Context, line int) (Handover, error) {
	return d.open(inEditor{line: line})
}

func (d *desktop) open(o inEditor) (Handover, error) {
	time.Sleep(d.wait)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.files = append(d.files, edited{o})
	if d.run == nil || d.err != nil {
		return nil, d.err
	}
	return d.run, nil
}

// back is what Bubble Tea tells once the editor has ended.
func (d *desktop) back() tea.Msg {
	d.mu.Lock()
	defer d.mu.Unlock()
	o := d.files[len(d.files)-1]
	if o.path == "" {
		o.from = &settingsPopup{}
	}
	return editedMsg{o.inEditor, d.run.Run()}
}

type handed struct {
	err error
	// runs is what the editor does, or nil.
	runs func()
}

func (h *handed) Run() error {
	if h.runs != nil {
		h.runs()
	}
	return h.err
}
func (h *handed) SetStdin(io.Reader)  {}
func (h *handed) SetStdout(io.Writer) {}
func (h *handed) SetStderr(io.Writer) {}
