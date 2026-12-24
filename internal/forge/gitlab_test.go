package forge

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

const mr = "projects_shop%2Fweb%2Fcart_merge_requests"

func mergeRequest(more obj) obj {
	v := obj{
		"id": 9003, "iid": 3, "title": "Add carts", "state": "opened", "draft": false, "web_url": "https://gitlab.com/shop/web/cart/-/merge_requests/3",
		"created_at": stamp(1), "description": "Carts.", "source_branch": "feat", "target_branch": "main", "source_project_id": 10,
		"target_project_id": 10, "sha": "", "has_conflicts": false, "detailed_merge_status": "mergeable", "author": obj{"username": "ann"},
		"head_pipeline": nil, "user_notes_count": 0,
	}
	maps.Copy(v, more)
	return v
}

func gitLab(t *testing.T, more obj) *fake {
	t.Helper()
	f := newFake(t, "git@gitlab.com:shop/web/cart.git")
	f.answer(mr+".opened", toJSON([]any{mergeRequest(more)}))
	f.answer(mr+"_3", toJSON(mergeRequest(more)))
	f.answer(mr+"_3_notes", "[]")
	f.answer(mr+"_3_closes_issues", "[]")
	f.answer("graphql", infoAnswer(nil))
	return f
}

func TestGitLab(t *testing.T) {
	t.Parallel()
	f := gitLab(t, obj{"draft": true, "has_conflicts": true, "head_pipeline": obj{"id": 5, "project_id": 11, "status": "failed"}})
	f.answer(mr+"_3_notes", toJSON([]any{
		obj{"id": 2, "body": "Speed.", "created_at": stamp(3), "author": obj{"username": "ann"}},
		obj{"id": 9, "body": "added 1 commit", "created_at": stamp(2), "system": true, "author": obj{"username": "ann"}},
		obj{"id": 1, "body": "Why?", "created_at": stamp(2), "author": obj{"username": "eve"}},
	}))
	job := func(name, status string, allow bool) obj {
		return obj{"name": name, "stage": "test", "status": status, "allow_failure": allow, "started_at": stamp(1),
			"finished_at": stamp(2), "web_url": "https://gitlab.com/j/" + name, "failure_reason": "script_failure"}
	}
	f.answer("projects_11_pipelines_5_jobs", toJSON([]any{
		job("deploy", "created", false), job("gate", "manual", false), job("flaky", "failed", true),
		job("lint", "canceled", false), job("unit", "failed", false), job("build", "success", false),
	}))
	same(t, show(f.mustPR()), `
GitLab 3 Add carts | draft by ann | feat to main | https://gitlab.com/shop/web/cart/-/merge_requests/3
"Carts." cut=false merge=2 "" unread=[threads reviews]
check passed test/build 1h0m0s "" https://gitlab.com/j/build
check failed test/unit 1h0m0s "script failure" https://gitlab.com/j/unit
check failed test/lint 1h0m0s "script failure" https://gitlab.com/j/lint
check skipped test/flaky 1h0m0s "" https://gitlab.com/j/flaky
check skipped test/gate 1h0m0s "" https://gitlab.com/j/gate
check pending test/deploy 11h0m0s "" https://gitlab.com/j/deploy
{Passed:1 Failed:2 Pending:1 Skipped:2 Unread:0}
comment ann 3: Speed. https://gitlab.com/shop/web/cart/-/merge_requests/3#note_2 hidden=false
comment eve 2: Why? https://gitlab.com/shop/web/cart/-/merge_requests/3#note_1 hidden=false
`)
	first, _, _ := strings.Cut(f.file("calls"), "\n== ")
	same(t, first, `
== glab in /
api
--method=GET
--hostname=gitlab.com
projects/shop%2Fweb%2Fcart/merge_requests?order_by=updated_at&page=1&per_page=100&sort=desc&source_branch=feat&state=opened`)
}

func TestGitLabWhichMR(t *testing.T) {
	t.Parallel()
	const project = "projects_shop%2Fweb%2Fcart"
	of := func(iid, from int) obj { return mergeRequest(obj{"iid": iid, "source_project_id": from}) }
	for _, tt := range []struct {
		name    string
		answers map[string]any
		fork    bool
		ok      bool
	}{
		{"an open one", map[string]any{mr + ".opened": []any{of(9, 77), of(3, 10)}}, false, true},
		{"one that is over", map[string]any{
			mr + ".opened": []any{of(9, 77)}, project: obj{"id": 10, "default_branch": "main"}, mr + ".all": []any{of(9, 77), of(3, 10)},
		}, false, true},
		{"one that is over of the default branch", map[string]any{
			mr + ".opened": []any{}, project: obj{"id": 10, "default_branch": "feat"}, mr + ".all": []any{of(3, 10)},
		}, false, false},
		{"none", map[string]any{
			mr + ".opened": []any{}, project: obj{"id": 10, "default_branch": "main"}, mr + ".all": []any{},
		}, false, false},
		{"of the fork it is pushed to", map[string]any{
			"projects_ann%2Fcart": obj{"id": 77}, mr + ".opened": []any{of(9, 10), of(3, 77)},
		}, true, true},
		{"in the project it is a fork of", map[string]any{
			mr + ".opened": []any{}, project: obj{"id": 10, "default_branch": "main", "forked_from_project": obj{"id": 50, "path_with_namespace": "all/cart"}},
			"projects_50_merge_requests.opened": []any{of(9, 77), of(3, 10)},
			"projects_50_merge_requests_3":      of(3, 10), "projects_50_merge_requests_3_notes": []any{},
		}, false, true},
		{"over in the project it is a fork of", map[string]any{
			mr + ".opened": []any{}, project: obj{"id": 10, "default_branch": "main", "forked_from_project": obj{"id": 50, "path_with_namespace": "all/cart"}},
			"projects_50_merge_requests.opened": []any{}, mr + ".all": []any{}, "projects_50_merge_requests.all": []any{of(3, 10)},
			"projects_50_merge_requests_3": of(3, 10), "projects_50_merge_requests_3_notes": []any{},
		}, false, true},
		{"over there, of the default branch", map[string]any{
			mr + ".opened": []any{}, project: obj{"id": 10, "default_branch": "feat", "forked_from_project": obj{"id": 50, "path_with_namespace": "all/cart"}},
			"projects_50_merge_requests.opened": []any{}, "projects_50_merge_requests.all": []any{of(3, 10)},
			"projects_50_merge_requests_3": of(3, 10), "projects_50_merge_requests_3_notes": []any{},
		}, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, "git@gitlab.com:shop/web/cart.git")
			if tt.fork {
				f.git("config", "branch.feat.pushRemote", "https://gitlab.com/ann/cart.git")
			}
			f.answer(mr+"_3", toJSON(of(3, 10)))
			f.answer(mr+"_3_notes", "[]")
			for name, v := range tt.answers {
				f.answer(name, toJSON(v))
			}
			pr, err := f.pr()
			if tt.ok && (err != nil || pr.Number != 3) || !tt.ok && !errors.Is(err, ErrNoPR) {
				t.Errorf("got %+v, %v", pr, err)
			}
		})
	}
}

func TestGitLabWithoutItsParts(t *testing.T) {
	t.Parallel()
	f := gitLab(t, obj{"head_pipeline": obj{"id": 5, "project_id": 11}})
	f.answer(mr+"_3_notes.sh", "echo 'glab: 403 Forbidden (HTTP 403)' >&2; exit 1")
	pr := f.mustPR()
	if fmt.Sprint(pr.Unread) != "[threads reviews comments checks]" || !strings.Contains(f.log.String(), "403 Forbidden") {
		t.Errorf("got unread %v and the log %s", pr.Unread, f.log)
	}
}

func TestGitLabManyOfOneName(t *testing.T) {
	t.Parallel()
	f := gitLab(t, nil)
	f.answer("full", toJSON(slices.Repeat([]any{mergeRequest(obj{"iid": 9, "source_project_id": 77})}, 100)))
	f.answer("last", toJSON([]any{mergeRequest(nil)}))
	f.answer(mr+".opened.sh", `case "$*" in *"&page=2&"*) cat "$D/last" ;; *) cat "$D/full" ;; esac`)
	f.mustPR()
	f.answer(mr+".opened.sh", `cat "$D/full"`)
	if _, err := f.pr(); !errors.Is(err, ErrTooMany) {
		t.Errorf("got %v", err)
	}
}

func TestGitLabOlderNotes(t *testing.T) {
	t.Parallel()
	f := gitLab(t, obj{"user_notes_count": 130})
	f.answer(mr+"_3_notes", toJSON(slices.Repeat([]any{obj{"id": 1, "body": "x", "author": obj{"username": "ann"}}}, 100)))
	if pr := f.mustPR(); pr.More != (More{Comments: 30}) {
		t.Errorf("got %+v", pr.More)
	}
}

// TestGitLabPipelineWorseThanItsJobs is for one that started others, whose jobs
// are not in its list.
func TestGitLabPipelineWorseThanItsJobs(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		pipeline, job string
		want          Tally
	}{
		{"failed", "success", Tally{Passed: 1, Failed: 1}},
		{"failed", "failed", Tally{Failed: 1}},
		{"running", "success", Tally{Passed: 1, Pending: 1}},
		{"success", "success", Tally{Passed: 1}},
		{"manual", "success", Tally{Passed: 1}},
	} {
		f := gitLab(t, obj{"head_pipeline": obj{"id": 5, "project_id": 11, "status": tt.pipeline}})
		f.answer("projects_11_pipelines_5_jobs", toJSON([]any{obj{"name": "a", "status": tt.job}}))
		if pr := f.mustPR(); pr.Tally != tt.want {
			t.Errorf("%s with a job that is %s: got %+v, want %+v", tt.pipeline, tt.job, pr.Tally, tt.want)
		}
	}
}

func TestGitLabJobsWithoutEnd(t *testing.T) {
	t.Parallel()
	f := gitLab(t, obj{"head_pipeline": obj{"id": 5, "project_id": 11, "status": "success"}})
	f.answer("projects_11_pipelines_5_jobs", toJSON(slices.Repeat([]any{obj{"name": "a", "status": "success"}}, 100)))
	pr := f.mustPR()
	if pr.Tally != (Tally{Passed: 1000}) || !slices.Contains(pr.Unread, PartChecks) || !strings.Contains(f.log.String(), "more than 1000 jobs") {
		t.Errorf("got %+v, unread %v and the log %s", pr.Tally, pr.Unread, f.log)
	}
}

func TestGitLabManyJobs(t *testing.T) {
	t.Parallel()
	f := gitLab(t, obj{"head_pipeline": obj{"id": 5, "project_id": 11, "status": "failed"}})
	// The second page has the job that failed first.
	f.answer("projects_11_pipelines_5_jobs.sh", `
n=100; s=success; case "$*" in *page=2*) n=1; s=failed ;; esac
printf '['; while [ $n -gt 1 ]; do printf '{"name":"j","status":"success"},'; n=$((n-1)); done; printf '{"name":"last","status":"%s"}]' $s`)
	if pr := f.mustPR(); pr.Tally != (Tally{Passed: 100, Failed: 1}) || len(pr.Checks) != 100 || pr.Checks[0].Result != Failed {
		t.Errorf("got %+v and %d checks", pr.Tally, len(pr.Checks))
	}
}

func TestGitLabStates(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]State{"opened": Open, "merged": Merged, "closed": Closed, "locked": Closed} {
		if got := gitLabState(s, false); got != want {
			t.Errorf("%s: got %s", s, got)
		}
	}
	for s, want := range map[string]Merge{"checking": MergeUnknown, "": MergeUnknown, "mergeable": MergeClean, "not_approved": MergeClean} {
		if got := (gitLabMR{State: "opened", MergeStatus: s}).merge(); got != want {
			t.Errorf("%q: got %d", s, got)
		}
	}
}
