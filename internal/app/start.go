package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/release"
	"github.com/babarot/rexiew/internal/state"
	"github.com/babarot/rexiew/internal/tui"
	"github.com/babarot/rexiew/internal/version"
	"github.com/babarot/rexiew/internal/xdg"
)

// startFlags are the flags of rexiew without a command.
type startFlags struct {
	// agent is the Rex block of the agent rexiew was opened beside, which is
	// where the comments are to go. The key of Rex gives it.
	agent string
	debug bool
}

// start opens the log and shows the screen on out until the user quits.
func (b build) start(environ []string, flags startFlags, out io.Writer) (err error) {
	env := xdg.Env(environ)
	level, err := logLevel(flags.debug, env.Get(LevelEnv))
	if err != nil {
		return err
	}
	stateDir, err := xdg.StateDir(env)
	if err != nil {
		return err
	}
	configDir, err := xdg.ConfigDir(env)
	if err != nil {
		return err
	}
	log, closer, err := logging.Open(logging.Options{Path: logging.Path(stateDir), Level: level})
	if err != nil {
		return fmt.Errorf("open the log file: %w", err)
	}
	defer func() { _ = closer.Close() }()
	log = log.With(logging.KeyRun, logging.NewID())
	log.Info("start", logging.KeyVersion, version.String(), logging.KeyAgent, flags.agent)
	defer func() { log.Info("end", logging.KeyFailed, err != nil) }()

	// What ends the program from outside ends this context, and everything
	// stops by it: a closed pane sends a hangup.
	var lent lease
	ctx, stop := untilSignal(&lent)
	defer stop()
	err = b.show(ctx, environ, flags.agent, &lent, log, out, stateDir, filepath.Join(configDir, config.FileName))
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// show finds the repository of the current directory and runs the screen. What
// can fail does so before the screen opens, so that it can be read.
func (b build) show(ctx context.Context, environ []string, beside string, lent *lease, log *slog.Logger, out io.Writer, stateDir, configPath string) (err error) {
	if f, ok := out.(*os.File); !ok || !term.IsTerminal(f.Fd()) {
		return errors.New("the output is not a terminal, and rexiew has nowhere to draw")
	}
	repo, err := git.Open(ctx, environ, log, ".")
	if err != nil {
		return err
	}
	defer func() {
		if cerr := repo.Close(); cerr != nil {
			log.Warn("cannot remove the temporary files", logging.KeyError, cerr)
		}
	}()

	// It tells of the settings that only the file has as they are now.
	file, begun := config.Follow(configPath)
	store := state.Open(stateDir)
	kept, err := store.Load()
	if err != nil {
		log.Warn("cannot read how the screen was left", logging.KeyError, err)
	}
	editors := &editors{repo: repo, env: environ, settings: file.Settings, lent: lent, ctx: ctx, config: configPath}
	colors := highlight.New()
	web := newBrowser(environ, func() string { return file.Settings().Open.URL })
	comments, sent := comment.Open(stateDir, repo.Root()), comment.OpenSent(stateDir, repo.Root(), time.Now)
	o := tui.Options{
		Settings:   begun.Settings,
		Problems:   begun.Problems,
		Config:     file,
		ConfigPath: tilde(xdg.Env(environ), configPath),
		Version:    b.name(),
		Kept:       kept,
		Store:      store,
		Changes:    changes.NewReader(repo, changes.Uncommitted{}, log),
		Files:      changes.NewPreparer(colors, log),
		AllFiles:   changes.NewAll(repo, log),
		Refs:       repo,
		PRs:        newPulls(environ, repo, func() config.Forge { return file.Settings().Forge }, log),
		Browser:    web,
		Colorer:    colorer(colors),
		Comments:   comments,
		Drafts:     drafts(comments, sent),
		Sent:       sent,
		Worktree:   repo,
		Search:     repo,
		Editor:     editors,
		Releases:   release.New(release.Options{Dir: stateDir, Running: b.version, Released: b.released, Env: environ, Site: b.site, Files: b.files}),
		Root:       repo.Root(),
		Beside:     beside,
		Log:        log,
		Out:        out,
		Env:        environ,
	}
	// Asked for now, as an update can take the program away while it runs.
	exe, _ := os.Executable() // without it the hint is the page of the releases
	o.HowToUpdate = release.UpdateHint(exe)
	agents, err := openAgents(ctx, environ, repo, log)
	if err != nil {
		o.NoAgents = err
	} else {
		defer agents.Close()
		o.Agents, o.Turns = agents, agents.feed.turns
		editors.rex = agents.client
	}
	return tui.Run(ctx, o)
}

// tilde is path as people write it, with ~ for the home directory.
func tilde(env xdg.Env, path string) string {
	home := env.Get("HOME")
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok && home != "" {
		return filepath.Join("~", rest)
	}
	return path
}
