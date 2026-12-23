package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

type azureRef struct {
	Name    string `json:"name"`
	WebURL  string `json:"webUrl"`
	Project struct {
		Name string `json:"name"`
	} `json:"project"`
}

type azurePR struct {
	ID          int    `json:"pullRequestId"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	IsDraft     bool   `json:"isDraft"`
	CreatedAt   string `json:"creationDate"`
	Description string `json:"description"`
	Source      string `json:"sourceRefName"`
	Target      string `json:"targetRefName"`
	MergeStatus string `json:"mergeStatus"`
	Head        *struct {
		ID string `json:"commitId"`
	} `json:"lastMergeSourceCommit"`
	Author struct {
		Name string `json:"displayName"`
	} `json:"createdBy"`
	Reviewers []struct {
		Name string `json:"displayName"`
		Vote int    `json:"vote"`
	} `json:"reviewers"`
	Repository azureRef `json:"repository"`
	Fork       *struct {
		Repository azureRef `json:"repository"`
	} `json:"forkSource"`
}

// repos runs one of the az commands for repositories that read.
func (c *Client) repos(ctx context.Context, p Place, into any, args ...string) error {
	args = append(append([]string{"repos", "pr"}, args...),
		// Told not to detect it, az does not look for an organization itself.
		"--organization="+p.base.site, "--detect=false", "--output=json")
	out, err := c.program(ctx, az, p.base.site, "az repos pr "+args[2], "", args...)
	if err != nil {
		if lacks, ok := noExtension(err); ok {
			return lacks
		}
		return login(err, az, "az login", func(_ int, stderr string) bool {
			return strings.Contains(stderr, "az login") || strings.Contains(stderr, "az devops login")
		})
	}
	if err := json.Unmarshal(out, into); err != nil {
		return fmt.Errorf("az repos pr: %w", err)
	}
	return nil
}

// noExtension tells whether az does not know its own command for
// repositories, which is an extension it can go without.
func noExtension(err error) (*ProgramError, bool) {
	return errors.AsType[*ProgramError](login(err, az, "az extension add --name azure-devops", func(_ int, stderr string) bool {
		return strings.Contains(stderr, "requires the extension azure-devops") ||
			strings.Contains(stderr, "'repos' is misspelled or not recognized")
	}))
}

func (c *Client) azure(ctx context.Context, p Place) (*PR, error) {
	number, err := c.findAzure(ctx, p)
	if err != nil {
		return nil, err
	}
	// The list has only the first 400 characters of the description.
	var v azurePR
	if err := c.repos(ctx, p, &v, "show", fmt.Sprintf("--id=%d", number)); err != nil {
		return nil, err
	}
	if v.ID == 0 {
		return nil, errors.New("az repos pr show: the answer is no pull request")
	}
	branch := func(ref string) string { return strings.TrimPrefix(ref, "refs/heads/") }
	pr := &PR{
		Number: v.ID, Title: line(v.Title), State: azureState(v.Status, v.IsDraft), Author: line(v.Author.Name),
		Head: line(branch(v.Source)), Base: line(branch(v.Target)), baseRef: branch(v.Target),
		Created: when(v.CreatedAt), Body: body(v.Description),
		Merge:  map[string]Merge{"succeeded": MergeClean, "conflicts": MergeConflicts}[v.MergeStatus],
		Unread: []Part{PartChecks, PartThreads, PartComments},
	}
	web := v.Repository.WebURL
	if link(web) == (Link{}) {
		web = p.base.site + "/" + url.PathEscape(p.base.owner) + "/_git/" + url.PathEscape(p.base.name)
	}
	pr.URL = link(fmt.Sprintf("%s/pullrequest/%d", web, v.ID))
	if v.Head != nil {
		pr.HeadCommit = v.Head.ID
	}
	for _, r := range v.Reviewers {
		switch {
		case r.Vote > 0:
			pr.Reviews = append(pr.Reviews, Review{Author: line(r.Name), Says: Approved})
		case r.Vote < 0: // rejected, or waits for the author
			pr.Reviews = append(pr.Reviews, Review{Author: line(r.Name), Says: ChangesRequested})
		}
	}
	pr.sort()
	return pr, nil
}

// findAzure finds the pull request of the branch of p: an active one if there
// is one, else the last that is over.
func (c *Client) findAzure(ctx context.Context, p Place) (int, error) {
	// In full, the name of a branch cannot begin with @, for which az would
	// read a file.
	ref := "refs/heads/" + p.name
	for _, status := range []string{"active", "all"} {
		if status == "all" && (p.away || p.fromBase()) {
			// As on GitHub, one that is over is not for the default branch.
			first, err := c.git(ctx, "symbolic-ref", "--quiet", "refs/remotes/"+p.remote+"/HEAD")
			if err != nil {
				return 0, err
			}
			if first == "refs/remotes/"+p.remote+"/"+p.name {
				break
			}
		}
		const perPage = 100
		for page := 0; ; page++ {
			if page == maxListPages {
				return 0, ErrTooMany
			}
			var found []azurePR
			if err := c.repos(ctx, p, &found, "list", "--project="+p.base.owner, "--repository="+p.base.name,
				"--source-branch="+ref, "--status="+status, fmt.Sprintf("--top=%d", perPage), fmt.Sprintf("--skip=%d", page*perPage)); err != nil {
				return 0, err
			}
			for _, v := range found {
				from := p.base
				if v.Fork != nil {
					from.owner, from.name = v.Fork.Repository.Project.Name, v.Fork.Repository.Name
				}
				if p.away && v.Head != nil && p.ours(v.Head.ID) || !p.away && from.same(p.head) {
					return v.ID, nil
				}
			}
			if len(found) < perPage {
				break
			}
		}
	}
	return 0, noPR(p.base)
}

// azureState takes an abandoned one for closed.
func azureState(s string, draft bool) State {
	switch {
	case s == "active" && draft:
		return Draft
	case s == "active":
		return Open
	case s == "completed":
		return Merged
	}
	return Closed
}
