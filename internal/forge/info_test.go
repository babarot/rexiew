package forge

import (
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// showInfo is an Info in short, for comparing.
func showInfo(i Info) string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	day := func(t time.Time) string {
		if t.IsZero() {
			return "never"
		}
		return t.UTC().Format("2006-01-02 15h")
	}
	p("updated %s %+v", day(i.Updated), i.Size)
	for _, r := range i.Reviewers {
		p("reviewer %s %q waiting=%v %s", r.Name, r.Says, r.Waiting, r.URL)
	}
	for _, a := range i.Assignees {
		p("assignee %s %s", a.Name, a.URL)
	}
	for _, l := range i.Labels {
		p("label %s %02x", l.Name, []uint8{l.Color.R, l.Color.G, l.Color.B, l.Color.A})
	}
	if i.Milestone != (Milestone{}) {
		p("milestone %s %s %s", i.Milestone.Title, day(i.Milestone.Due), i.Milestone.URL)
	}
	for _, c := range i.Closes {
		p("closes %s %s %s", c.Name, c.Title, c.URL)
	}
	return b.String()
}

func gitHubPerson(name string) obj { return obj{"login": name, "url": "https://github.com/" + name} }

func gitHubSays(name, state string) obj { return obj{"author": gitHubPerson(name), "state": state} }

func asked(kind string, who obj) obj {
	v := obj{"__typename": kind}
	maps.Copy(v, who)
	return obj{"requestedReviewer": v}
}

func TestGitHubInfo(t *testing.T) {
	t.Parallel()
	pr := gitHub(t, obj{
		"updatedAt": stamp(9), "additions": 120, "deletions": 8, "changedFiles": 5, "commits": total(3, checksOf(0, false)),
		"assignees": list(gitHubPerson("ann"), nil),
		"labels":    list(obj{"name": "feature", "color": "a2eeef"}, obj{"name": "odd", "color": "red"}),
		"milestone": obj{"title": "v1.2", "dueOn": "2030-02-01T00:00:00Z", "url": "https://github.com/shop/cart/milestone/2"},
		"closingIssuesReferences": list(
			obj{"number": 38, "title": "No carts", "url": "https://github.com/shop/cart/issues/38", "repository": obj{"nameWithOwner": "Shop/Cart"}},
			obj{"number": 4, "title": "Slow", "url": "https://github.com/shop/api/issues/4", "repository": obj{"nameWithOwner": "shop/api"}},
			nil, // in a repository that may not be seen
		),
		"latestOpinionatedReviews": list(gitHubSays("ren", "CHANGES_REQUESTED"), gitHubSays("bob", "APPROVED"), gitHubSays("kim", "DISMISSED"),
			obj{"author": nil, "state": "APPROVED"}),
		"reviews": total(6, list(
			gitHubSays("ren", "COMMENTED"),   // says no less for a comment after it
			gitHubSays("ann", "COMMENTED"),   // the author, who answers
			gitHubSays("eve", "COMMENTED"),   //
			gitHubSays("lee", "PENDING"),     // not sent
			gitHubSays("sam", "DISMISSED"),   //
			gitHubSays("eve", "COMMENTED"))), // once more
		"reviewRequests": list(asked("User", gitHubPerson("ken")), asked("User", gitHubPerson("bob")),
			asked("Bot", obj{"login": "scan", "url": "https://github.com/apps/scan"})),
	}).mustPR()
	if len(pr.Unread) != 0 {
		t.Errorf("unread is %v", pr.Unread)
	}
	same(t, showInfo(pr.Info), `
updated 2030-01-02 09h {Files:5 Added:120 Deleted:8 Commits:3}
reviewer ren "changes requested" waiting=false https://github.com/ren
reviewer bob "approved" waiting=true https://github.com/bob
reviewer kim "" waiting=false https://github.com/kim
reviewer ghost "approved" waiting=false 
reviewer eve "" waiting=false https://github.com/eve
reviewer sam "" waiting=false https://github.com/sam
reviewer ken "" waiting=true https://github.com/ken
reviewer scan "" waiting=true https://github.com/apps/scan
assignee ann https://github.com/ann
label feature a2eeefff
label odd 00000000
milestone v1.2 2030-02-01 00h https://github.com/shop/cart/milestone/2
closes #38 No carts https://github.com/shop/cart/issues/38
closes shop/api#4 Slow https://github.com/shop/api/issues/4
`)
}

// TestGitHubTeams is for teams, which a token may see the names of or not. That
// one is waited for shows either way, and the rest does not suffer.
func TestGitHubTeams(t *testing.T) {
	t.Parallel()
	const ken, hidden = "ken waiting=true", "a team waiting=true"
	team := asked("Team", nil)
	teams := func(nodes ...any) string {
		return toJSON(obj{"data": obj{"repository": obj{"pullRequest": obj{"reviewRequests": list(nodes...)}}}})
	}
	named := obj{"requestedReviewer": obj{"combinedSlug": "shop/web", "url": "https://github.com/orgs/shop/teams/web"}}
	user := obj{"requestedReviewer": obj{}}
	refused := `echo '{"errors":[{"type":"INSUFFICIENT_SCOPES","message":"Your token has not been granted the required scopes"}]}'; echo 'gh: no scopes' >&2; exit 1`
	for _, tt := range []struct {
		name   string
		asked  []any
		answer string // empty when it is not to be asked for
		script string
		want   []string
		logged bool
	}{
		{"one that may be read", []any{team}, teams(user, named), "", []string{ken, "shop/web waiting=true"}, false},
		{"a token that may not", []any{team, team}, "", refused, []string{ken, hidden}, true},
		{"one of two", []any{team, team}, teams(named, nil), "", []string{ken, "shop/web waiting=true", hidden}, true},
		{"one that is not even known for a team", []any{obj{"requestedReviewer": nil}, obj{"requestedReviewer": nil}}, "", "", []string{ken, hidden}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := gitHub(t, obj{"labels": list(obj{"name": "feature", "color": "a2eeef"}),
				"reviewRequests": list(append([]any{asked("User", gitHubPerson("ken"))}, tt.asked...)...)})
			if tt.script != "" {
				f.answer("teams.sh", tt.script)
			} else if tt.answer != "" {
				f.answer("teams", tt.answer)
			}
			pr := f.mustPR()
			var got []string
			for _, r := range pr.Info.Reviewers {
				got = append(got, fmt.Sprintf("%s waiting=%v", r.Name, r.Waiting))
			}
			if !slices.Equal(got, tt.want) || len(pr.Info.Labels) != 1 || len(pr.Unread) != 0 {
				t.Errorf("got %q, unread %v; want %q", got, pr.Unread, tt.want)
			}
			if logged := strings.Contains(f.log.String(), "the name of a team"); logged != tt.logged {
				t.Errorf("the log is %s", f.log)
			}
			runs := 2
			if tt.answer != "" || tt.script != "" {
				runs = 3
			}
			if n := strings.Count(f.file("calls"), "== gh"); n != runs {
				t.Errorf("gh ran %d times, want %d", n, runs)
			}
		})
	}
}

// TestGitHubInfoPartly has a token that may not read some of it. The rest of
// it and of the pull request is there.
func TestGitHubInfoPartly(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"assignees", "labels", "milestone", "closingIssuesReferences", "reviewRequests", "latestOpinionatedReviews"} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			more := obj{"additions": 3, "assignees": list(gitHubPerson("ann")), "labels": list(obj{"name": "feature"})}
			more[field] = nil
			f := gitHub(t, nil)
			answer := strings.TrimSuffix(readAnswer(more), "}") +
				`,"errors":[{"type":"FORBIDDEN","message":"Resource not accessible","path":["repository","pullRequest","` + field + `"]}]}`
			f.answer("read.sh", "cat <<'EOF'\n"+answer+"\nEOF\necho 'gh: Resource not accessible' >&2; exit 1\n")
			pr := f.mustPR()
			if fmt.Sprint(pr.Unread) != "[info]" || pr.Info.Size.Added != 3 || len(pr.Info.Assignees)+len(pr.Info.Labels) == 0 {
				t.Errorf("got unread %v and\n%s", pr.Unread, showInfo(pr.Info))
			}
			if !strings.Contains(f.log.String(), "Resource not accessible") {
				t.Errorf("the reason is not in the log:\n%s", f.log)
			}
		})
	}
}

func gitLabPersonOf(name string) obj {
	return obj{"username": name, "webUrl": "https://gitlab.com/" + name}
}

// infoAnswer is what GitLab keeps about a merge request, with the fields of
// more in place of those here.
func infoAnswer(more obj) string {
	v := obj{
		"updatedAt": stamp(9), "commitCount": 1, "diffStatsSummary": obj{"fileCount": 1, "additions": 1, "deletions": 0},
		"reviewers": list(), "approvedBy": list(), "assignees": list(), "labels": list(), "milestone": nil,
	}
	maps.Copy(v, more)
	return toJSON(obj{"data": obj{"mergeRequest": v}})
}

func TestGitLabInfo(t *testing.T) {
	t.Parallel()
	reviewer := func(name, state string, approved bool) obj {
		v := gitLabPersonOf(name)
		v["mergeRequestInteraction"] = obj{"reviewState": state, "approved": approved}
		return v
	}
	f := gitLab(t, nil)
	f.answer("graphql", infoAnswer(obj{
		"commitCount": 3, "diffStatsSummary": obj{"fileCount": 5, "additions": 120, "deletions": 8},
		"reviewers": list(reviewer("ren", "REQUESTED_CHANGES", false), reviewer("bob", "APPROVED", true), reviewer("eve", "REVIEWED", false),
			reviewer("ken", "UNREVIEWED", false), reviewer("kim", "UNREVIEWED", true), reviewer("sam", "UNAPPROVED", false), reviewer("lee", "REVIEW_STARTED", false)),
		"approvedBy": list(gitLabPersonOf("bob"), gitLabPersonOf("kim"), gitLabPersonOf("max")),
		"assignees":  list(gitLabPersonOf("ann")),
		"labels":     list(obj{"title": "type::feature", "color": "#009966"}, obj{"title": "cart", "color": "#fA0"}),
		"milestone":  obj{"title": "v1.2", "dueDate": "2030-02-01", "webPath": "/groups/shop/-/milestones/2"},
	}))
	f.answer(mr+"_3_closes_issues", toJSON([]any{
		obj{"id": 501, "iid": 38, "title": "No carts", "web_url": "https://gitlab.com/shop/web/cart/-/issues/38", "references": nil},
		obj{"id": 502, "iid": 4, "title": "Slow", "web_url": "https://gitlab.com/shop/api/-/work_items/4"},
		obj{"id": "SHOP-12", "title": "Kept elsewhere"},
	}))
	pr := f.mustPR()
	if fmt.Sprint(pr.Unread) != "[threads reviews]" {
		t.Errorf("unread is %v, with the log %s", pr.Unread, f.log)
	}
	same(t, showInfo(pr.Info), `
updated 2030-01-02 09h {Files:5 Added:120 Deleted:8 Commits:3}
reviewer ren "changes requested" waiting=false https://gitlab.com/ren
reviewer bob "approved" waiting=false https://gitlab.com/bob
reviewer eve "" waiting=false https://gitlab.com/eve
reviewer ken "" waiting=true https://gitlab.com/ken
reviewer kim "approved" waiting=true https://gitlab.com/kim
reviewer sam "" waiting=true https://gitlab.com/sam
reviewer lee "" waiting=true https://gitlab.com/lee
reviewer max "approved" waiting=false https://gitlab.com/max
assignee ann https://gitlab.com/ann
label type::feature 009966ff
label cart ffaa00ff
milestone v1.2 2030-02-01 00h https://gitlab.com/groups/shop/-/milestones/2
closes #38 No carts https://gitlab.com/shop/web/cart/-/issues/38
closes shop/api#4 Slow https://gitlab.com/shop/api/-/work_items/4
closes SHOP-12 Kept elsewhere 
`)
	want := "== glab in /\napi\n--method=GET\n--hostname=gitlab.com\ngraphql\n--raw-field=query=" + gitLabInfoQuery +
		"\n--raw-field=variables={\"id\":\"gid://gitlab/MergeRequest/9003\"}\n"
	if calls := f.file("calls"); !strings.Contains(calls, want) {
		t.Errorf("ran\n%s\nwithout\n%s", calls, want)
	}
}

// TestGitLabInfoPartly has the two answers fail one at a time.
func TestGitLabInfoPartly(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, file, script, log string
		labels, closes          int
	}{
		{"a server that is older", "graphql", `echo '{"errors":[{"message":"Field is not there","path":["query"]}]}'`, "glab api graphql: Field is not there", 0, 1},
		{"a merge request that is not shown", "graphql", `echo '{"data":{"mergeRequest":null}}'`, "glab api graphql: the answer lacks", 0, 1},
		{"half an answer", "graphql", `echo '{"data":{"mergeRequest":{"labels":{"nodes":[{"title":"feature"}]}}}}'`, "glab api graphql: the answer lacks", 1, 1},
		{"no issues", mr + "_3_closes_issues", "echo 'glab: 403 Forbidden (HTTP 403)' >&2; exit 1", "403 Forbidden", 1, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := gitLab(t, nil)
			f.answer("graphql", infoAnswer(obj{"labels": list(obj{"title": "feature", "color": "#009966"})}))
			f.answer(mr+"_3_closes_issues", toJSON([]any{obj{"id": 1, "iid": 38, "title": "No carts"}}))
			f.answer(tt.file+".sh", tt.script)
			pr := f.mustPR()
			if fmt.Sprint(pr.Unread) != "[threads reviews info]" || len(pr.Info.Labels) != tt.labels || len(pr.Info.Closes) != tt.closes {
				t.Errorf("got unread %v and\n%s", pr.Unread, showInfo(pr.Info))
			}
			if !strings.Contains(f.log.String(), tt.log) {
				t.Errorf("the reason is not in the log:\n%s", f.log)
			}
		})
	}
}

// TestInfoOfStrangers has names that would do something on a screen or in a
// shell, and more of all than there is room for.
func TestInfoOfStrangers(t *testing.T) {
	t.Parallel()
	const evil = "x\x1b]0;owned\a\u202ey"
	who := obj{"login": evil, "url": "javascript:alert(1)"}
	many := func(v any) obj { return list(slices.Repeat([]any{v}, 80)...) }
	var comments []any
	for i := range 80 {
		comments = append(comments, gitHubSays(fmt.Sprintf("u%d", i), "COMMENTED"))
	}
	info := gitHub(t, obj{
		"assignees": many(who), "labels": many(obj{"name": evil, "color": "00ff00\x1b"}), "reviews": list(comments...),
		"milestone":                obj{"title": evil, "url": "file:///etc/passwd"},
		"closingIssuesReferences":  many(obj{"number": 1, "title": evil, "url": "x", "repository": obj{"nameWithOwner": evil}}),
		"latestOpinionatedReviews": list(obj{"author": who, "state": "APPROVED"}),
	}).mustPR().Info
	if got := showInfo(info); strings.ContainsAny(got, "\x1b\a\u202e") || strings.Contains(got, "script:") || strings.Contains(got, "file:") {
		t.Errorf("got %q", got)
	}
	if n := []int{len(info.Reviewers), len(info.Assignees), len(info.Labels), len(info.Closes)}; !slices.Equal(n, []int{maxInfo, maxInfo, maxInfo, maxInfo}) {
		t.Errorf("there are %v", n)
	}
	if info.Reviewers[0].Says != Approved {
		t.Error("one who approved gave way to those who commented")
	}
}

func TestLabelColor(t *testing.T) {
	t.Parallel()
	green := color.RGBA{G: 0xff, A: 0xff}
	for in, want := range map[string]color.RGBA{
		"00ff00": green, "#00FF00": green, "#0f0": green,
		"": {}, "#": {}, "red": {}, "green!": {}, "#00ff0": {}, "#00ff0000": {}, "##00ff0": {}, " 00ff00": {}, "+0ff00": {},
	} {
		if got := labelColor(in); got != want {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

// TestBoundReviewers keeps those that are waited for when there are too many.
func TestBoundReviewers(t *testing.T) {
	var i Info
	for range maxInfo {
		i.Reviewers = append(i.Reviewers, Reviewer{})
	}
	i.Reviewers = append(i.Reviewers, Reviewer{Waiting: true})
	i.bound()
	if len(i.Reviewers) != maxInfo || !i.Reviewers[0].Waiting {
		t.Errorf("%d are left, and the first waits: %v", len(i.Reviewers), i.Reviewers[0].Waiting)
	}
}
