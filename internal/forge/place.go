package forge

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

// Place is where a pull request is looked for: the branch that is checked out,
// the repository it goes into and the one it is pushed to. Two are equal when
// nothing of them differs, the last commit of the branch and what was pushed
// of it included.
type Place struct {
	Forge  Forge
	Branch text.Line

	base, head repo
	// name is the branch in head, and number the pull request that was checked
	// out, if one was.
	name   string
	number int
	// away is that the branch is pushed to where the forge cannot tell of, so
	// that head is not known.
	away   bool
	remote string // the local name of base
	commit string // the last one of the branch; empty when there is none
	pushed string // the last one that is known to be pushed
}

// SameBranch tells whether the pull request of p is that of q as well, though
// one may have more commits.
func (p Place) SameBranch(q Place) bool {
	p.commit, p.pushed, q.commit, q.pushed = "", "", "", ""
	return p == q
}

// checkedOut is what a branch is set to pull from after its pull request was
// checked out by number.
var checkedOut = regexp.MustCompile(`^refs/(?:pull|merge-requests)/([0-9]{1,9})/head$`)

// Place asks git where the pull request of the branch would be. It asks no
// forge and takes little time. The error is ErrNoForge or ErrNoBranch when
// there is no such place.
func (c *Client) Place(ctx context.Context) (Place, error) {
	var p Place
	base, err := "", error(nil)
	for _, p.remote = range []string{"upstream", "origin"} {
		if base, err = c.git(ctx, "remote", "get-url", p.remote); err != nil {
			return Place{}, err
		}
		if base != "" {
			break
		}
	}
	r, _ := parseRemote(base)
	var ok bool
	if p.Forge, p.base, ok = c.hosts().on(r); !ok {
		return Place{}, ErrNoForge
	}

	ref, err := c.git(ctx, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return Place{}, err
	}
	branch, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok {
		return Place{}, ErrNoBranch
	}
	p.Branch, p.name = line(branch), branch

	// Git knows best which of its settings say where a branch is pushed to.
	out, err := c.git(ctx, "for-each-ref", "--format=%(objectname)%00%(push:remotename)%00%(push:remoteref)%00%(push)", ref)
	if err != nil {
		return Place{}, err
	}
	f := append(strings.Split(out, "\x00"), "", "", "", "") // a branch without a commit is not listed
	p.commit = f[0]
	p.head = p.base
	to := f[1]
	if to == "" || to == "." { // a dot is for a branch made from a local one
		to = p.remote
		if origin, err := c.git(ctx, "remote", "get-url", "origin"); err != nil {
			return Place{}, err
		} else if origin != "" {
			to = "origin"
		}
	}
	if to != p.remote {
		at, ok, err := c.repoOf(ctx, p, to)
		if err != nil {
			return Place{}, err
		}
		p.head, p.away = at, !ok
	}
	if name, ok := strings.CutPrefix(f[2], "refs/heads/"); ok {
		p.name = name
	} else if name, ok := strings.CutPrefix(f[3], "refs/remotes/"+to+"/"); ok {
		p.name = name // git tells the name there only for a push refspec
	}
	if f[3] != "" {
		if p.pushed, err = c.commitOf(ctx, f[3]); err != nil {
			return Place{}, err
		}
	}
	if p.number, err = c.numberOf(ctx, p, branch); err != nil {
		return Place{}, err
	}
	return p, nil
}

// repoOf is the repository of a remote, which is a name or an address. ok is
// false when it is not on the forge of p.
func (c *Client) repoOf(ctx context.Context, p Place, remote string) (at repo, ok bool, err error) {
	// This gives the address of a name, and that of an address after the
	// url.*.insteadOf settings. It does not go to the network.
	out, err := c.git(ctx, "ls-remote", "--get-url", "--", remote)
	if err != nil {
		return repo{}, false, err
	}
	r, _ := parseRemote(out)
	forge, at, ok := c.hosts().on(r)
	if !ok || forge != p.Forge {
		return repo{}, false, nil
	}
	return at, true, nil
}

// fromBase tells whether the branch is pushed to the repository it goes into.
func (p Place) fromBase() bool { return !p.away && p.head.same(p.base) }

// ours tells whether commit is the last one of the branch, here or as it was
// pushed.
func (p Place) ours(commit string) bool {
	return commit != "" && (commit == p.commit || commit == p.pushed)
}

// numberOf is the pull request that branch was made from, or zero.
func (c *Client) numberOf(ctx context.Context, p Place, branch string) (int, error) {
	merge, err := c.git(ctx, "config", "--get", "branch."+branch+".merge")
	m := checkedOut.FindStringSubmatch(merge)
	if err != nil || m == nil {
		return 0, err
	}
	from, err := c.git(ctx, "config", "--get", "branch."+branch+".remote")
	if err != nil || from == "" {
		return 0, err
	}
	if from != p.remote {
		// The number is one of another repository then.
		if at, ok, err := c.repoOf(ctx, p, from); err != nil || !ok || !at.same(p.base) {
			return 0, err
		}
	}
	return strconv.Atoi(m[1])
}

// commitOf is the commit of a ref given by its full name, and empty when there
// is no such ref.
func (c *Client) commitOf(ctx context.Context, ref string) (string, error) {
	return c.git(ctx, "show-ref", "--verify", "--hash", "--", ref)
}

// objectID is an ID as git writes it in full.
var objectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// compare fills in what the repository knows of the last commit of pr. base is
// taken as the forge writes it, since the name on the screen may lack a
// character.
func (c *Client) compare(ctx context.Context, p Place, pr *PR) error {
	if !objectID.MatchString(pr.HeadCommit) {
		pr.HeadCommit = ""
		return nil
	}
	kind, err := c.git(ctx, "cat-file", "-t", pr.HeadCommit)
	if err != nil {
		return err
	}
	if pr.HeadHere = kind == "commit"; !pr.HeadHere || p.commit == "" {
		return nil
	}
	args := []string{"rev-list", "--count", p.commit, "^" + pr.HeadCommit}
	// After a rebase the branch has commits of the base that the pull request
	// does not have, and that are not the user's to push.
	base, err := c.commitOf(ctx, "refs/remotes/"+p.remote+"/"+pr.baseRef)
	if err != nil {
		return err
	}
	if base != "" {
		args = append(args, "^"+base)
	}
	out, err := c.git(ctx, append(args, "--")...)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(out)
	if err != nil {
		return errors.New("git rev-list counts no commits")
	}
	pr.Unpushed, pr.UnpushedKnown = n, true
	return nil
}

// git runs git in the repository and gives what it wrote, without the last
// newline, and nothing when git ran and failed: what was asked for is not
// there. It writes nothing and asks nothing of the network, also not for what
// a partial clone left out.
func (c *Client) git(ctx context.Context, args ...string) (string, error) {
	out, err := run.Output(ctx, run.Cmd{
		Name: "git", Args: args, Dir: c.dir, What: "git " + args[0], Timeout: c.limits.call,
		Env: append(append(xdg.Env{}, c.env...), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1"),
	})
	if _, exited := run.ExitCode(err); exited {
		return "", nil
	}
	if err != nil {
		return "", scrub(err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}
