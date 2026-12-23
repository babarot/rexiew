package rex

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/text"
)

var (
	// ErrClosed is wrapped when the agent is not there any more: its pane is
	// closed, or something else runs in it.
	ErrClosed = errors.New("the agent is closed")
	// ErrAtPrompt is wrapped when the agent waits for an answer, which the
	// text would be taken for.
	ErrAtPrompt = errors.New("the agent is at a prompt")
	// ErrTakesNoPaste is wrapped when the program in the pane does not tell a
	// paste from typing at the moment, as when the agent has given the
	// terminal to something that asks for a password. A newline in the text
	// would then press enter.
	ErrTakesNoPaste = errors.New("the agent takes no paste now")
	// ErrTooLarge is wrapped when the text is over MaxPaste.
	ErrTooLarge = errors.New("too large to paste")
)

const (
	// MaxPaste is the most that Paste takes, in bytes.
	MaxPaste = 256 << 10
	// maxPart is the most that goes in one message to Rex, in bytes of JSON.
	// Rex takes 64 KB, with all that is around the text.
	maxPart = 48 << 10
)

// PasteError is a Paste that failed on its way.
type PasteError struct {
	// Arrived of Parts are in the input of the agent for certain. Unless Err
	// wraps ErrClosed, ErrAtPrompt or ErrTakesNoPaste, the part after them may
	// be there too, when Rex pasted it and only its answer was lost.
	Arrived, Parts int
	Err            error
}

func (e *PasteError) Error() string {
	return fmt.Sprintf("%d of %d parts pasted: %v", e.Arrived, e.Parts, e.Err)
}

// Unwrap gives errors.Is and errors.As the error behind e.
func (e *PasteError) Unwrap() error { return e.Err }

// Paste puts t into the input of a, and never presses enter. A long text goes
// in several parts.
//
// It looks at the agent again right before each part, and goes on only when it
// is there, not at a prompt, and tells a paste from typing. An error before the
// first part is of that look, and one from then on is a *PasteError. No error
// has any of the text in it.
func (c *Client) Paste(ctx context.Context, a Agent, t text.Prose) error {
	parts, err := partsOf(t)
	if err != nil {
		return err
	}
	_, err = c.pasteParts(ctx, a, parts, c.ready)
	return err
}

// pasteParts pastes the parts, each after a look, and gives the process that
// has them.
func (c *Client) pasteParts(ctx context.Context, a Agent, parts []string, look func(context.Context, Agent) (atFront, error)) (*process, error) {
	var into *process
	for i, part := range parts {
		f, err := look(ctx, a)
		if err == nil && i > 0 && !f.is(into) {
			err = ErrClosed // something else than what has the first parts
		}
		if err != nil && i == 0 {
			return nil, err
		}
		if err == nil {
			into = f.process
			err = c.paste(ctx, a.Block, part)
		}
		if err != nil {
			return nil, &PasteError{Arrived: i, Parts: len(parts), Err: err}
		}
	}
	return into, nil
}

// atFront is an agent that is there and takes a text: the process that has its
// terminal, and what it says it does.
type atFront struct {
	*process
	owner *process // who told of the state; nil when Rex does not know
	state State
	// whole tells that it has all of the terminal, and leaves no rows behind.
	whole bool
}

// ready is a as it is now, and fails unless it is there and takes a text.
func (c *Client) ready(ctx context.Context, a Agent) (atFront, error) {
	var (
		wg   sync.WaitGroup
		v    view
		r    *record
		p    processes
		m    termModes
		errs [4]error
	)
	wg.Go(func() { v, errs[0] = c.view(ctx) })
	wg.Go(func() { r, errs[1] = c.status(ctx, a.Block) })
	wg.Go(func() { p, errs[2] = c.processes(ctx, a.Block) })
	wg.Go(func() { m, errs[3] = c.modes(ctx, a.Block) })
	wg.Wait()
	for _, err := range errs {
		if errors.Is(err, errNoBlock) {
			return atFront{}, ErrClosed
		}
	}
	noMode := errors.Is(errs[3], errNoMethod)
	if noMode {
		errs[3] = nil
	}
	if err := cmp.Or(errs[:]...); err != nil {
		return atFront{}, err
	}
	// Rex keeps a pane that was closed for about a minute, to undo that, and
	// its program goes on where no one sees it.
	panes := v.panes(c.self)
	i := slices.IndexFunc(panes, func(p pane) bool { return p.id == a.Block })
	if i < 0 {
		return atFront{}, ErrClosed
	}
	if app, ok := r.app(); !ok || app != a.App {
		return atFront{}, ErrClosed
	}
	var began time.Time
	if panes[i].local && p.shellReports(r) {
		// Last, as the shell can take the place of its program at any time.
		s, err := c.look(ctx, []shell{{pid: p.Foreground.PID}})
		if err != nil {
			return atFront{}, err
		}
		began = s[0].began
	}
	if there, _ := p.runs(r, panes[i].local, began); !there {
		return atFront{}, ErrClosed
	}
	switch {
	case r.State.known() == Blocked:
		return atFront{}, ErrAtPrompt
	case noMode:
		return atFront{}, fmt.Errorf("%w: this Rex does not tell whether it does", ErrTakesNoPaste)
	case !m.takesPaste():
		return atFront{}, ErrTakesNoPaste
	}
	return atFront{p.Foreground, r.Owner, r.State, m.Screen == "alternate"}, nil
}

func (c *Client) paste(ctx context.Context, block, part string) error {
	type payload struct {
		Text string `json:"text"`
	}
	type event struct {
		Type    string  `json:"type"`
		Payload payload `json:"payload"`
	}
	err := c.call(ctx, "block.event", struct {
		Block string `json:"block_id"`
		Event event  `json:"event"`
	}{block, event{"paste", payload{part}}}, nil)
	return withoutText(ctx, err)
}

// withoutText is err of a paste without what rex wrote, which could quote the
// text.
func withoutText(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errNoBlock) {
		return ErrClosed
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if code, ok := run.ExitCode(err); ok {
		return fmt.Errorf("rex failed with exit status %d", code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("rex did not answer: %w", context.DeadlineExceeded)
	}
	return errors.New("rex failed")
}

// partsOf is t in parts that can be pasted.
func partsOf(t text.Prose) ([]string, error) {
	s := t.String()
	if len(s) > MaxPaste {
		return nil, fmt.Errorf("%w: %d KB is over %d KB", ErrTooLarge, (len(s)+1023)>>10, MaxPaste>>10)
	}
	return split(s, maxPart), nil
}

// split cuts s into parts of at most limit bytes of JSON each. A part ends
// after a newline when there is one in its second half, and never within a
// character.
func split(s string, limit int) []string {
	var parts []string
	for s != "" {
		end := fits(s, limit)
		if end < len(s) {
			if nl := strings.LastIndexByte(s[:end], '\n') + 1; nl > end/2 {
				end = nl
			}
		}
		parts = append(parts, s[:end])
		s = s[end:]
	}
	return parts
}

// fits is how much of s, in bytes, is at most limit bytes of JSON, and at
// least one character.
func fits(s string, limit int) int {
	size := 0
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		size += encoded(r, n)
		if size > limit && i > 0 {
			return i
		}
		i += n
	}
	return len(s)
}

// encoded is how many bytes r, decoded from n bytes, is at most in JSON.
func encoded(r rune, n int) int {
	switch {
	case r == '"' || r == '\\' || r == '\n' || r == '\r' || r == '\t':
		return 2
	case r < ' ' || r == '<' || r == '>' || r == '&' || r == '\u2028' || r == '\u2029' || r == utf8.RuneError && n == 1:
		return 6 // as \u003c; Rex writes them so, whatever it was given
	}
	return n
}

// Focus moves the keyboard to the pane of a.
func (c *Client) Focus(ctx context.Context, a Agent) error {
	err := c.call(ctx, "session.focus_block", struct {
		Block string `json:"block_id"`
	}{a.Block}, nil)
	if errors.Is(err, errNoBlock) {
		return ErrClosed
	}
	return err
}
