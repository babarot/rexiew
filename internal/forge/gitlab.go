package forge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type gitLabUser struct {
	Username string `json:"username"`
}

type gitLabMR struct {
	ID            int        `json:"id"` // among all of the server
	IID           int        `json:"iid"`
	Title         string     `json:"title"`
	State         string     `json:"state"`
	Draft         bool       `json:"draft"`
	WebURL        string     `json:"web_url"`
	CreatedAt     string     `json:"created_at"`
	Description   string     `json:"description"`
	Source        string     `json:"source_branch"`
	Target        string     `json:"target_branch"`
	SourceProject int        `json:"source_project_id"`
	TargetProject int        `json:"target_project_id"`
	SHA           string     `json:"sha"`
	HasConflicts  bool       `json:"has_conflicts"`
	MergeStatus   string     `json:"detailed_merge_status"`
	Author        gitLabUser `json:"author"`
	Notes         int        `json:"user_notes_count"`
	Pipeline      *struct {
		ID      int    `json:"id"`
		Project int    `json:"project_id"`
		Status  string `json:"status"`
		WebURL  string `json:"web_url"`
	} `json:"head_pipeline"`
}

type gitLabProject struct {
	ID            int    `json:"id"`
	DefaultBranch string `json:"default_branch"`
	Parent        *struct {
		ID   int    `json:"id"`
		Path string `json:"path_with_namespace"`
	} `json:"forked_from_project"`
}

type gitLabNote struct {
	ID        int        `json:"id"`
	Body      string     `json:"body"`
	CreatedAt string     `json:"created_at"`
	System    bool       `json:"system"` // such as "added 1 commit"
	Author    gitLabUser `json:"author"`
}

type gitLabJob struct {
	Name         string `json:"name"`
	Stage        string `json:"stage"`
	Status       string `json:"status"`
	AllowFailure bool   `json:"allow_failure"`
	StartedAt    string `json:"started_at"`
	FinishedAt   string `json:"finished_at"`
	WebURL       string `json:"web_url"`
	Reason       string `json:"failure_reason"`
}

// escape makes one value of a path or a query. It leaves nothing that glab
// would fill in itself, as it does for :id.
func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// get reads one address of the API of GitLab, which is below projects/.
func (c *Client) get(ctx context.Context, site string, into any, format string, args ...any) error {
	return c.glab(ctx, site, into, "projects/"+fmt.Sprintf(format, args...))
}

// glab asks GitLab for something, and never to change anything.
func (c *Client) glab(ctx context.Context, site string, into any, args ...string) error {
	out, err := c.program(ctx, glab, site, "glab api", "", append([]string{"api", "--method=GET", "--hostname=" + site}, args...)...)
	if err != nil {
		fix := "glab auth login"
		if site != "gitlab.com" {
			fix += " --hostname " + site
		}
		return login(err, glab, fix, func(_ int, stderr string) bool {
			return strings.Contains(stderr, "(HTTP 401)") || strings.Contains(stderr, "glab auth login")
		})
	}
	if err := json.Unmarshal(out, into); err != nil {
		return fmt.Errorf("glab api: %w", err)
	}
	return nil
}

func (c *Client) gitLab(ctx context.Context, p Place) (*PR, error) {
	site, project := p.base.site, escape(p.base.name)
	number := p.number
	if number == 0 {
		var err error
		if project, number, err = c.findGitLab(ctx, p); err != nil {
			return nil, err
		}
	}
	var v gitLabMR
	if err := c.get(ctx, site, &v, "%s/merge_requests/%d", project, number); err != nil {
		return nil, err
	}
	if v.IID == 0 {
		return nil, errors.New("glab api: the answer is no merge request")
	}
	pr := &PR{
		Number: v.IID, Title: line(v.Title), State: gitLabState(v.State, v.Draft), URL: link(v.WebURL),
		Author: line(v.Author.Username), Head: line(v.Source), Base: line(v.Target), baseRef: v.Target,
		Created: when(v.CreatedAt), Body: body(v.Description), HeadCommit: v.SHA, Merge: v.merge(),
		Unread: []Part{PartThreads, PartReviews},
	}

	var notes []gitLabNote
	err := c.get(ctx, site, &notes, "%s/merge_requests/%d/notes?activity_filter=only_comments&order_by=created_at&sort=desc&per_page=%d",
		project, number, MaxComments)
	if ctx.Err() != nil {
		return nil, cmp.Or(err, context.Cause(ctx))
	}
	if err != nil {
		c.leaveOut(pr, PartComments, err)
	}
	for _, n := range notes {
		if n.System {
			continue // an older GitLab does not know the filter
		}
		m := Comment{Author: line(n.Author.Username), Created: when(n.CreatedAt), Body: body(n.Body)}
		if pr.URL != (Link{}) {
			m.URL = link(fmt.Sprintf("%s#note_%d", pr.URL, n.ID))
		}
		pr.Comments = append(pr.Comments, m)
	}
	if len(notes) == MaxComments {
		pr.More.Comments = max(v.Notes-len(pr.Comments), 0)
	}
	pr.sort()

	for _, read := range []func() error{
		func() error { return c.gitLabInfo(ctx, site, pr, v) },
		func() error { return c.gitLabCloses(ctx, site, project, pr, v) },
	} {
		err := read()
		if ctx.Err() != nil {
			return nil, cmp.Or(err, context.Cause(ctx))
		}
		if err != nil {
			c.leaveOut(pr, PartInfo, err)
		}
	}

	if v.Pipeline != nil {
		err := c.gitLabChecks(ctx, site, pr, v)
		if ctx.Err() != nil {
			return nil, cmp.Or(err, context.Cause(ctx))
		}
		if err != nil {
			c.leaveOut(pr, PartChecks, err)
		}
	}
	return pr, nil
}

// findGitLab finds the merge request of the branch of p, and the project it is
// in, as a value for a path: an open one if there is one, else the last that
// was merged or closed. One from the project itself may also go into the one it
// was forked from.
func (c *Client) findGitLab(ctx context.Context, p Place) (project string, number int, err error) {
	site, base := p.base.site, escape(p.base.name)
	find := func(project string, from int, state string) (int, error) {
		const perPage = 100
		for page := 1; page <= maxListPages; page++ {
			var found []gitLabMR
			err := c.get(ctx, site, &found, "%s/merge_requests?order_by=updated_at&page=%d&per_page=%d&sort=desc&source_branch=%s&state=%s",
				project, page, perPage, escape(p.name), state)
			if err != nil {
				return 0, err
			}
			// Every fork can have a branch of this name.
			for _, v := range found {
				if p.away && p.ours(v.SHA) || !p.away && v.SourceProject == cmp.Or(from, v.TargetProject) {
					return v.IID, nil
				}
			}
			if len(found) < perPage {
				return 0, nil
			}
		}
		return 0, ErrTooMany
	}

	if !p.away && !p.fromBase() {
		var head gitLabProject
		if err := c.get(ctx, site, &head, "%s", escape(p.head.name)); err != nil {
			return "", 0, err
		}
		for _, state := range []string{"opened", "all"} {
			if n, err := find(base, head.ID, state); n != 0 || err != nil {
				return base, n, err
			}
		}
		return "", 0, noPR(p, p.base)
	}

	if n, err := find(base, 0, "opened"); n != 0 || err != nil {
		return base, n, err
	}
	var v gitLabProject
	if err := c.get(ctx, site, &v, "%s", base); err != nil {
		return "", 0, err
	}
	parent, searched := "", []repo{p.base}
	if v.Parent != nil && !p.away {
		parent = strconv.Itoa(v.Parent.ID)
		searched = append(searched, repo{name: v.Parent.Path})
		if n, err := find(parent, v.ID, "opened"); n != 0 || err != nil {
			return parent, n, err
		}
	}
	// As on GitHub, one that is over is not for the default branch.
	if v.DefaultBranch != p.name {
		if n, err := find(base, 0, "all"); n != 0 || err != nil {
			return base, n, err
		}
	}
	if parent != "" && v.DefaultBranch != p.name {
		if n, err := find(parent, v.ID, "all"); n != 0 || err != nil {
			return parent, n, err
		}
	}
	return "", 0, noPR(p, searched...)
}

// gitLabChecks reads the jobs of a pipeline into pr. Those that were started
// again are left out by GitLab.
func (c *Client) gitLabChecks(ctx context.Context, site string, pr *PR, v gitLabMR) error {
	project, pipeline := cmp.Or(v.Pipeline.Project, v.SourceProject), v.Pipeline.ID
	const perPage = 100
	var checks []Check
	var err error
	for page := 1; ; page++ {
		if page > maxCheckPages {
			err = fmt.Errorf("the pipeline has more than %d jobs", len(checks))
			break
		}
		var jobs []gitLabJob
		if err = c.get(ctx, site, &jobs, "%d/pipelines/%d/jobs?page=%d&per_page=%d", project, pipeline, page, perPage); err != nil {
			break
		}
		for _, j := range jobs {
			checks = append(checks, j.check())
		}
		if len(jobs) < perPage {
			break
		}
	}
	slices.Reverse(checks) // the newest come first, and those are of the last stage
	// The pipeline can be worse than its jobs here: those of the pipelines it
	// started are not among them, and neither is a mistake in its settings.
	whole := gitLabJob{Name: "pipeline", Status: v.Pipeline.Status, WebURL: v.Pipeline.WebURL}.check()
	if (whole.Result == Failed || whole.Result == Pending) &&
		!slices.ContainsFunc(checks, func(c Check) bool { return c.Result == whole.Result }) {
		checks = append(checks, whole)
	}
	pr.setChecks(checks, 0)
	return err
}

func (j gitLabJob) check() Check {
	c := Check{
		Name: line(j.Name), Workflow: line(j.Stage), Started: when(j.StartedAt), Finished: when(j.FinishedAt), URL: link(j.WebURL),
	}
	switch j.Status {
	case "success":
		c.Result = Passed
	case "failed", "canceled", "canceling":
		c.Result = Failed
		if j.AllowFailure {
			c.Result = Skipped // the pipeline goes on without it
		}
	case "skipped", "manual":
		c.Result = Skipped
	default:
		c.Result, c.Finished = Pending, time.Time{}
	}
	if c.Result == Failed {
		c.Summary = body(strings.ReplaceAll(j.Reason, "_", " "))
	}
	return c
}

// gitLabState takes a locked one, which is being merged, for closed.
func gitLabState(s string, draft bool) State {
	switch {
	case s == "opened" && draft:
		return Draft
	case s == "opened":
		return Open
	case s == "merged":
		return Merged
	}
	return Closed
}

func (v gitLabMR) merge() Merge {
	switch {
	case v.HasConflicts:
		return MergeConflicts
	case v.State != "opened":
		return MergeUnknown
	}
	switch v.MergeStatus {
	case "", "unchecked", "checking", "preparing", "approvals_syncing":
		return MergeUnknown
	}
	return MergeClean
}
