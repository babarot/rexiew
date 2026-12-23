package rex

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/logging"
)

// parallel is how many programs run at once: a session can have many panes.
const parallel = 8

// Agents lists the agents of the session, in the order of the screen. It asks
// Rex for all of it, so use it right before choosing one to send to, and a
// Watcher for what is on the screen.
//
// With an error the list holds the agents that could be found: there may be
// others, so one of it is not to be chosen for being the only one.
func (c *Client) Agents(ctx context.Context) ([]Agent, error) {
	limits := c.limits
	limits.minRetry, limits.maxRetry = time.Hour, time.Hour // all is asked for once
	limits.roots, limits.shells = time.Hour, time.Hour
	m := newModel(c.self, limits)
	for {
		// The view, then the panes that are in it, then their folders.
		jobs, _, _ := m.work()
		if len(jobs) == 0 {
			break
		}
		var wg sync.WaitGroup
		slots := make(chan struct{}, parallel)
		for _, j := range jobs {
			slots <- struct{}{}
			wg.Go(func() {
				defer func() { <-slots }()
				c.do(ctx, m, j)
			})
		}
		wg.Wait()
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
	}
	agents, _, err := m.list()
	return agents, err
}

// do does a job of m.
func (c *Client) do(ctx context.Context, m *model, j job) {
	switch {
	case j.shells != nil:
		at := m.now()
		shells, err := c.look(ctx, j.shells)
		m.setShells(j, at, shells, err)
	case j.block != "":
		m.asked(j.conn, j.block, c.ask(ctx, m, j))
	case j.dir != "":
		one, cancel := context.WithTimeout(ctx, c.limits.call)
		defer cancel()
		path, err := c.root(one, j.dir)
		if m.setRoot(j.conn, j.dir, path, err) && ctx.Err() == nil {
			c.log.Warn("cannot find the working tree of an agent", logging.KeyPath, j.dir, logging.KeyError, err)
		}
	default:
		v, err := c.view(ctx)
		m.setView(j.conn, v, err)
	}
}

// ask asks for what m does not know of one block. One that has just closed has
// nothing in it.
func (c *Client) ask(ctx context.Context, m *model, j job) error {
	record, _, at := m.need(j.block)
	if record {
		r, err := c.status(ctx, j.block)
		if err != nil && !errors.Is(err, errNoBlock) {
			return err
		}
		m.setRecord(j.conn, j.block, at, r)
	}
	_, procs, at := m.need(j.block)
	if procs {
		p, err := c.processes(ctx, j.block)
		if err != nil && !errors.Is(err, errNoBlock) {
			return err
		}
		m.setProcs(j.conn, j.block, at, p)
	}
	return nil
}
