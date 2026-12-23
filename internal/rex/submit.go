package rex

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/inputbox"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/text"
)

// What keeps enter from being pressed after a paste, beside ErrClosed and
// ErrAtPrompt. The text is in the input of the agent then.
var (
	// ErrInput is wrapped when it cannot be read what is in the input, or for
	// an agent whose input rexiew does not know.
	ErrInput = errors.New("the input of the agent cannot be read")
	// ErrHadText is wrapped when something was in the input before the paste.
	ErrHadText = errors.New("there was text in the input")
	// ErrBusy is wrapped when the agent is not at rest, so that it does not
	// wait for a new message.
	ErrBusy = errors.New("the agent is not at rest")
	// ErrLong is wrapped for a text that went in several parts, which the agent
	// does not show as one.
	ErrLong = errors.New("too long to press enter after it")
	// ErrNotTaken is wrapped when the screen of the agent did not come to show
	// all of the text, and nothing else, in the input.
	ErrNotTaken = errors.New("the text is not seen in the input")
)

// After enter was pressed.
var (
	// ErrNotBegun is wrapped when the agent did not begin, and has the text in
	// its input still.
	ErrNotBegun = errors.New("the agent did not begin")
	// ErrNotKnown is wrapped when it is not known whether the agent began.
	ErrNotKnown = errors.New("the agent may not have begun")
	// ErrPress is wrapped when Rex did not tell that it pressed enter. It may
	// have.
	ErrPress = errors.New("enter may not be pressed")
)

// PasteToSubmit is Paste, which also looks at the input of a right before it.
// Call submit once to have enter pressed.
//
// Enter does harm at the wrong moment: it says yes to a question, and sends
// what the user was writing. So submit presses it only when one look shows all
// of this, and right after that look:
//
//   - the program that got the text still has the terminal
//   - it is at rest, by what it tells
//   - its input has all of the text and nothing else, by its screen
//
// It waits some time for the last one. The input also has to have been empty
// before the paste. The screen and the state are the last of the look. What
// happens from then on until rex has run once more, for enter, is not seen.
//
// submit never presses enter twice. It gives what the agent does then: Working,
// Blocked when it already asks something, or Done when it has taken the text
// and is at rest again. When its ctx ends, enter is not pressed any more.
func (c *Client) PasteToSubmit(ctx context.Context, a Agent, t text.Prose) (submit func(context.Context) (State, error), err error) {
	parts, err := partsOf(t)
	if err != nil {
		return nil, err
	}
	var why error
	look := c.ready
	switch {
	case !inputbox.Known(a.App.String()):
		why = fmt.Errorf("%w: it is not known how %s shows it", ErrInput, a.App)
	case len(parts) != 1:
		why = ErrLong
	default:
		look = func(ctx context.Context, a Agent) (atFront, error) {
			l, err := c.lookAt(ctx, a)
			if err == nil {
				why = mayPaste(a, l)
			}
			return l.atFront, err
		}
	}
	into, err := c.pasteParts(ctx, a, parts, look)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (State, error) {
		if why != nil {
			return "", why
		}
		if err := c.awaitText(ctx, a, into, t.String()); err != nil {
			return "", err
		}
		if err := c.enter(ctx, a); err != nil {
			return "", err
		}
		return c.awaitBegin(ctx, a, t.String())
	}, nil
}

// glance is what is known of an agent at one moment.
type glance struct {
	atFront
	screen string
	failed error // why there is no screen
	fresh  bool  // the screen and the state are of right now
}

// lookAt is ready, and after that the screen and the state once more, both at
// the same time: these change at any moment, and ready can take a while.
func (c *Client) lookAt(ctx context.Context, a Agent) (glance, error) {
	f, err := c.ready(ctx, a)
	if err != nil {
		return glance{}, err
	}
	l := glance{atFront: f}
	var (
		wg    sync.WaitGroup
		r     *record
		began = time.Now()
	)
	wg.Go(func() { l.screen, l.failed = c.screen(ctx, a.Block) })
	wg.Go(func() { r, err = c.status(ctx, a.Block) })
	wg.Wait()
	l.fresh = time.Since(began) <= c.limits.fresh
	app, ok := r.app()
	switch {
	case errors.Is(err, errNoBlock):
		return glance{}, ErrClosed
	case err != nil:
		return glance{}, err
	case !ok || app != a.App || !f.owner.same(r.Owner):
		return glance{}, ErrClosed
	case r.State.known() == Blocked:
		return glance{}, ErrAtPrompt
	}
	l.state = r.State
	return l, nil
}

// mayPaste is why enter is not to be pressed after a paste, from how the agent
// was before it.
func mayPaste(a Agent, l glance) error {
	switch {
	case l.failed != nil:
		return fmt.Errorf("%w: %w", ErrInput, l.failed)
	case !l.atRest():
		return ErrBusy
	case !l.whole:
		return fmt.Errorf("%w: it leaves a part of the terminal to others", ErrInput)
	}
	switch inputbox.Read(a.App.String(), l.screen) {
	case inputbox.Empty:
		return nil
	case inputbox.Text:
		return ErrHadText
	}
	return ErrInput
}

// atRest tells whether an agent waits for a message. One that failed can have
// more to ask, and a state that is not known can be anything.
func (f atFront) atRest() bool { return f.state == Idle || f.state == Done }

// holds tells whether the input has the pasted text and nothing else.
func (l glance) holds(a Agent, pasted string) bool {
	return l.failed == nil && l.whole && inputbox.Holds(a.App.String(), l.screen, pasted)
}

// screen is what a block shows, as inputbox reads it.
func (c *Client) screen(ctx context.Context, block string) (string, error) {
	var reply struct {
		Content string  `json:"content"`
		ID      *uint64 `json:"id"` // there is more
	}
	err := c.blockCallWith(ctx, block, "format", map[string]any{"format": "vt", "extra_cursor": true}, &reply)
	if err == nil && reply.ID != nil {
		err = errors.New("the screen is not whole")
	}
	return reply.Content, err
}

// awaitText waits until enter would send the pasted text and nothing else.
func (c *Client) awaitText(ctx context.Context, a Agent, into *process, pasted string) error {
	until := time.Now().Add(c.limits.take)
	for {
		l, err := c.lookAt(ctx, a)
		switch {
		case ctx.Err() != nil:
			return context.Cause(ctx)
		case err != nil:
			return err
		case !l.is(into):
			return ErrClosed
		case !l.atRest():
			return ErrBusy
		case l.fresh && l.holds(a, pasted):
			return nil
		case time.Now().After(until):
			return ErrNotTaken
		}
		if err := pause(ctx, c.limits.look); err != nil {
			return err
		}
	}
}

// enter presses enter once. A press that has begun is not broken off, as it
// would not be known then whether it was one.
func (c *Client) enter(ctx context.Context, a Agent) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	cmd := c.cmd("send-key", "--block="+a.Block, "enter")
	cmd.What = "rex send-key"
	cmd.Timeout = c.limits.press
	cmd.OwnGroup = true
	if _, err := run.Output(context.WithoutCancel(ctx), cmd); err != nil {
		return fmt.Errorf("%w: %w", ErrPress, err)
	}
	return nil
}

// awaitBegin waits until the agent shows that it got the text. Enter was
// pressed by now, so it says that it was of no use only when that is seen.
func (c *Client) awaitBegin(ctx context.Context, a Agent, pasted string) (State, error) {
	until := time.Now().Add(c.limits.begin)
	for {
		if err := pause(ctx, c.limits.look); err != nil {
			return "", fmt.Errorf("%w: %w", ErrNotKnown, err)
		}
		l, err := c.lookAt(ctx, a)
		switch {
		case ctx.Err() != nil:
			return "", fmt.Errorf("%w: %w", ErrNotKnown, context.Cause(ctx))
		case errors.Is(err, ErrAtPrompt):
			return Blocked, nil
		case errors.Is(err, ErrClosed):
			return "", err
		case err == nil && l.state == Working:
			return Working, nil
		case !time.Now().After(until):
			continue
		case err != nil:
			return "", fmt.Errorf("%w: %w", ErrNotKnown, err)
		case l.atRest() && l.holds(a, pasted):
			return "", ErrNotBegun
		case l.atRest() && l.failed == nil && l.whole && inputbox.Read(a.App.String(), l.screen) == inputbox.Empty:
			// It was done sooner than anyone looked.
			return Done, nil
		}
		return "", ErrNotKnown
	}
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}
