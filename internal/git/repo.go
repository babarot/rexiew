// Package git reads a Git repository by running git: which trees to compare,
// what differs between them with the full text of each file, and the working
// tree. It never changes the index, a ref or a file of the user. It adds
// objects to the repository, as "git add" does, when it takes a snapshot of
// the working tree, and keeps what it has to remember for a worktree in plain
// files, in the folder rexiew of the folder git has for that worktree. It writes
// no refs.
package git

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

// Repo is a Git repository with a working tree. Its methods may be called at
// the same time.
type Repo struct {
	root  string // a real path, with no link in it
	index string // the real index, which only git itself writes
	// gitDir has what is of this worktree alone, such as HEAD, and common what
	// all worktrees of the repository share. They are one folder unless this
	// is a linked worktree.
	gitDir, common string
	env            xdg.Env
	log            *slog.Logger

	// life ends when the Repo is closed, which stops a snapshot under way.
	life context.Context
	end  context.CancelCauseFunc

	snap snapshots

	// blobs are the versions of files the last Diff read, by their IDs.
	blobMu sync.Mutex
	blobs  map[string]*blob

	limits limits
}

var errClosed = errors.New("the repository is closed")

// Open finds the repository that dir is in. env is the whole environment git
// runs in. Close the Repo when done with it.
func Open(ctx context.Context, env []string, log *slog.Logger, dir string) (*Repo, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	r := &Repo{
		root: dir,
		env: append(append(xdg.Env{}, env...),
			// A partial clone can fetch while it reads. Asking for a password
			// would write over the screen.
			"GIT_TERMINAL_PROMPT=0",
			// git add looks into each submodule, and would write the index of
			// one to save the next look some time.
			"GIT_OPTIONAL_LOCKS=0"),
		log:    log,
		snap:   snapshots{lock: make(chan struct{}, 1)},
		limits: defaultLimits,
	}
	if r.root, err = r.path(ctx, "rev-parse", "--show-toplevel"); err != nil {
		return nil, err
	}
	if r.root, err = filepath.EvalSymlinks(r.root); err != nil {
		return nil, err
	}
	// Asked, not put together: a linked worktree has its index elsewhere.
	if r.index, err = r.path(ctx, "rev-parse", "--path-format=absolute", "--git-path", "index"); err != nil {
		return nil, err
	}
	if r.gitDir, err = r.path(ctx, "rev-parse", "--path-format=absolute", "--git-dir"); err != nil {
		return nil, err
	}
	if r.common, err = r.path(ctx, "rev-parse", "--path-format=absolute", "--git-common-dir"); err != nil {
		return nil, err
	}
	r.life, r.end = context.WithCancelCause(context.WithoutCancel(ctx))
	return r, nil
}

// Close stops a snapshot under way and removes the temporary files.
func (r *Repo) Close() error {
	r.end(errClosed)
	r.snap.lock <- struct{}{}
	defer func() { <-r.snap.lock }()
	return r.snap.discard()
}

// Root is the top folder of the working tree, a real path with no link in it.
func (r *Repo) Root() string { return r.root }

// cmd is git with args, run at the root. args start with the subcommand.
func (r *Repo) cmd(args ...string) run.Cmd {
	return run.Cmd{Name: "git", Args: args, Dir: r.root, Env: r.env, What: "git " + args[0]}
}

func (r *Repo) git(ctx context.Context, args ...string) (string, error) {
	out, err := run.Output(ctx, r.cmd(args...))
	return string(out), err
}

// path is the one path that git prints with args. Only the final newline goes,
// since a path can have a newline in it or end with a space. That is also why
// each path is asked for alone.
func (r *Repo) path(ctx context.Context, args ...string) (string, error) {
	out, err := r.git(ctx, args...)
	return strings.TrimSuffix(out, "\n"), err
}

func exitedWith(err error, code int) bool {
	got, ok := run.ExitCode(err)
	return ok && got == code
}

// Contains tells whether dir is the root or below it. It does not run git, so
// a repository or worktree inside this one counts as part of it; Owns tells
// them apart.
func (r *Repo) Contains(dir string) bool {
	if !filepath.IsAbs(dir) {
		return false
	}
	root, err := os.Stat(r.root)
	if err != nil {
		return false
	}
	dir = filepath.Clean(dir)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	// The folders are compared, not their names: on a file system that
	// ignores case, one folder has many.
	for {
		if fi, err := os.Stat(dir); err == nil && os.SameFile(fi, root) {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// Owns tells whether dir belongs to this working tree, by asking git there: a
// repository or a worktree inside this one does not. An error means that it
// is not known.
func (r *Repo) Owns(ctx context.Context, dir string) (bool, error) {
	if !r.Contains(dir) {
		return false, nil
	}
	path, err := WorktreeRoot(ctx, r.env, dir)
	if path == "" {
		return false, err
	}
	top, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	root, err := os.Stat(r.root)
	if err != nil {
		return false, err
	}
	return os.SameFile(top, root), nil
}

// WorktreeRoot is the top folder of the working tree that dir is in, by asking
// git there, as a real path like the one of Repo.Root. It is empty when dir is
// in none. An error means that it is not known. env is the whole environment
// git runs in.
func WorktreeRoot(ctx context.Context, env []string, dir string) (string, error) {
	out, err := run.Output(ctx, run.Cmd{
		Name: "git",
		Args: []string{"-C", dir, "rev-parse", "--show-toplevel"},
		// These name one repository whatever the folder is, which would make
		// every folder belong to it.
		Env:  without(env, "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR"),
		What: "git rev-parse",
	})
	if _, exited := run.ExitCode(err); exited {
		return "", nil // git ran, and dir is in no working tree
	}
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(strings.TrimSuffix(string(out), "\n"))
}

// without is env with none of the variables named keys.
func without(env xdg.Env, keys ...string) xdg.Env {
	var out xdg.Env
next:
	for _, kv := range env {
		for _, k := range keys {
			if strings.HasPrefix(kv, k+"=") {
				continue next
			}
		}
		out = append(out, kv)
	}
	return out
}
