package git

import (
	"context"
	"strings"
)

// Commit is a commit as a list shows it.
type Commit struct {
	ID      string // as short as Git makes it
	Subject string // the first line of its message
}

// HeadCommit is the commit checked out. The error is ErrNoCommits when there
// is none yet.
func (r *Repo) HeadCommit(ctx context.Context) (Commit, error) {
	out, err := r.git(ctx, "log", "-1", "--format=%h%x00%s", "--encoding=UTF-8",
		// A setting of the user's would put a signature before it.
		"--no-show-signature")
	if err != nil {
		if r.unborn(ctx) {
			return Commit{}, ErrNoCommits
		}
		return Commit{}, err
	}
	id, subject, _ := strings.Cut(strings.TrimSuffix(out, "\n"), "\x00")
	return Commit{ID: id, Subject: subject}, nil
}
