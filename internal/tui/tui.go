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
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/state"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/prpane"
)

// Reader tells what there is to review, and again when it changed.
type Reader interface {
	Next(ctx context.Context) (changes.Update, error)
	Refresh()
	// SetScope changes what Next tells of. Updates tell their scope, as one of
	// the scope before can be on its way.
	SetScope(s changes.Scope)
	// Once reads each of scopes as it is now, for a send. It can run beside
	// Next and takes nothing from it.
	Once(ctx context.Context, scopes ...changes.Scope) []changes.Read
}

// Refs tells of the branches and the commits there are to compare. Every method
// can block.
type Refs interface {
	Branches(ctx context.Context) ([]git.Branch, error)
	// CurrentBranch is empty when no branch is checked out.
	CurrentBranch(ctx context.Context) (string, error)
	DefaultBase(ctx context.Context) (string, error)
	// SavedBase is what SaveBase kept for this worktree, or empty.
	SavedBase(ctx context.Context) (string, error)
	SaveBase(ctx context.Context, name string) error
	History(ctx context.Context, base string) (git.History, error)
	FindCommit(ctx context.Context, rev string) (git.Commit, error)
}

// Preparer makes a file ready to draw. Ready does not block, and gives nil
// for what is not known yet.
type Preparer interface {
	Ready(f changes.File) (*changes.Text, *changes.Colors)
	Text(ctx context.Context, f changes.File) (*changes.Text, error)
	Colors(ctx context.Context, f changes.File) (*changes.Colors, error)

	// These are the same for a Markdown file in blocks, and for the code in it.
	ReadyMarkdown(f changes.File) *changes.Markdown
	Markdown(ctx context.Context, f changes.File, t *changes.Text) (*changes.Markdown, error)
	ReadyCode(m *changes.Markdown) (c *changes.Code, all bool)
	Code(ctx context.Context, m *changes.Markdown) (*changes.Code, error)
}

// Store keeps the size of the list of files for the next time.
type Store interface {
	SaveListWidth(columns int) error
	SaveListHeight(rows int) error
}

// Comments is the file the comments of the worktree are kept in, which other
// rexiew can write to as well. Every method can block.
type Comments interface {
	Load(ctx context.Context) (comment.Result, error)
	Save(ctx context.Context, c comment.Changes) (comment.Result, error)
	Next(ctx context.Context) (comment.Result, error)
	Clean(ctx context.Context, now time.Time) error
	// LockSend is for whoever sends the comments, one at a time.
	LockSend() (unlock func(), err error)
}

// Drafts is the file of what is not in that of the comments yet. Every method can
// block.
type Drafts interface {
	// Keep writes what there is now. It does nothing after one with a higher n.
	Keep(n int, c comment.Changes) error
	Close()
}

// Records is the file with the comments that were sent, which other rexiew can
// write to as well. Every method can block.
type Records interface {
	Load(ctx context.Context) (comment.Result, error)
	Save(ctx context.Context, c comment.Changes) (comment.Result, error)
	Next(ctx context.Context) (comment.Result, error)
}

// Worktree reads a file that did not change, for the comments on it.
type Worktree interface {
	ReadFile(path string) (git.Content, git.Skip, error)
}

// Options are what the program is made of.
type Options struct {
	Settings config.Settings
	// Problems are what is wrong with the config file, which Config follows and
	// writes to. ConfigPath is where it is, as the user is told it.
	Problems   config.Problems
	Config     ConfigFile
	ConfigPath string
	// Version is that of rexiew, as v1.2.3, with more after it for a build that
	// is no release.
	Version string
	// Kept is how the screen was left the last time.
	Kept  state.State
	Store Store

	// Changes starts with what is not committed.
	Changes Reader
	Files   Preparer
	Refs    Refs
	// AllFiles is for the tab with every file.
	AllFiles AllFiles
	// Turns is nil when the turns of the agents cannot be followed, for the
	// reason that NoAgents tells.
	Turns Turns

	Comments Comments
	// Drafts is nil where the program is told when it is to end, and has the time
	// to save.
	Drafts Drafts
	// Sent keeps the comments once they are sent.
	Sent     Records
	Worktree Worktree
	Search   Searcher
	Editor   Editor
	// Root is the path of the worktree's top folder.
	Root string

	// PRs reads the pull request, and Browser opens it. Colorer finds the colors of
	// the code in what was written there, and can be nil.
	PRs     PullRequests
	Browser Browser
	Colorer prpane.Colorer

	// Releases tells of the releases of rexiew, and HowToUpdate the way to a new
	// one, in a few words.
	Releases    Releases
	HowToUpdate text.Line

	// Agents are who the comments can be sent to. When it is nil, NoAgents
	// tells why, in a few words for the user.
	Agents   Agents
	NoAgents error
	// Beside is the ID of the agent rexiew was opened beside, or empty.
	Beside string

	Log *slog.Logger
	// Out is the terminal, and Env the environment, which tells what the
	// terminal can do.
	Out io.Writer
	Env []string
}

// Run shows the screen until the user quits or ctx ends, neither of which is
// an error. When it returns, the terminal is as it was before, nothing it
// started is still running, and the comments are saved, the one being written
// included. That they could not be saved is an error. A paste that goes on at
// the end is let finish for a while, and one that was cut off is an error too.
func Run(ctx context.Context, o Options) error {
	m, err := newModel(ctx, o)
	if err != nil {
		return err
	}
	// Signals end ctx, so that there is one way to stop.
	outside := m.keepWhenDone(ctx)
	_, err = tea.NewProgram(m, tea.WithContext(ctx), tea.WithEnvironment(o.Env),
		tea.WithOutput(o.Out), tea.WithoutSignalHandler()).Run()
	_, _ = io.WriteString(o.Out, stopListening)
	outside()
	kerr, cut := m.finish(ctx, o.Out)
	if kerr != nil {
		o.Log.Error("cannot save the comments", logging.KeyError, kerr)
		kerr = fmt.Errorf("the last comments could not be saved: %w", kerr)
	}
	switch {
	case errors.Is(err, tea.ErrProgramPanic):
		err = fmt.Errorf("a bug in rexiew stopped it: %w", err)
	case ctx.Err() != nil:
		err = nil
	}
	return errors.Join(err, kerr, cut)
}
