package tui

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/text"
)

// The times on the screens are those of one place.
func init() { time.Local = time.UTC }

var (
	claude = send.Agent{ID: "block:1", Label: "shell", App: "claude", Tab: "cart-total", State: "idle",
		Folder: "/shop/cart", FolderKnown: true, Root: "/shop", RootKnown: true}
	codex = send.Agent{ID: "block:2", Label: "tests", App: "codex", Tab: "flaky", State: "working",
		Folder: "/shop", FolderKnown: true, Root: "/shop", RootKnown: true}
	// elsewhere works in another worktree, and hidden in one that is not known.
	elsewhere = send.Agent{ID: "block:3", Label: "shell", App: "claude", Tab: "docs", State: "idle",
		Folder: "/docs", FolderKnown: true, Root: "/docs", RootKnown: true}
	hidden = send.Agent{ID: "block:4", Label: "shell", App: "claude", Tab: "remote", State: "idle"}
)

func atPrompt(a send.Agent) send.Agent {
	a.State = send.Blocked
	return a
}

type pasted struct{ to, text string }

// session is the agents a test tells of.
type session struct {
	updates chan AgentsUpdate

	mu      sync.Mutex
	agents  []send.Agent
	err     error // of List
	slow    time.Duration
	pasting time.Duration
	fails   error // of Paste
	stuck   error // of Focus
	pastes  []pasted
	focused []string
	atPaste func()
	// What comes of the enter after a paste, how long that takes, and how often
	// it was asked for. With an end of the ctx nothing is pressed.
	submitted  send.Submitted
	submitting time.Duration
	enters     int
}

func newSession(agents ...send.Agent) *session {
	s := &session{updates: make(chan AgentsUpdate, 1000)}
	s.tell(nil, agents...)
	return s
}

// tell changes the agents, and has Next tell of it.
func (s *session) tell(err error, agents ...send.Agent) {
	s.set(func() { s.agents, s.err = agents, err })
	s.updates <- AgentsUpdate{agents, err}
}

func (s *session) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *session) got() []pasted {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.pastes)
}

func (s *session) Next(ctx context.Context) (AgentsUpdate, error) {
	select {
	case u := <-s.updates:
		return u, nil
	case <-ctx.Done():
		return AgentsUpdate{}, context.Cause(ctx)
	}
}

func (s *session) List(ctx context.Context) ([]send.Agent, error) {
	s.mu.Lock()
	wait := s.slow
	s.mu.Unlock()
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.agents), s.err
}

func (s *session) Paste(ctx context.Context, to send.Agent, t text.Prose) error {
	s.mu.Lock()
	wait, err, at := s.pasting, s.fails, s.atPaste
	i := slices.IndexFunc(s.agents, func(a send.Agent) bool { return a.ID == to.ID })
	blocked := i >= 0 && s.agents[i].State == send.Blocked
	s.mu.Unlock()
	switch {
	case i < 0:
		return ErrAgentGone
	case blocked:
		return ErrAtPrompt
	}
	if at != nil {
		at()
	}
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return &PartlyError{0, 2, context.Cause(ctx)}
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pastes = append(s.pastes, pasted{to.ID, t.String()})
	return nil
}

func (s *session) PasteToSubmit(ctx context.Context, to send.Agent, t text.Prose) (func(context.Context) send.Submitted, error) {
	if err := s.Paste(ctx, to, t); err != nil {
		return nil, err
	}
	return func(ctx context.Context) send.Submitted {
		s.mu.Lock()
		wait, did := s.submitting, s.submitted
		s.mu.Unlock()
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return send.Submitted{Err: context.Cause(ctx)}
		}
		s.set(func() { s.enters++ })
		return did
	}, nil
}

func (s *session) Focus(_ context.Context, to send.Agent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stuck == nil {
		s.focused = append(s.focused, to.ID)
	}
	return s.stuck
}

// agents changes the agents while the screen runs.
func (w *world) agents(agents ...send.Agent) {
	w.t.Helper()
	w.rex.tell(nil, agents...)
	w.settle()
}

// elsewhere has another rexiew change the comments.
func (w *world) elsewhere(change func(s *comment.Set)) {
	w.t.Helper()
	ctx := context.Background()
	s := comment.NewSet(time.Now)
	r, err := w.notes.other.Load(ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	s.Take(r)
	change(s)
	c, _ := s.Unsaved()
	if _, err := w.notes.other.Save(ctx, c); err != nil {
		w.t.Fatal(err)
	}
}

// writes makes a comment on the first line with s.
func (w *world) writes(line, says string) {
	w.t.Helper()
	w.toLine(line)
	w.keys("c")
	w.types(says)
	w.keys("enter")
	w.pass(messageTime)
}

// wantSent fails unless these were sent, each by the texts it has to have, and
// nothing else was.
func (w *world) wantSent(to string, sends ...[]string) {
	w.t.Helper()
	got := w.rex.got()
	if len(got) != len(sends) {
		w.t.Fatalf("%d were sent, want %d: %q", len(got), len(sends), got)
	}
	for i, want := range sends {
		if got[i].to != to {
			w.t.Errorf("sent to %s, want %s", got[i].to, to)
		}
		for _, s := range want {
			if !strings.Contains(got[i].text, s) {
				w.t.Errorf("no %q in what was sent:\n%s", s, got[i].text)
			}
		}
	}
}
