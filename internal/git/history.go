package git

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	// maxCommits is how many commits after the base are listed, and
	// lastCommits how many when there is no base to stop at.
	maxCommits  = 1000
	lastCommits = 50
)

// Commit is a commit as a list shows it.
type Commit struct {
	ID      string // in full
	Short   string // as short as Git makes it
	Subject string // the first line of its message
	Author  string
	Time    time.Time // when it was written
	Merge   bool      // it has more than one parent
}

// History is the last commits of HEAD, the newest first. It follows the first
// parents only: a merge stands for all that came with it, and any that are next
// to each other can be compared as one.
type History struct {
	Commits []Commit
	// Since tells that these are the commits since HEAD left the base. When
	// not, they are the last ones, whatever branch they were made on.
	Since bool
	// More tells that there are older ones that were left out.
	More bool
}

// History is the commits of HEAD that base does not have. When there is no such
// base, or none of its commits is in HEAD, or HEAD has nothing more than it, it
// is the last commits there are. It is empty when there is no commit yet.
func (r *Repo) History(ctx context.Context, base string) (History, error) {
	head, err := r.resolve(ctx, "HEAD", "commit")
	if err != nil {
		if r.unborn(ctx) {
			return History{}, nil
		}
		return History{}, err
	}
	if base != "" {
		// Exits with 1 when they have no commit in common, and otherwise when
		// base names none.
		out, err := r.git(ctx, "merge-base", "--end-of-options", base, head)
		if ctx.Err() != nil {
			return History{}, context.Cause(ctx)
		}
		if from := strings.TrimSpace(out); err == nil && from != head {
			h, err := r.commits(ctx, maxCommits, from+".."+head)
			h.Since = true
			return h, err
		}
	}
	return r.commits(ctx, lastCommits, head)
}

func (r *Repo) commits(ctx context.Context, most int, what string) (History, error) {
	cs, err := r.newest(ctx, most+1, what)
	if err != nil {
		return History{}, err
	}
	more := len(cs) > most
	return History{Commits: cs[:min(len(cs), most)], More: more}, nil
}

// newest is the last n commits of what, by the first parents. what is HEAD or
// made of IDs, never a name that could be an option.
func (r *Repo) newest(ctx context.Context, n int, what string) ([]Commit, error) {
	// No part of a commit can have a NUL in it.
	out, err := r.git(ctx, "log", "-z", "--first-parent", "-n", strconv.Itoa(n),
		"--format=%H%x00%h%x00%P%x00%at%x00%an%x00%s", "--encoding=UTF-8",
		// A setting of the user's would put a signature before it.
		"--no-show-signature", what)
	if err != nil || out == "" {
		return nil, err
	}
	const fields = 6
	f := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if len(f)%fields != 0 {
		return nil, errors.New("git log: it cannot be read")
	}
	var cs []Commit
	for ; len(f) > 0; f = f[fields:] {
		sec, _ := strconv.ParseInt(f[3], 10, 64) // a broken date is shown as old
		cs = append(cs, Commit{ID: f[0], Short: f[1], Merge: strings.Contains(f[2], " "),
			Time: time.Unix(sec, 0), Author: f[4], Subject: f[5]})
	}
	return cs, nil
}

// HeadCommit is the commit checked out. The error is ErrNoCommits when there
// is none yet.
func (r *Repo) HeadCommit(ctx context.Context) (Commit, error) {
	c, err := r.commit(ctx, "HEAD")
	if err != nil && r.unborn(ctx) {
		return Commit{}, ErrNoCommits
	}
	return c, err
}

// FindCommit is the commit that rev names, whatever it is written as: a branch,
// "HEAD~2" or an ID.
func (r *Repo) FindCommit(ctx context.Context, rev string) (Commit, error) {
	id, err := r.resolve(ctx, rev, "commit")
	if err != nil {
		return Commit{}, err
	}
	return r.commit(ctx, id)
}

func (r *Repo) commit(ctx context.Context, what string) (Commit, error) {
	cs, err := r.newest(ctx, 1, what)
	if err != nil {
		return Commit{}, err
	}
	if len(cs) != 1 {
		return Commit{}, errors.New("git log: it gave no commit")
	}
	return cs[0], nil
}
