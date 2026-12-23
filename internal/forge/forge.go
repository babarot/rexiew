// Package forge reads the pull request of the branch that is checked out, from
// GitHub, GitLab or Azure DevOps. It runs gh, glab or az for that, which know
// how the user signs in.
//
// It only reads: GitHub is asked with queries of GraphQL that are constants
// here, GitLab with GET alone, and Azure DevOps with the list and show commands
// of az. What a repository or its remote says, such as the name of a branch,
// goes into those as a value and never as an option, a part of a query or the
// name of a file.
//
// Nobody can answer a question that one of the programs asks, so they are told
// to ask none, run without a terminal to read from, and have a time limit. They
// run outside the repository, since az reads settings from the folder it is in.
//
// All text that others wrote comes in the types of the text package. The
// address of a remote can have a password in it, and is in no error.
package forge

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

// Forge is a service that hosts pull requests.
type Forge string

const (
	GitHub      Forge = "GitHub"
	GitLab      Forge = "GitLab"
	AzureDevOps Forge = "Azure DevOps"
)

// Hosts are the hosts of the forges that the user runs, beside the public
// ones. An empty one is none.
type Hosts struct{ GitHub, GitLab, AzureDevOps string }

var (
	// ErrNoForge is that the remote of the repository is on no forge that can
	// be read, or that there is no remote.
	ErrNoForge = errors.New("no remote on GitHub, GitLab or Azure DevOps")
	// ErrNoBranch is that no branch is checked out, as during a rebase.
	ErrNoBranch = errors.New("no branch is checked out")
	// ErrNoPR is that the branch has no pull request. It comes as a *NoPRError.
	ErrNoPR = errors.New("no pull request for this branch")
	// ErrTooMany is that so many pull requests are from branches of this name
	// that not all were looked at, and none of those that were is the one of
	// this branch. There may be one.
	ErrTooMany = errors.New("too many pull requests are from a branch of this name to find the one of this branch")
)

// NoPRError is ErrNoPR with where it was looked for.
type NoPRError struct {
	// Repositories are the ones that were searched, one or two of them.
	Repositories []text.Line
}

func (e *NoPRError) Error() string {
	var in []string
	for _, r := range e.Repositories {
		in = append(in, r.String())
	}
	return ErrNoPR.Error() + " in " + strings.Join(in, " or ")
}

func (e *NoPRError) Unwrap() error { return ErrNoPR }

func noPR(in ...repo) error {
	e := &NoPRError{}
	for _, r := range in {
		e.Repositories = append(e.Repositories, line(strings.TrimPrefix(r.owner+"/"+r.name, "/")))
	}
	return e
}

// Client reads the pull requests of one repository. Its methods may be called
// at the same time.
type Client struct {
	dir    string
	env    xdg.Env
	log    *slog.Logger
	hosts  func() Hosts
	limits limits
}

// maxListPages is how many hundreds of pull requests from branches of one name
// are looked at. Names such as patch-1 are in many forks.
const maxListPages = 5

// limits are how long and how much, which tests make smaller.
type limits struct {
	read  time.Duration // all of one Read
	call  time.Duration // one run of a program
	reply int           // the bytes of one answer
}

var defaultLimits = limits{read: time.Minute, call: 30 * time.Second, reply: 32 << 20}

// New makes a Client for the repository whose working tree has the top folder
// dir. env is the whole environment of the programs. It runs nothing.
func New(env []string, log *slog.Logger, dir string, hosts func() Hosts) *Client {
	return &Client{dir: dir, env: env, log: log, hosts: hosts, limits: defaultLimits}
}

// Read reads the pull request of the branch at p. The error is a *NoPRError
// when there is none, a *ProgramError when the user has to do something first,
// and anything else when it did not work this time, or could not be told.
func (c *Client) Read(ctx context.Context, p Place) (*PR, error) {
	ctx, cancel := context.WithTimeout(ctx, c.limits.read)
	defer cancel()
	var pr *PR
	var err error
	switch p.Forge {
	case GitHub:
		pr, err = c.gitHub(ctx, p)
	case GitLab:
		pr, err = c.gitLab(ctx, p)
	case AzureDevOps:
		pr, err = c.azure(ctx, p)
	default:
		return nil, ErrNoForge
	}
	if err != nil {
		return nil, err
	}
	pr.Forge = p.Forge
	if err := c.compare(ctx, p, pr); err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		c.log.Warn("the commits of the pull request cannot be compared", logging.KeyError, err, logging.KeyStderr, run.Stderr(err))
	}
	return pr, nil
}

// leaveOut notes that a part of pr could not be read. The rest is worth
// showing.
func (c *Client) leaveOut(pr *PR, part Part, err error) {
	c.log.Warn("a part of the pull request is left out", "part", string(part),
		logging.KeyError, err, logging.KeyStderr, run.Stderr(err))
	if !slices.Contains(pr.Unread, part) {
		pr.Unread = append(pr.Unread, part)
	}
}
