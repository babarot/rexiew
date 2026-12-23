package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/rex"
	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui"
)

// rexAgents are the agents of the Rex session, for the screen.
type rexAgents struct {
	client  *rex.Client
	watcher *rex.Watcher
	feed    *feed
}

// openAgents starts to watch the agents, and to follow their turns in repo.
// Outside Rex there are none, and the error tells why; rexiew works all the
// same. Close what it gives, before repo.
func openAgents(ctx context.Context, environ []string, repo *git.Repo, log *slog.Logger) (*rexAgents, error) {
	c, err := rex.New(environ, log, func(ctx context.Context, dir string) (string, error) {
		return git.WorktreeRoot(ctx, environ, dir)
	})
	if err != nil {
		log.Info("no agents to send to", logging.KeyError, err)
		return nil, err
	}
	w := c.Watch(ctx)
	return &rexAgents{c, w, newFeed(ctx, w, repo, log)}, nil
}

func (a *rexAgents) Close() {
	a.feed.Close()
	a.watcher.Close()
}

func (a *rexAgents) Next(ctx context.Context) (tui.AgentsUpdate, error) {
	return a.feed.next(ctx)
}

func (a *rexAgents) List(ctx context.Context) ([]send.Agent, error) {
	agents, err := a.client.Agents(ctx)
	return toSend(agents), err
}

func (a *rexAgents) Paste(ctx context.Context, to send.Agent, t text.Prose) error {
	return pasteError(a.client.Paste(ctx, toRex(to), t))
}

func (a *rexAgents) PasteToSubmit(ctx context.Context, to send.Agent, t text.Prose) (func(context.Context) send.Submitted, error) {
	submit, err := a.client.PasteToSubmit(ctx, toRex(to), t)
	if err != nil {
		return nil, pasteError(err)
	}
	return func(ctx context.Context) send.Submitted {
		state, err := submit(ctx)
		return send.Submitted{State: send.State(state), Err: pasteError(err)}
	}, nil
}

func (a *rexAgents) Focus(ctx context.Context, to send.Agent) error {
	return a.client.Focus(ctx, toRex(to))
}

func toSend(agents []rex.Agent) []send.Agent {
	out := make([]send.Agent, len(agents))
	for i, a := range agents {
		out[i] = send.Agent{
			ID: a.Block, Label: a.Label.String(), App: a.App.String(), Tab: a.Tab.String(), State: send.State(a.State),
			Folder: a.Dir, FolderKnown: a.Dir != "", Root: a.Root, RootKnown: a.RootKnown,
		}
	}
	return out
}

// toRex is an agent as far as it takes to find it again.
func toRex(a send.Agent) rex.Agent {
	return rex.Agent{Block: a.ID, App: text.Clean(a.App).Line()}
}

// pasteError is an error of a paste in the terms of the screen.
func pasteError(err error) error {
	if p, ok := errors.AsType[*rex.PasteError](err); ok {
		return &tui.PartlyError{Arrived: p.Arrived, Parts: p.Parts, Err: pasteError(p.Err)}
	}
	for _, e := range []struct{ rex, screen error }{
		{rex.ErrClosed, tui.ErrAgentGone},
		{rex.ErrAtPrompt, tui.ErrAtPrompt},
		{rex.ErrTakesNoPaste, tui.ErrTakesNoPaste},
		{rex.ErrTooLarge, send.ErrTooLarge},
		{rex.ErrInput, tui.ErrInput},
		{rex.ErrHadText, tui.ErrHadText},
		{rex.ErrBusy, tui.ErrBusy},
		{rex.ErrLong, tui.ErrLong},
		{rex.ErrNotTaken, tui.ErrNotTaken},
		{rex.ErrNotBegun, tui.ErrNotBegun},
		{rex.ErrNotKnown, tui.ErrNotKnown},
		{rex.ErrPress, tui.ErrPress},
	} {
		if errors.Is(err, e.rex) {
			return fmt.Errorf("%w: %w", e.screen, err)
		}
	}
	return err
}
