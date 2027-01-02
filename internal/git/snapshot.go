package git

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

// addTimeout is the time limit of adding the files. The first time can take
// long in a large repository, and one stopped halfway has to start over.
const addTimeout = 15 * time.Minute

// snapshots is what Snapshot keeps between calls: a copy of the index, so
// that git looks again only at the files that changed since.
type snapshots struct {
	// lock guards the rest. It is a channel, so that one who waits for it can
	// give up when its context ends.
	lock chan struct{}
	dir  string      // the temporary folder with the copy; empty when none
	from fs.FileInfo // the real index when it was copied; nil when there was none
	left string      // the last complaint about files left out, logged once
}

// discard drops the copy, so that the next snapshot starts over.
func (s *snapshots) discard() error {
	dir := s.dir
	s.dir, s.from = "", nil
	if dir == "" {
		return nil
	}
	return os.RemoveAll(dir)
}

// Snapshot writes the working tree as it is now as a tree, untracked files
// included and ignored ones not. The real index is only read. One is taken at
// a time; the others wait.
func (r *Repo) Snapshot(ctx context.Context) (Tree, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer context.AfterFunc(r.life, func() { cancel(errClosed) })()
	select {
	case r.snap.lock <- struct{}{}:
		defer func() { <-r.snap.lock }()
	case <-ctx.Done():
	}
	if r.life.Err() != nil {
		return "", errClosed
	}
	if ctx.Err() != nil {
		return "", fmt.Errorf("snapshot: %w", context.Cause(ctx))
	}
	t, err := r.snapshot(ctx)
	if err != nil {
		// A git that was killed can leave a lock file next to the copy, which
		// would fail every snapshot after it.
		_ = r.snap.discard()
		return "", fmt.Errorf("snapshot: %w", err)
	}
	return t, nil
}

func (r *Repo) snapshot(ctx context.Context) (Tree, error) {
	if err := r.copyIndex(); err != nil {
		return "", err
	}
	if err := r.dropIgnored(ctx); err != nil {
		return "", err
	}
	add := r.private("add", "-A", "--ignore-errors")
	add.Timeout = addTimeout
	_, err := run.Output(ctx, add)
	if err != nil && !exitedWith(err, 1) {
		return "", err
	}
	r.logLeft(err)
	out, err := run.Output(ctx, r.private("write-tree"))
	return Tree(strings.TrimSpace(string(out))), err
}

// private is git with args, working on the copy of the index.
func (r *Repo) private(args ...string) run.Cmd {
	c := r.cmd(args...)
	c.Args = append([]string{
		// The user's hook for a changed index is not for this one. A program
		// in core.fsmonitor still runs, as it does for git status.
		"-c", "core.hooksPath=" + os.DevNull,
		// A split index would put a part of the copy in the repository.
		"-c", "core.splitIndex=false",
		// This setting makes git add give up at a file whose line endings
		// would change.
		"-c", "core.safecrlf=false",
	}, c.Args...)
	c.Env = append(slices.Clip(c.Env), "GIT_INDEX_FILE="+filepath.Join(r.snap.dir, "index"))
	return c
}

// logLeft logs the files git add could not read, once as long as they stay the
// same. The snapshot goes on without them, or with what the index has.
func (r *Repo) logLeft(err error) {
	left := run.Stderr(err)
	if left != "" && left != r.snap.left {
		r.log.Warn("snapshot leaves out files git cannot add", logging.KeyError, err, logging.KeyStderr, left)
	}
	r.snap.left = left
}

// copyIndex makes the copy of the index, unless there is one and the real
// index is still the one it was made from.
func (r *Repo) copyIndex() error {
	now, err := os.Stat(r.index)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err // only an index that is not there is an empty one
	}
	if r.snap.dir != "" && sameIndex(now, r.snap.from) {
		// Something that cleans up temporary files can have taken the copy.
		if _, err := os.Stat(filepath.Join(r.snap.dir, "index")); err == nil {
			return nil
		}
	}
	if err := r.snap.discard(); err != nil {
		return err
	}
	tmp := xdg.TempDir(r.env)
	if r.Contains(tmp) {
		// In the working tree, the copy would be a part of the snapshot.
		// That of git is not in one, and is for where there is no other place.
		tmp = cmp.Or(xdg.TempDir(nil), r.gitDir)
	}
	dir, err := os.MkdirTemp(tmp, "rexiew-index-*")
	if err != nil {
		return err
	}
	r.snap.dir = dir
	r.snap.from, err = copyKeepingTime(r.index, filepath.Join(dir, "index"))
	return err
}

func sameIndex(a, b fs.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// copyKeepingTime copies the index src to dst with its modification time. Git
// compares that time with those of the files to find one that changed in the
// same instant the index was written. It returns what src was, nil when there
// is none.
func copyKeepingTime(src, dst string) (fs.FileInfo, error) {
	in, err := os.Open(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = in.Close() }()
	// Git replaces the index with a new file, so what is open stays one
	// version of it.
	fi, err := in.Stat()
	if err != nil {
		return nil, err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		return nil, err
	}
	return fi, os.Chtimes(dst, time.Time{}, fi.ModTime())
}

// dropIgnored takes the files out of the copy that came to be ignored after an
// earlier snapshot added them, which git add -A keeps. The ones the real index
// has too stay: they were added with git add -f, or before they were ignored.
func (r *Repo) dropIgnored(ctx context.Context) error {
	args := []string{"ls-files", "-z", "--cached", "--ignored", "--exclude-standard"}
	out, err := run.Output(ctx, r.private(args...))
	if err != nil || len(out) == 0 {
		return err
	}
	tracked, err := r.git(ctx, args...)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for p := range strings.SplitSeq(tracked, "\x00") {
		keep[p] = true
	}
	var drop strings.Builder
	for p := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if !keep[p] {
			drop.WriteString(p + "\x00")
		}
	}
	if drop.Len() == 0 {
		return nil
	}
	// update-index takes names, not patterns, so a file called *.txt takes no
	// other with it.
	c := r.private("update-index", "-z", "--force-remove", "--stdin")
	c.Stdin = strings.NewReader(drop.String())
	_, err = run.Output(ctx, c)
	return err
}
