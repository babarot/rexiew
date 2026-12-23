// Package rex talks to the Rex terminal by running its rex command. It lists
// the coding agents in the session of this pane, tells when that list changes,
// and pastes a text into the input of one. What Rex does not tell of the
// programs in a pane it asks ps.
//
// Rex and the programs in it are not trusted: what they call themselves is
// made fit to draw here, a field that is missing or wrong is only something
// not known, and an answer has a limit.
package rex

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

var (
	// ErrNotInRex is the error of New outside Rex.
	ErrNotInRex = errors.New("not in Rex")
	// ErrNoProgram is the error of New when there is no rex command to run.
	ErrNoProgram = errors.New("the rex command is not installed")
)

// RootFunc finds the top folder of the working tree that dir is in, as a real
// path. It is empty when dir is in none, and an error means that it is not
// known.
type RootFunc func(ctx context.Context, dir string) (string, error)

// Client runs rex for the session that this pane is in. Its methods may be
// called at the same time.
type Client struct {
	bin     string // the full path of rex
	self    string // the block rexiew runs in; empty when Rex did not tell
	session string // what names the session to rex
	env     xdg.Env
	log     *slog.Logger
	root    RootFunc
	limits  limits
}

// limits are how long and how often, which tests make shorter.
type limits struct {
	call    time.Duration // one run of rex, or of root
	restart time.Duration // from the end of rex events to its next start
	spacing time.Duration // between two asks for one thing that keeps changing
	roots   time.Duration // between two looks for the working tree of a folder
	shells  time.Duration // between two looks for what the shells run
	// After an ask that failed the wait for the same thing starts at minRetry
	// and doubles up to maxRetry.
	minRetry, maxRetry time.Duration

	// For the enter after a paste: how long the agent may take to have the text
	// in its input and to begin with it, and the time between two looks. The
	// screen and the state are of no use for enter when they took longer than
	// fresh, and enter may take as long as press.
	take, begin, look, fresh, press time.Duration
}

var defaultLimits = limits{
	call:     10 * time.Second,
	restart:  2 * time.Second,
	spacing:  time.Second,
	roots:    time.Minute,      // a run of git for each folder with an agent
	shells:   10 * time.Second, // no event tells that the program ended
	minRetry: 2 * time.Second,
	maxRetry: time.Minute,
	take:     3 * time.Second,
	begin:    5 * time.Second,
	look:     100 * time.Millisecond,
	fresh:    300 * time.Millisecond,
	press:    2 * time.Second,
}

// New makes a Client from the environment that Rex gives to the programs in
// it. It runs nothing.
func New(env []string, log *slog.Logger, root RootFunc) (*Client, error) {
	e := xdg.Env(env)
	self := e.Get("REX_BLOCK")
	// The block comes first, as it does for rex itself: rex takes one for the
	// session it is in, also after its tab moved to another session.
	session := cmp.Or(self, e.Get("REX_SESSION"))
	if session == "" {
		return nil, ErrNotInRex
	}
	bin, ok := program(e)
	if !ok {
		return nil, ErrNoProgram
	}
	return &Client{bin: bin, self: self, session: session, env: e, log: log, root: root, limits: defaultLimits}, nil
}

// program is the full path of rex: the one of the Rex this pane is in, else
// the one in PATH, else on macOS the one inside the app that is the server.
func program(env xdg.Env) (string, bool) {
	names := []string{"rex"}
	if dir := env.Get("REX_BIN_DIR"); dir != "" {
		names = []string{filepath.Join(dir, "rex"), "rex"}
	}
	if home := env.Get("HOME"); home != "" {
		// There is no such folder on another system.
		names = append(names, filepath.Join(home, "Library", "Application Support", "com.superlogical.rex",
			"RexServer", "Versions", "Current", "Rex Server.app", "Contents", "MacOS", "rex"))
	}
	for _, name := range names {
		if path, err := run.LookPath(env, name); err == nil {
			return path, true
		}
	}
	return "", false
}

// maxReply is the most that is read of one answer, in bytes.
const maxReply = 4 << 20

var (
	// errNoBlock is wrapped by the error of a call about a block that is not
	// there.
	errNoBlock = errors.New("no such block")
	// errNoMethod is wrapped by the error of a call that this Rex, or a block
	// of this kind, does not have.
	errNoMethod = errors.New("no such method")
)

// notFound tells what is not there. The exit code is the same for all of it,
// so that a Rex without a method would seem to have closed the block; only the
// code that rex writes in its error tells them apart.
func notFound(err error) error {
	const exit = 3
	if code, ok := run.ExitCode(err); !ok || code != exit {
		return nil
	}
	stderr := run.Stderr(err)
	switch {
	case strings.Contains(stderr, "code=method_not_found)"):
		return errNoMethod
	case strings.Contains(stderr, "code=not_found)"):
		return errNoBlock
	}
	return nil // such as the session
}

// call calls a method of Rex's API and reads its answer into reply, unless
// that is nil. The arguments go through stdin, since every process of the user
// can read those of a command line.
func (c *Client) call(ctx context.Context, method string, args, reply any) error {
	body, err := json.Marshal(args)
	if err != nil {
		return err
	}
	cmd := c.cmd("api", "call", method, "-")
	cmd.Stdin = bytes.NewReader(body)
	cmd.What = "rex " + method
	cmd.Timeout = c.limits.call
	cmd.OwnGroup = true // half of a paste is worse than none
	var out []byte
	err = run.Stream(ctx, cmd, func(stdout io.Reader) (err error) {
		if out, err = io.ReadAll(io.LimitReader(stdout, maxReply+1)); err == nil && len(out) > maxReply {
			err = fmt.Errorf("the answer is over %d MB", maxReply>>20)
		}
		return err
	})
	if what := notFound(err); what != nil {
		return fmt.Errorf("%w: %w", what, err)
	}
	if err != nil || reply == nil {
		return err
	}
	if err := json.Unmarshal(out, reply); err != nil {
		return fmt.Errorf("rex %s: %w", method, err)
	}
	return nil
}

// cmd is rex with args in the session of this pane.
func (c *Client) cmd(args ...string) run.Cmd {
	// Without the first flag rex starts a server when it finds none.
	args = append(args, "--autostart=false", "--session="+c.session)
	return run.Cmd{Name: c.bin, Args: args, Env: c.env}
}

// blockCall calls a method that the block itself has.
func (c *Client) blockCall(ctx context.Context, block, method string, reply any) error {
	return c.blockCallWith(ctx, block, method, nil, reply)
}

func (c *Client) blockCallWith(ctx context.Context, block, method string, args map[string]any, reply any) error {
	return c.call(ctx, "block.method", struct {
		Block  string         `json:"block_id"`
		Method string         `json:"method"`
		Args   map[string]any `json:"args,omitempty"`
	}{block, method, args}, reply)
}

// view asks which blocks the session has and in which tabs.
func (c *Client) view(ctx context.Context) (view, error) {
	var v view
	if err := c.call(ctx, "session.view", struct{}{}, &v); err != nil {
		return view{}, err
	}
	if v.Session == "" {
		// Not the answer it should be, which must not pass for a session with
		// nothing in it.
		return view{}, errors.New("rex session.view: the answer names no session")
	}
	return v, nil
}

// status asks for the status of the program in a block itself, and gives nil
// when it has none.
func (c *Client) status(ctx context.Context, block string) (*record, error) {
	var reply struct {
		Records []record `json:"records"`
	}
	if err := c.blockCall(ctx, block, "program_status", &reply); err != nil {
		return nil, err
	}
	for _, r := range reply.Records {
		if r.ID == "" { // the others are of its subagents
			return &r, nil
		}
	}
	return nil, nil
}

func (c *Client) processes(ctx context.Context, block string) (processes, error) {
	var p processes
	err := c.blockCall(ctx, block, "process", &p)
	return p, err
}

// termModes are how the terminal of a block is set by the program in it.
type termModes struct {
	Screen string `json:"screen"` // "alternate" for a program that takes all of it
	Modes  []struct {
		Number int  `json:"number"`
		ANSI   bool `json:"ansi"` // of another kind, numbered apart
		Set    bool `json:"set"`
	} `json:"modes"`
}

func (c *Client) modes(ctx context.Context, block string) (termModes, error) {
	var m termModes
	err := c.blockCall(ctx, block, "modes", &m)
	return m, err
}

// takesPaste tells whether the program has told the terminal that it tells a
// paste from typing. Without that the terminal types the text, and each
// newline in it is a press of enter.
func (t termModes) takesPaste() bool {
	const bracketedPaste = 2004
	for _, m := range t.Modes {
		if m.Number == bracketedPaste && !m.ANSI && m.Set {
			return true
		}
	}
	return false
}
