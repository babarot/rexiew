package forge

import (
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/text"
)

// maxInfo is how many there are of each list of an Info, at most. The queries
// ask for no more.
const maxInfo = 50

// hiddenTeam stands for a team whose name may not be read. That somebody is
// still waited for is worth telling without it.
const hiddenTeam = "a team"

// reviewer is the one who is who, and a new one when there is none yet, since
// one can be asked, approve and comment.
func (i *Info) reviewer(who Person) *Reviewer {
	at := slices.IndexFunc(i.Reviewers, func(r Reviewer) bool { return r.Name == who.Name })
	if at < 0 {
		at = len(i.Reviewers)
		i.Reviewers = append(i.Reviewers, Reviewer{Person: who})
	}
	return &i.Reviewers[at]
}

// bound leaves out what there is too much of, and of the reviewers first those
// nobody waits for.
func (i *Info) bound() {
	if len(i.Reviewers) > maxInfo {
		slices.SortStableFunc(i.Reviewers, func(a, b Reviewer) int {
			switch {
			case a.Waiting == b.Waiting:
				return 0
			case a.Waiting:
				return -1
			}
			return 1
		})
	}
	i.Reviewers = i.Reviewers[:min(len(i.Reviewers), maxInfo)]
	i.Assignees = i.Assignees[:min(len(i.Assignees), maxInfo)]
	i.Labels = i.Labels[:min(len(i.Labels), maxInfo)]
	i.Closes = i.Closes[:min(len(i.Closes), maxInfo)]
}

// labelColor reads a color as the forges write it, which is six digits, or
// three on GitLab, with a # there. It is zero for anything else.
func labelColor(s string) color.RGBA {
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 3 {
		return color.RGBA{}
	}
	return color.RGBA{R: b[0], G: b[1], B: b[2], A: 0xff}
}

type gitHubRequest struct {
	// Asked is nil when it may not be seen, which happens for teams: a user is
	// public.
	Asked *struct {
		Type string `json:"__typename"`
		gitHubUser
	} `json:"requestedReviewer"`
}

type gitHubLabel struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type gitHubIssue struct {
	Number     int    `json:"number"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	Repository struct {
		Name string `json:"nameWithOwner"`
	} `json:"repository"`
}

// gitHubInfo makes the Info of pr of v, which is a pull request of the
// repository called in, owner included. It fails only when ctx is over.
func (c *Client) gitHubInfo(ctx context.Context, p Place, pr *PR, v *gitHubPR, in string, errs graphQLErrors) error {
	i := &pr.Info
	i.Updated = when(v.UpdatedAt)
	i.Size = Size{Files: v.ChangedFiles, Added: v.Additions, Deleted: v.Deletions}
	if v.Commits != nil {
		i.Size.Commits = v.Commits.Total
	}
	for _, u := range v.Assignees.all() {
		i.Assignees = append(i.Assignees, u.person())
	}
	for _, l := range v.Labels.all() {
		i.Labels = append(i.Labels, Label{Name: line(l.Name), Color: labelColor(l.Color)})
	}
	if m := v.Milestone; m != nil {
		i.Milestone = Milestone{Title: line(m.Title), Due: when(m.DueOn), URL: link(m.URL)}
	}
	for _, one := range v.Closes.all() {
		name := fmt.Sprintf("#%d", one.Number)
		if !strings.EqualFold(one.Repository.Name, in) {
			name = one.Repository.Name + name
		}
		i.Closes = append(i.Closes, Issue{Name: line(name), Title: line(one.Title), URL: link(one.URL)})
	}

	for _, r := range v.Opinions.all() {
		// One that was taken back leaves a reviewer who says nothing.
		i.reviewer(r.Author.person()).Says = map[string]Decision{"APPROVED": Approved, "CHANGES_REQUESTED": ChangesRequested}[r.State]
	}
	for _, r := range v.Reviews.all() {
		// An answer of the author to a comment is a review as well.
		mine := r.Author != nil && v.Author != nil && r.Author.Login == v.Author.Login
		if !mine && (r.State == "COMMENTED" || r.State == "DISMISSED") {
			i.reviewer(r.Author.person())
		}
	}
	err := c.gitHubRequests(ctx, p, pr, v)

	if v.Assignees == nil || v.Labels == nil || v.Closes == nil || v.Opinions == nil || v.Requests == nil || errs.in("milestone") {
		c.leaveOut(pr, PartInfo, errs.err())
	}
	i.bound()
	return err
}

// gitHubRequests adds those who are asked for a review.
func (c *Client) gitHubRequests(ctx context.Context, p Place, pr *PR, v *gitHubPR) error {
	if v.Requests == nil {
		return nil
	}
	teams, hidden := 0, false
	for _, r := range v.Requests.all() {
		switch {
		case r.Asked == nil:
			hidden = true
		case r.Asked.Type == "Team":
			teams++
		default:
			pr.Info.reviewer(r.Asked.person()).Waiting = true
		}
	}
	if teams > 0 {
		var answer struct {
			PR *struct {
				Requests *nodes[struct {
					Team *struct {
						Name string `json:"combinedSlug"`
						URL  string `json:"url"`
					} `json:"requestedReviewer"`
				}] `json:"reviewRequests"`
			} `json:"pullRequest"`
		}
		errs, err := c.ask(ctx, p.base, teamsQuery, map[string]any{"number": v.Number}, &answer)
		if ctx.Err() != nil {
			return cmp.Or(err, context.Cause(ctx))
		}
		if answer.PR != nil {
			for _, r := range answer.PR.Requests.all() {
				if r.Team != nil && r.Team.Name != "" { // it is empty for a user
					pr.Info.reviewer(Person{Name: line(r.Team.Name), URL: link(r.Team.URL)}).Waiting = true
					teams--
				}
			}
		}
		if teams > 0 {
			hidden = true
			err = cmp.Or(err, errs.err())
			c.log.Warn("the name of a team that is asked for a review cannot be read", logging.KeyError, err, logging.KeyStderr, run.Stderr(err))
		}
	}
	if hidden {
		pr.Info.reviewer(Person{Name: text.Const(hiddenTeam)}).Waiting = true
	}
	return nil
}

// gitLabInfoQuery has what the other addresses of GitLab lack or need several
// runs for: the colors of the labels, what the reviewers say, and the size.
const gitLabInfoQuery = `query($id: MergeRequestID!) {
  mergeRequest(id: $id) {
    updatedAt commitCount
    diffStatsSummary { fileCount additions deletions }
    reviewers(first: 50) { nodes { username webUrl mergeRequestInteraction { reviewState approved } } }
    approvedBy(first: 50) { nodes { username webUrl } }
    assignees(first: 50) { nodes { username webUrl } }
    labels(first: 50) { nodes { title color } }
    milestone { title dueDate webPath }
  }
}`

type gitLabPerson struct {
	Username string `json:"username"`
	WebURL   string `json:"webUrl"`
}

func (u gitLabPerson) person() Person { return Person{Name: line(u.Username), URL: link(u.WebURL)} }

type gitLabInfo struct {
	UpdatedAt string `json:"updatedAt"`
	Commits   int    `json:"commitCount"`
	Stats     struct {
		Files     int `json:"fileCount"`
		Additions int `json:"additions"`
		Deletions int `json:"deletions"`
	} `json:"diffStatsSummary"`
	Reviewers *nodes[struct {
		gitLabPerson
		Review struct {
			State    string `json:"reviewState"`
			Approved bool   `json:"approved"`
		} `json:"mergeRequestInteraction"`
	}] `json:"reviewers"`
	ApprovedBy *nodes[gitLabPerson] `json:"approvedBy"`
	Assignees  *nodes[gitLabPerson] `json:"assignees"`
	Labels     *nodes[struct {
		Title string `json:"title"`
		Color string `json:"color"`
	}] `json:"labels"`
	Milestone *struct {
		Title   string `json:"title"`
		DueDate string `json:"dueDate"`
		WebPath string `json:"webPath"`
	} `json:"milestone"`
}

// gitLabInfo reads the Info of v into pr, but for the issues.
func (c *Client) gitLabInfo(ctx context.Context, site string, pr *PR, v gitLabMR) error {
	var answer struct {
		Data struct {
			MR *gitLabInfo `json:"mergeRequest"`
		} `json:"data"`
		Errors graphQLErrors `json:"errors"`
	}
	// With GET the server itself takes nothing but a query. A raw field is
	// passed on as it is.
	err := c.glab(ctx, site, &answer, "graphql", "--raw-field=query="+gitLabInfoQuery,
		fmt.Sprintf(`--raw-field=variables={"id":"gid://gitlab/MergeRequest/%d"}`, v.ID))
	if err != nil {
		return err
	}
	if answer.Data.MR == nil {
		return answer.Errors.of("glab")
	}
	of, i := answer.Data.MR, &pr.Info
	i.Updated = when(of.UpdatedAt)
	i.Size = Size{Files: of.Stats.Files, Added: of.Stats.Additions, Deleted: of.Stats.Deletions, Commits: of.Commits}
	for _, u := range of.Reviewers.all() {
		r := i.reviewer(u.person())
		switch u.Review.State {
		case "REVIEWED", "APPROVED":
		case "REQUESTED_CHANGES":
			r.Says = ChangesRequested
		default: // also for one who began, or took an approval back
			r.Waiting = true
		}
		if u.Review.Approved {
			r.Says = Approved
		}
	}
	// Anybody who may approve can do so without being asked.
	for _, u := range of.ApprovedBy.all() {
		i.reviewer(u.person()).Says = Approved
	}
	for _, u := range of.Assignees.all() {
		i.Assignees = append(i.Assignees, u.person())
	}
	for _, l := range of.Labels.all() {
		i.Labels = append(i.Labels, Label{Name: line(l.Title), Color: labelColor(l.Color)})
	}
	if m := of.Milestone; m != nil {
		i.Milestone.Title = line(m.Title)
		if due, err := time.Parse(time.DateOnly, m.DueDate); err == nil {
			i.Milestone.Due = due
		}
		// The server is where the merge request is, as site has no port.
		if host, _ := pr.URL.Parts(); host != "" && strings.HasPrefix(m.WebPath, "/") {
			i.Milestone.URL = link(host + m.WebPath)
		}
	}
	i.bound()
	if of.Reviewers == nil || of.ApprovedBy == nil || of.Assignees == nil || of.Labels == nil || len(answer.Errors) > 0 {
		return answer.Errors.of("glab")
	}
	return nil
}

type gitLabIssue struct {
	// ID is a number, and a text such as SHOP-12 for an issue that is kept
	// elsewhere, which has nothing but a title beside it.
	ID     any    `json:"id"`
	IID    int    `json:"iid"`
	Title  string `json:"title"`
	WebURL string `json:"web_url"`
}

// issue is v as a merge request at url names it.
func (v gitLabIssue) issue(url string) Issue {
	name := fmt.Sprintf("#%d", v.IID)
	if id, ok := v.ID.(string); ok {
		name = id
	} else {
		// The project is before this in every address.
		own, _, _ := strings.Cut(url, "/-/")
		project, _, ok := strings.Cut(v.WebURL, "/-/")
		if _, path := link(project).Parts(); ok && !strings.EqualFold(project, own) {
			name = strings.TrimPrefix(path, "/") + name
		}
	}
	return Issue{Name: line(name), Title: line(v.Title), URL: link(v.WebURL)}
}

// gitLabCloses reads the issues that the merge of v closes into pr.
func (c *Client) gitLabCloses(ctx context.Context, site, project string, pr *PR, v gitLabMR) error {
	var issues []gitLabIssue
	if err := c.get(ctx, site, &issues, "%s/merge_requests/%d/closes_issues?per_page=%d", project, v.IID, maxInfo); err != nil {
		return err
	}
	for _, one := range issues {
		pr.Info.Closes = append(pr.Info.Closes, one.issue(v.WebURL))
	}
	pr.Info.bound()
	return nil
}
