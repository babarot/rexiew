// Package tui is the program on the screen. It puts the panes together: it
// lays them out, gives each the keys and the presses that are for it, and
// passes on what is read about the repository.
//
// What a pane can know by itself is in the pane's own package. The model here
// only moves messages. Nothing in it waits: whatever takes time runs as a
// command beside the screen and comes back as a message.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/state"
)

// Reader tells what there is to review, and again when it changed.
type Reader interface {
	Next(ctx context.Context) (changes.Update, error)
	Refresh()
}

// Preparer makes a file ready to draw. Ready does not block, and gives nil
// for what is not known yet.
type Preparer interface {
	Ready(f changes.File) (*changes.Text, *changes.Colors)
	Text(ctx context.Context, f changes.File) (*changes.Text, error)
	Colors(ctx context.Context, f changes.File) (*changes.Colors, error)
}

// Store keeps the size of the list of files for the next time.
type Store interface {
	SaveListWidth(columns int) error
	SaveListHeight(rows int) error
}

// Options are what the program is made of.
type Options struct {
	Settings config.Settings
	// Problems are what is wrong with the config file.
	Problems config.Problems
	// Version is that of rexiew, as v1.2.3.
	Version string
	// Kept is how the screen was left the last time.
	Kept  state.State
	Store Store

	Changes Reader
	Files   Preparer

	Log *slog.Logger
	// Out is the terminal, and Env the environment, which tells what the
	// terminal can do.
	Out io.Writer
	Env []string
}

// Run shows the screen until the user quits or ctx ends, neither of which is
// an error. When it returns, the terminal is as it was before and nothing it
// started is still running.
func Run(ctx context.Context, o Options) error {
	m, err := newModel(ctx, o)
	if err != nil {
		return err
	}
	// Signals end ctx, so that there is one way to stop.
	_, err = tea.NewProgram(m, tea.WithContext(ctx), tea.WithEnvironment(o.Env),
		tea.WithOutput(o.Out), tea.WithoutSignalHandler()).Run()
	_, _ = io.WriteString(o.Out, stopListening)
	m.jobs.stop()
	if serr := m.size.flush(); serr != nil {
		o.Log.Warn("cannot keep the size of the list", logging.KeyError, serr)
	}
	switch {
	case errors.Is(err, tea.ErrProgramPanic):
		return fmt.Errorf("a bug in rexiew stopped it: %w", err)
	case ctx.Err() != nil:
		return nil
	}
	return err
}
