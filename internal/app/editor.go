package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/editor"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/rex"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/tui"
	"github.com/babarot/rexiew/internal/xdg"
)

// settle is how long an editor with a window of its own gets to fail before it
// counts as opened.
const settle = 500 * time.Millisecond

// editors open the files of a repository in the editor of the user: beside
// rexiew in Rex, in a window when the editor has one, and else in the terminal
// of rexiew. The settings and the environment say which one, never the
// repository.
type editors struct {
	repo     *git.Repo
	env      xdg.Env
	settings func() config.Settings // as they are now
	rex      *rex.Client            // nil outside of Rex
	// lent covers the time in which an editor has the terminal.
	lent *lease
	// ctx is that of the program: an editor goes on after the call that opened
	// it.
	ctx context.Context
	// config is the path of the config file.
	config string
}

// OpenConfig opens the config file, making it first when there is none. An
// editor without a window has the terminal of rexiew in Rex too: the screen has
// nothing to show beside it, and is to tell of the mistakes once it has ended.
func (e *editors) OpenConfig(ctx context.Context, line int) (tui.Handover, error) {
	c, err := e.command(ctx, e.config, line)
	if err != nil {
		return nil, err
	}
	if err := config.Editable(e.config); err != nil {
		return nil, err
	}
	if _, err := config.Init(e.config); err != nil {
		return nil, fmt.Errorf("config.toml is not written: %w", err)
	}
	cmd := run.Cmd{Name: "/bin/sh", Args: []string{"-c", c.Script}, Dir: filepath.Dir(e.config), Env: append(e.environ(), c.Vars[:]...), What: c.Program}
	if c.Window {
		return nil, run.Start(ctx, cmd, settle)
	}
	return &lentTerminal{run.InTerminal(e.ctx, cmd), e.lent}, nil
}

func (e *editors) Open(ctx context.Context, path string, line int) (tui.Handover, error) {
	file, err := e.repo.Locate(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, tui.ErrFileGone
	case err != nil:
		return nil, err
	}
	c, err := e.command(ctx, file, line)
	if err != nil {
		return nil, err
	}
	cmd := run.Cmd{Name: "/bin/sh", Args: []string{"-c", c.Script}, Dir: e.repo.Root(), Env: append(e.environ(), c.Vars[:]...), What: c.Program}
	if c.Window {
		return nil, run.Start(ctx, cmd, settle)
	}
	if e.rex != nil {
		// The pane has the environment of a new shell, whose PATH can have
		// another program of that name, even one of the repository.
		err := e.rex.Split(ctx, e.repo.Root(), c.Exporting("PATH="+run.AbsolutePath(e.env.Get("PATH"))))
		// Without an answer there can be a pane with the editor all the same,
		// and a second one would have the same file open.
		if err == nil || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return nil, err
		}
	}
	return &lentTerminal{run.InTerminal(e.ctx, cmd), e.lent}, nil
}

func (e *editors) command(ctx context.Context, file string, line int) (editor.Command, error) {
	if errNoEditor != nil {
		return editor.Command{}, errNoEditor
	}
	s := editor.Sources{Setting: e.settings().Open.Editor, Visual: e.env.Get("VISUAL"), Editor: e.env.Get("EDITOR")}
	if strings.TrimSpace(s.Setting+s.Visual+s.Editor) == "" {
		var err error
		if s.Git, err = e.repo.UserEditor(ctx); err != nil {
			return editor.Command{}, err
		}
	}
	c, err := editor.For(s, file, line)
	if err != nil {
		return editor.Command{}, err
	}
	return c, e.installed(c.Program)
}

// installed is an error when the program is not there, as the pane of an editor
// that never began closes before one can read why. What only the shell knows is
// left to it.
func (e *editors) installed(program string) error {
	if strings.ContainsAny(program, "$`\\") {
		return nil
	}
	path := program
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		path = filepath.Join(xdg.Home(e.env), rest)
	}
	if _, err := run.LookPath(e.env, path); err != nil {
		return fmt.Errorf("%s is not installed", program)
	}
	return nil
}

// environ is the environment without what only rexiew itself may tell the
// terminal.
func (e *editors) environ() xdg.Env {
	return slices.DeleteFunc(slices.Clone(e.env), func(v string) bool {
		return strings.HasPrefix(v, ansi.ProgramResumeTokenEnv+"=")
	})
}

// lentTerminal is an editor in the terminal of rexiew.
type lentTerminal struct {
	*run.Terminal
	lent *lease
}

func (l *lentTerminal) Run() error {
	l.lent.begin()
	defer l.lent.end()
	return l.Terminal.Run()
}
