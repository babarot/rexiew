package forge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The queries take all that differs from one repository to the next as
// variables, so nothing in a repository can change what they do.
const (
	// A clone of a fork may know only the fork, and the pull request is in the
	// parent then.
	findQuery = `query($owner: String!, $name: String!, $head: String!) {
  repository(owner: $owner, name: $name) { ...lists parent { ...lists } }
}
fragment lists on Repository {
  id name owner { login }
  defaultBranchRef { name }
  open: pullRequests(first: 100, states: [OPEN], headRefName: $head, orderBy: {field: UPDATED_AT, direction: DESC}) { ...found }
  over: pullRequests(first: 100, states: [MERGED, CLOSED], headRefName: $head, orderBy: {field: UPDATED_AT, direction: DESC}) { ...found }
}` + foundFragment

	moreQuery = `query($owner: String!, $name: String!, $head: String!, $states: [PullRequestState!]!, $after: String!) {
  repository(owner: $owner, name: $name) {
    more: pullRequests(first: 100, after: $after, states: $states, headRefName: $head, orderBy: {field: UPDATED_AT, direction: DESC}) { ...found }
  }
}` + foundFragment

	foundFragment = `
fragment found on PullRequestConnection {
  pageInfo { hasNextPage endCursor }
  nodes { number headRefOid isCrossRepository headRepositoryOwner { login } headRepository { id } }
}`

	readQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    nameWithOwner
    pullRequest(number: $number) {
      number title state isDraft url createdAt updatedAt body mergeable reviewDecision
      headRefName baseRefName headRefOid additions deletions changedFiles
      author { login }
      assignees(first: 50) { nodes { login url } }
      labels(first: 50) { nodes { name color } }
      milestone { title dueOn url }
      closingIssuesReferences(first: 50) { nodes { number title url repository { nameWithOwner } } }
      reviewRequests(first: 50) { nodes { requestedReviewer {
        __typename ... on Actor { login url }
      } } }
      latestOpinionatedReviews(first: 50) { nodes { author { login url } state } }
      reviews(last: 100) { totalCount nodes { author { login url } state submittedAt url body } }
      comments(last: 100) { totalCount nodes { author { login } createdAt url isMinimized body } }
      reviewThreads(last: 100) { totalCount nodes {
        path line startLine originalLine originalStartLine diffSide startDiffSide subjectType isResolved isOutdated
        first: comments(first: 1) { nodes { diffHunk } }
        comments(first: 50) { totalCount nodes { author { login } createdAt url isMinimized state body } }
      } }
      commits(last: 1) { totalCount nodes { commit { oid statusCheckRollup { contexts(first: 100) { ...checks } } } } }
    }
  }
}` + checksFragment

	// GitHub answers nothing at all to a token that may not read organizations
	// when a query has a field of a team, so those are asked for alone.
	teamsQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      reviewRequests(first: 50) { nodes { requestedReviewer { ... on Team { combinedSlug url } } } }
    }
  }
}`

	checksQuery = `query($owner: String!, $name: String!, $commit: GitObjectID!, $after: String!) {
  repository(owner: $owner, name: $name) {
    object(oid: $commit) { ... on Commit { statusCheckRollup { contexts(first: 100, after: $after) { ...checks } } } }
  }
}` + checksFragment

	checksFragment = `
fragment checks on StatusCheckRollupContextConnection {
  totalCount
  pageInfo { hasNextPage endCursor }
  nodes {
    ... on CheckRun {
      name status conclusion startedAt completedAt detailsUrl title summary
      checkSuite { workflowRun { event workflow { name } } }
    }
    ... on StatusContext { context state createdAt targetUrl description }
  }
}`
)

// maxCheckPages is how many hundreds of checks are read one by one. The others
// are only counted.
const maxCheckPages = 10

type nodes[T any] struct {
	Total int  `json:"totalCount"`
	Nodes []*T `json:"nodes"` // nil for one that may not be seen
}

// more is how many there are beside all.
func (n *nodes[T]) more() int {
	if n == nil {
		return 0
	}
	return max(n.Total-len(n.all()), 0)
}

type pageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

func (n *nodes[T]) all() []T {
	var out []T
	if n != nil {
		for _, p := range n.Nodes {
			if p != nil {
				out = append(out, *p)
			}
		}
	}
	return out
}

type gitHubUser struct {
	Login string `json:"login"`
	URL   string `json:"url"`
}

// name of a user, who may have deleted the account.
func (u *gitHubUser) name() string {
	if u == nil {
		return "ghost"
	}
	return u.Login
}

func (u *gitHubUser) person() Person {
	if u == nil {
		return Person{Name: line(u.name())}
	}
	return Person{Name: line(u.Login), URL: link(u.URL)}
}

type gitHubFound struct {
	Number     int         `json:"number"`
	HeadRefOid string      `json:"headRefOid"`
	IsCross    bool        `json:"isCrossRepository"` // from a fork
	HeadOwner  *gitHubUser `json:"headRepositoryOwner"`
	HeadRepo   *struct {
		ID string `json:"id"`
	} `json:"headRepository"`
}

type gitHubList struct {
	Page pageInfo `json:"pageInfo"`
	nodes[gitHubFound]
}

type gitHubLists struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Owner   gitHubUser `json:"owner"`
	Default *struct {
		Name string `json:"name"`
	} `json:"defaultBranchRef"`
	Open *gitHubList `json:"open"`
	Over *gitHubList `json:"over"`
}

type gitHubComment struct {
	Author      *gitHubUser `json:"author"`
	CreatedAt   string      `json:"createdAt"`
	URL         string      `json:"url"`
	IsMinimized bool        `json:"isMinimized"`
	State       string      `json:"state"`
	Body        string      `json:"body"`
}

func (c gitHubComment) comment() Comment {
	return Comment{
		Author: line(c.Author.name()), Created: when(c.CreatedAt), URL: link(c.URL), Body: body(c.Body), Hidden: c.IsMinimized,
	}
}

type gitHubThread struct {
	Path              string `json:"path"`
	Line              int    `json:"line"`
	StartLine         int    `json:"startLine"`
	OriginalLine      int    `json:"originalLine"`
	OriginalStartLine int    `json:"originalStartLine"`
	DiffSide          string `json:"diffSide"`
	StartDiffSide     string `json:"startDiffSide"`
	SubjectType       string `json:"subjectType"`
	IsResolved        bool   `json:"isResolved"`
	IsOutdated        bool   `json:"isOutdated"`
	First             *nodes[struct {
		DiffHunk string `json:"diffHunk"`
	}] `json:"first"`
	Comments *nodes[gitHubComment] `json:"comments"`
}

type gitHubReview struct {
	Author      *gitHubUser `json:"author"`
	State       string      `json:"state"`
	SubmittedAt string      `json:"submittedAt"`
	URL         string      `json:"url"`
	Body        string      `json:"body"`
}

// gitHubCheck is a check run, or a commit status, which has a context.
type gitHubCheck struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Conclusion  string `json:"conclusion"`
	StartedAt   string `json:"startedAt"`
	CompletedAt string `json:"completedAt"`
	DetailsURL  string `json:"detailsUrl"`
	Title       string `json:"title"`
	Summary     string `json:"summary"`
	CheckSuite  *struct {
		WorkflowRun *struct {
			Event    string `json:"event"`
			Workflow struct {
				Name string `json:"name"`
			} `json:"workflow"`
		} `json:"workflowRun"`
	} `json:"checkSuite"`

	Context     string `json:"context"`
	State       string `json:"state"`
	CreatedAt   string `json:"createdAt"`
	TargetURL   string `json:"targetUrl"`
	Description string `json:"description"`
}

type gitHubChecks struct {
	PageInfo pageInfo `json:"pageInfo"`
	nodes[gitHubCheck]
}

type gitHubCommit struct {
	OID    string `json:"oid"`
	Rollup *struct {
		Contexts *gitHubChecks `json:"contexts"`
	} `json:"statusCheckRollup"`
}

type gitHubPR struct {
	Number         int                   `json:"number"`
	Title          string                `json:"title"`
	State          string                `json:"state"`
	IsDraft        bool                  `json:"isDraft"`
	URL            string                `json:"url"`
	CreatedAt      string                `json:"createdAt"`
	Body           string                `json:"body"`
	Mergeable      string                `json:"mergeable"`
	ReviewDecision string                `json:"reviewDecision"`
	HeadRefName    string                `json:"headRefName"`
	BaseRefName    string                `json:"baseRefName"`
	HeadRefOid     string                `json:"headRefOid"`
	Author         *gitHubUser           `json:"author"`
	Reviews        *nodes[gitHubReview]  `json:"reviews"`
	Comments       *nodes[gitHubComment] `json:"comments"`
	Threads        *nodes[gitHubThread]  `json:"reviewThreads"`
	Commits        *nodes[struct {
		Commit gitHubCommit `json:"commit"`
	}] `json:"commits"`

	UpdatedAt    string                `json:"updatedAt"`
	Additions    int                   `json:"additions"`
	Deletions    int                   `json:"deletions"`
	ChangedFiles int                   `json:"changedFiles"`
	Assignees    *nodes[gitHubUser]    `json:"assignees"`
	Labels       *nodes[gitHubLabel]   `json:"labels"`
	Closes       *nodes[gitHubIssue]   `json:"closingIssuesReferences"`
	Requests     *nodes[gitHubRequest] `json:"reviewRequests"`
	// Opinions are the last review of each that approved or asked for changes.
	Opinions  *nodes[gitHubReview] `json:"latestOpinionatedReviews"`
	Milestone *struct {
		Title string `json:"title"`
		DueOn string `json:"dueOn"`
		URL   string `json:"url"`
	} `json:"milestone"`
}

// graphQLErrors are what went wrong in a part of a query that has an answer
// for the others.
type graphQLErrors []struct {
	Message string `json:"message"`
	Path    []any  `json:"path"` // names, and numbers in a list
}

func (e graphQLErrors) in(field string) bool {
	for _, one := range e {
		if slices.Contains(one.Path, any(field)) {
			return true
		}
	}
	return false
}

func (e graphQLErrors) err() error { return e.of("gh") }

// of is what went wrong in an answer that program got.
func (e graphQLErrors) of(program string) error {
	if len(e) == 0 {
		return errors.New(program + " api graphql: the answer lacks what was asked for")
	}
	return fmt.Errorf("%s api graphql: %s", program, line(body(e[0].Message).Text.String()))
}

// ask asks GitHub about r. into gets the fields of the repository in the
// answer. missing is why some of them are null, which is no failure of all.
func (c *Client) ask(ctx context.Context, r repo, query string, vars map[string]any, into any) (missing graphQLErrors, err error) {
	vars["owner"], vars["name"] = r.owner, r.name
	in, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return nil, err
	}
	// The host is always given: gh would ask another one that it knows or that
	// is in its environment.
	out, err := c.program(ctx, gh, r.site, "gh api graphql", string(in), "api", "graphql", "--hostname="+r.site, "--input=-")
	fix := "gh auth login"
	if r.site != "github.com" {
		fix += " --hostname " + r.site
	}
	err = login(err, gh, fix, func(code int, stderr string) bool {
		return code == 4 || strings.Contains(stderr, "(HTTP 401)")
	})
	var answer struct {
		Data struct {
			Repository json.RawMessage `json:"repository"`
		} `json:"data"`
		Errors graphQLErrors `json:"errors"`
	}
	bad := json.Unmarshal(out, &answer)
	// gh fails when a part of the answer is an error, and gives the rest.
	if err != nil && (ctx.Err() != nil || bad != nil || len(answer.Errors) == 0) {
		return nil, err
	}
	if bad != nil {
		return nil, fmt.Errorf("gh api graphql: %w", bad)
	}
	if len(answer.Data.Repository) == 0 || string(answer.Data.Repository) == "null" {
		return nil, cmp.Or(err, answer.Errors.err())
	}
	if err := json.Unmarshal(answer.Data.Repository, into); err != nil {
		return nil, fmt.Errorf("gh api graphql: %w", err)
	}
	return answer.Errors, nil
}

func (c *Client) gitHub(ctx context.Context, p Place) (*PR, error) {
	number := p.number
	if number == 0 {
		var err error
		if p.base, number, err = c.findGitHub(ctx, p); err != nil {
			return nil, err
		}
	}
	var answer struct {
		Name string    `json:"nameWithOwner"`
		PR   *gitHubPR `json:"pullRequest"`
	}
	errs, err := c.ask(ctx, p.base, readQuery, map[string]any{"number": number}, &answer)
	if err != nil {
		return nil, err
	}
	v := answer.PR
	if v == nil {
		return nil, errs.err()
	}
	pr := &PR{
		Number: v.Number, Title: line(v.Title), State: gitHubState(v.State, v.IsDraft), URL: link(v.URL),
		Author: line(v.Author.name()), Head: line(v.HeadRefName), Base: line(v.BaseRefName), baseRef: v.BaseRefName,
		Created: when(v.CreatedAt), Body: body(v.Body), HeadCommit: v.HeadRefOid,
		Merge: map[string]Merge{"MERGEABLE": MergeClean, "CONFLICTING": MergeConflicts}[v.Mergeable],
		Decision: map[string]Decision{
			"APPROVED": Approved, "CHANGES_REQUESTED": ChangesRequested, "REVIEW_REQUIRED": ReviewRequired,
		}[v.ReviewDecision],
	}
	for _, r := range v.Reviews.all() {
		if r, ok := r.review(); ok {
			pr.Reviews = append(pr.Reviews, r)
		}
	}
	for _, m := range v.Comments.all() {
		pr.Comments = append(pr.Comments, m.comment())
	}
	pr.More = More{Reviews: v.Reviews.more(), Comments: v.Comments.more(), Threads: v.Threads.more()}
	for _, t := range v.Threads.all() {
		if t.Comments.more() > 0 && len(t.Comments.all()) == 0 || t.Comments == nil {
			pr.More.Threads++ // none of its comments was shown
		} else if t, ok := t.thread(); ok {
			pr.Threads = append(pr.Threads, t)
		}
	}
	for _, part := range []struct {
		part    Part
		missing bool
	}{{PartReviews, v.Reviews == nil}, {PartComments, v.Comments == nil}, {PartThreads, v.Threads == nil}} {
		if part.missing {
			c.leaveOut(pr, part.part, errs.err())
		}
	}
	pr.sort()
	if err := c.gitHubInfo(ctx, p, pr, v, answer.Name, errs); err != nil {
		return nil, err
	}
	return pr, c.gitHubChecks(ctx, p, pr, v, errs)
}

// findGitHub finds the pull request of the branch of p, and the repository it
// is in: an open one if there is one, else the last that was merged or closed.
func (c *Client) findGitHub(ctx context.Context, p Place) (repo, int, error) {
	var v struct {
		gitHubLists
		Parent *gitHubLists `json:"parent"`
	}
	errs, err := c.ask(ctx, p.base, findQuery, map[string]any{"head": p.name}, &v)
	if err != nil {
		return repo{}, 0, err
	}
	type place struct {
		in     repo
		states string
		list   *gitHubList
	}
	places := []place{{p.base, "OPEN", v.Open}}
	searched := []repo{p.base}
	var parent repo
	if v.Parent != nil && p.fromBase() {
		parent = repo{p.base.site, v.Parent.Owner.Login, v.Parent.Name}
		searched = append(searched, parent)
		places = append(places, place{parent, "OPEN", v.Parent.Open})
	}
	// A release branch that was merged once into another is not what someone on
	// the default branch works on.
	onDefault := v.Default != nil && v.Default.Name == p.name
	if !onDefault || !p.away && !p.fromBase() {
		places = append(places, place{p.base, "MERGED CLOSED", v.Over})
	}
	if parent != (repo{}) && !onDefault {
		places = append(places, place{parent, "MERGED CLOSED", v.Parent.Over})
	}
	for _, at := range places {
		// Every fork can have a branch of this name. The name of a repository is
		// not compared: a remote keeps the old one when it is renamed.
		mine := func(f gitHubFound) bool {
			switch {
			case p.away || f.IsCross && f.HeadOwner == nil: // or the fork was deleted
				return p.ours(f.HeadRefOid)
			case at.in == parent:
				return f.HeadRepo != nil && f.HeadRepo.ID == v.ID
			case !f.IsCross:
				return p.fromBase()
			}
			return !p.fromBase() && strings.EqualFold(f.HeadOwner.Login, p.head.owner)
		}
		if n, err := c.searchGitHub(ctx, p, at.in, at.states, at.list, errs, mine); n != 0 || err != nil {
			return at.in, n, err
		}
	}
	return repo{}, 0, noPR(p, searched...)
}

// searchGitHub looks through list, whose first page was read with errs, and the
// pages after it, for the first pull request that is mine.
func (c *Client) searchGitHub(
	ctx context.Context, p Place, in repo, states string, list *gitHubList, errs graphQLErrors, mine func(gitHubFound) bool,
) (int, error) {
	for page := 1; ; page++ {
		if list == nil {
			return 0, errs.err()
		}
		all := list.all()
		if i := slices.IndexFunc(all, mine); i >= 0 {
			return all[i].Number, nil
		}
		switch {
		case len(all) < len(list.Nodes): // the one looked for may be what is not shown
			return 0, errs.err()
		case !list.Page.HasNextPage:
			return 0, nil
		case page == maxListPages:
			return 0, ErrTooMany
		}
		var next struct {
			More *gitHubList `json:"more"`
		}
		var err error
		errs, err = c.ask(ctx, in, moreQuery, map[string]any{
			"head": p.name, "states": strings.Fields(states), "after": list.Page.EndCursor,
		}, &next)
		if err != nil {
			return 0, err
		}
		list = next.More
	}
}

// gitHubChecks reads the checks of v into pr, all pages of them, since one
// that failed can be on any.
func (c *Client) gitHubChecks(ctx context.Context, p Place, pr *PR, v *gitHubPR, errs graphQLErrors) error {
	commits := v.Commits.all()
	if errs.in("commits") || len(commits) == 0 {
		c.leaveOut(pr, PartChecks, errs.err())
		if len(commits) == 0 {
			return nil
		}
	}
	commit := commits[0].Commit
	if commit.Rollup == nil || commit.Rollup.Contexts == nil {
		return nil // no checks
	}
	page := commit.Rollup.Contexts
	total, checks := page.Total, page.all()
	for n := 1; n < maxCheckPages && page.PageInfo.HasNextPage; n++ {
		var next struct {
			Object *gitHubCommit `json:"object"`
		}
		_, err := c.ask(ctx, p.base, checksQuery, map[string]any{"commit": commit.OID, "after": page.PageInfo.EndCursor}, &next)
		if ctx.Err() != nil {
			return cmp.Or(err, context.Cause(ctx))
		}
		if err != nil || next.Object == nil || next.Object.Rollup == nil || next.Object.Rollup.Contexts == nil {
			c.leaveOut(pr, PartChecks, cmp.Or(err, graphQLErrors(nil).err()))
			break
		}
		page = next.Object.Rollup.Contexts
		checks = append(checks, page.all()...)
	}
	pr.setChecks(gitHubLatest(checks), max(total-len(checks), 0))
	return nil
}

// gitHubLatest makes Checks of the last run of each. A workflow that starts
// again on the same commit, as for a new label, leaves the canceled ones
// behind, which are no failures of the pull request.
func gitHubLatest(checks []gitHubCheck) []Check {
	type key struct{ kind, name, workflow, event string }
	var out []Check
	at := map[key]int{}
	for _, v := range checks {
		k := key{kind: "status", name: v.Context}
		if v.Context == "" {
			k = key{kind: "run", name: v.Name}
			if v.CheckSuite != nil && v.CheckSuite.WorkflowRun != nil {
				k.workflow, k.event = v.CheckSuite.WorkflowRun.Workflow.Name, v.CheckSuite.WorkflowRun.Event
			}
		}
		c := v.check(k.workflow)
		i, again := at[k]
		// Runs of no workflow are from apps, which name them as they like.
		if again && (k.kind == "status" || k.workflow != "") {
			if later(c, out[i]) {
				out[i] = c
			}
			continue
		}
		at[k] = len(out)
		out = append(out, c)
	}
	return out
}

// later tells whether a is of a later run than b. One that has not started has
// no time, and is the latest.
func later(a, b Check) bool {
	return a.Started.IsZero() || !b.Started.IsZero() && a.Started.After(b.Started)
}

func (v gitHubCheck) check(workflow string) Check {
	if v.Context != "" {
		c := Check{Name: line(v.Context), Result: gitHubResult(v.State), Started: when(v.CreatedAt), URL: link(v.TargetURL)}
		if c.Result == Failed {
			c.Summary = body(v.Description)
		}
		return c
	}
	c := Check{
		Name: line(v.Name), Workflow: line(workflow), Result: gitHubResult(v.Conclusion),
		Started: when(v.StartedAt), Finished: when(v.CompletedAt), URL: link(v.DetailsURL),
	}
	if v.Status != "COMPLETED" {
		c.Result, c.Finished = Pending, time.Time{}
	}
	if c.Result == Failed {
		c.Summary = body(strings.TrimSpace(v.Title + "\n\n" + v.Summary))
	}
	return c
}

func gitHubResult(s string) Result {
	switch s {
	case "SUCCESS":
		return Passed
	case "FAILURE", "ERROR", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE": //nolint:misspell // so GitHub writes it
		return Failed
	case "NEUTRAL", "SKIPPED":
		return Skipped
	}
	return Pending
}

func gitHubState(s string, draft bool) State {
	switch {
	case s == "MERGED":
		return Merged
	case s == "CLOSED":
		return Closed
	case draft:
		return Draft
	}
	return Open
}

// review is r, and ok is false for one that says nothing by itself: it only
// holds comments on lines, was taken back, or is not submitted yet.
func (r gitHubReview) review() (out Review, ok bool) {
	out = Review{Author: line(r.Author.name()), Created: when(r.SubmittedAt), URL: link(r.URL), Body: body(r.Body)}
	switch r.State {
	case "APPROVED":
		out.Says = Approved
	case "CHANGES_REQUESTED":
		out.Says = ChangesRequested
	case "COMMENTED":
		return out, strings.TrimSpace(r.Body) != ""
	default:
		return Review{}, false
	}
	return out, true
}

// thread is t, and ok is false when it has only what the user wrote and did
// not submit yet.
func (t gitHubThread) thread() (out Thread, ok bool) {
	out = Thread{
		Path: inside(t.Path), Removed: t.DiffSide == "LEFT", Outdated: t.IsOutdated, Resolved: t.IsResolved,
		Start: t.StartLine, Line: t.Line,
	}
	switch {
	case t.SubjectType == "FILE":
		out.Start, out.Line, out.Removed = 0, 0, false
	case t.Line == 0:
		// The line is gone. The numbers are those of an older commit then.
		out.Start, out.Line, out.Outdated = t.OriginalStartLine, t.OriginalLine, true
	}
	if out.Start < 1 || out.Start > out.Line || t.StartDiffSide != "" && t.StartDiffSide != t.DiffSide {
		out.Start = out.Line // it begins in the other file, whose numbers are others
	}
	for _, f := range t.First.all() {
		out.Code = code(f.DiffHunk)
	}
	if t.SubjectType == "FILE" {
		out.Code = nil
	}
	written := t.Comments.all()
	out.More = t.Comments.more()
	for _, m := range written {
		if m.State != "PENDING" {
			out.Comments = append(out.Comments, m.comment())
		}
	}
	return out, len(out.Comments) > 0
}
