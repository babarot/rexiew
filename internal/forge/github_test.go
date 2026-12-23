package forge

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
)

func total(n int, v obj) obj {
	v["totalCount"] = n
	return v
}

func TestGitHub(t *testing.T) {
	t.Parallel()
	comment := func(who string, hour int, body string) obj {
		return obj{"author": obj{"login": who}, "createdAt": stamp(hour), "body": body, "url": fmt.Sprintf("https://github.com/c/%d", hour), "state": "SUBMITTED"}
	}
	thread := func(more obj, comments ...any) obj {
		v := obj{
			"path": "cart.go", "line": 31, "startLine": 31, "originalLine": 30, "originalStartLine": nil, "diffSide": "RIGHT",
			"startDiffSide": nil, "subjectType": "LINE", "isResolved": false, "isOutdated": false,
			"first":    list(obj{"diffHunk": "@@ -1,4 +1,5 @@ func\n a\n b\n-c\n+\td\x1b\n+e"}),
			"comments": obj{"totalCount": len(comments), "nodes": comments},
		}
		maps.Copy(v, more)
		return v
	}
	hidden := comment("spam", 2, "buy")
	hidden["isMinimized"] = true
	pending := comment("me", 9, "not sent")
	pending["state"] = "PENDING"
	f := gitHub(t, obj{
		"isDraft": true, "mergeable": "CONFLICTING", "reviewDecision": "CHANGES_REQUESTED",
		"reviews": total(12, list(
			obj{"author": obj{"login": "ren"}, "state": "CHANGES_REQUESTED", "submittedAt": stamp(3), "body": "Not yet."},
			obj{"author": obj{"login": "ren"}, "state": "COMMENTED", "submittedAt": stamp(4), "body": ""},
			obj{"author": obj{"login": "me"}, "state": "PENDING", "body": "draft"},
			obj{"author": obj{"login": "bob"}, "state": "DISMISSED", "body": "old"},
			obj{"author": nil, "state": "APPROVED", "submittedAt": stamp(5), "body": ""},
		)),
		"comments": total(4, list(comment("bob", 1, "First."), hidden, nil, comment("ann", 6, "Last."))),
		"reviewThreads": total(12, list(
			thread(nil, comment("ren", 3, "Why?"), comment("ann", 5, "Speed."), pending),
			thread(obj{"line": 40, "startLine": 35, "startDiffSide": "RIGHT", "isResolved": true}, comment("ren", 4, "Several lines.")),
			thread(obj{"line": nil, "startLine": nil, "originalLine": 12, "originalStartLine": 10, "isOutdated": true}, comment("ren", 2, "Gone.")),
			thread(obj{"diffSide": "LEFT"}, comment("ren", 1, "Removed.")),
			thread(obj{"startLine": 90, "startDiffSide": "LEFT"}, comment("ren", 0, "From the old side.")),
			thread(obj{"line": nil, "originalLine": nil, "subjectType": "FILE"}, obj{"createdAt": stamp(7), "body": "The file."}),
			thread(obj{"path": "../../etc/passwd"}, comment("eve", 8, "Out.")),
			thread(nil, pending),
			thread(nil, nil), // the comment is not shown
		)),
		"commits": checksOf(7, false,
			obj{"name": "test", "status": "COMPLETED", "conclusion": "SUCCESS", "startedAt": stamp(1), "completedAt": stamp(2),
				"checkSuite": obj{"workflowRun": obj{"event": "push", "workflow": obj{"name": "CI"}}}},
			obj{"name": "build", "status": "COMPLETED", "conclusion": "TIMED_OUT", "title": "Too slow", "summary": "After **6** hours", "detailsUrl": "https://ci.example.com/1"},
			obj{"name": "e2e", "status": "IN_PROGRESS", "conclusion": "SUCCESS", "startedAt": stamp(11), "completedAt": "0001-01-01T00:00:00Z"},
			obj{"name": "docs", "status": "COMPLETED", "conclusion": "NEUTRAL"},
			obj{"context": "ci/lint", "state": "PENDING"},
			obj{"context": "ci/deploy", "state": "ERROR", "description": "No key", "targetUrl": "javascript:x"},
			nil,
		),
	})
	same(t, show(f.mustPR()), `
GitHub 7 Add carts | draft by ann | feat to main | https://github.com/shop/cart/pull/7
"Adds **carts**.\n" cut=false merge=2 "changes requested" unread=[]
review ghost "approved" ""
review ren "changes requested" "Not yet."
check passed CI/test 1h0m0s "" 
check failed /build 0s "Too slow\n\nAfter **6** hours" https://ci.example.com/1
check pending /e2e 1h0m0s "" 
check skipped /docs 0s "" 
check pending /ci/lint 0s "" 
check failed /ci/deploy 0s "No key" 
and {Reviews:7 Comments:1 Threads:4}
{Passed:1 Failed:2 Pending:2 Skipped:1 Unread:1}
thread :31-31 removed=false outdated=false resolved=false online=false more=0
  -c
  +    d␛
  +e
  eve 8: Out. https://github.com/c/8
thread cart.go:0-0 removed=false outdated=false resolved=false online=false more=0
  ghost 7: The file. 
thread cart.go:35-40 removed=false outdated=false resolved=true online=true more=0
  -c
  +    d␛
  +e
  ren 4: Several lines. https://github.com/c/4
thread cart.go:31-31 removed=false outdated=false resolved=false online=true more=0
  -c
  +    d␛
  +e
  ren 3: Why? https://github.com/c/3
  ann 5: Speed. https://github.com/c/5
thread cart.go:10-12 removed=false outdated=true resolved=false online=false more=0
  -c
  +    d␛
  +e
  ren 2: Gone. https://github.com/c/2
thread cart.go:31-31 removed=true outdated=false resolved=false online=false more=0
  -c
  +    d␛
  +e
  ren 1: Removed. https://github.com/c/1
thread cart.go:31-31 removed=false outdated=false resolved=false online=true more=0
  -c
  +    d␛
  +e
  ren 0: From the old side. https://github.com/c/0
comment ann 6: Last. https://github.com/c/6 hidden=false
comment spam 2: buy https://github.com/c/2 hidden=true
comment bob 1: First. https://github.com/c/1 hidden=false
`)
	calls := f.file("calls")
	if want := strings.Repeat("== gh in /\napi\ngraphql\n--hostname=github.com\n--input=-\n", 2); calls != want {
		t.Errorf("ran\n%s\nwant\n%s", calls, want)
	}
}

func TestGitHubWhichPR(t *testing.T) {
	t.Parallel()
	other := found(9, "Bob", true) // of the same name in a fork
	mine := found(7, "Ann", false)
	gone := obj{"number": 5, "headRefOid": "", "isCrossRepository": true, "headRepositoryOwner": nil, "headRepository": nil}
	for _, tt := range []struct {
		name       string
		open, over []any
		setup      [][]string
		ok         bool
	}{
		{"an open one", []any{other, mine}, nil, nil, true},
		{"one that is over", []any{other}, []any{other, mine}, nil, true},
		{"only of a fork", []any{other}, []any{other}, nil, false},
		{"none", nil, nil, nil, false},
		{"of a repository that was deleted", nil, []any{gone}, nil, false},
		{"an open one of the default branch", []any{mine}, nil, [][]string{{"checkout", "-q", "main"}}, true},
		{"one that is over of the default branch", nil, []any{mine}, [][]string{{"checkout", "-q", "main"}}, false},
		{"of a fork that was renamed", []any{mine, other}, nil, [][]string{{"config", "branch.feat.pushRemote", "https://github.com/bob/old"}}, true},
		{"only of the repository, and not of the fork", []any{mine}, nil, [][]string{{"config", "branch.feat.pushRemote", "https://github.com/bob/cart"}}, false},
		{"one of the default branch of a fork", nil, []any{other}, [][]string{
			{"checkout", "-q", "main"}, {"config", "branch.main.pushRemote", "https://github.com/bob/cart"},
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, "https://github.com/ann/cart")
			for _, args := range tt.setup {
				f.git(args...)
			}
			f.answer("find", findAnswer(tt.open, tt.over))
			f.answer("read", readAnswer(nil))
			pr, err := f.pr()
			if tt.ok && (err != nil || pr == nil) || !tt.ok && !errors.Is(err, ErrNoPR) {
				t.Errorf("got %+v, %v", pr, err)
			}
		})
	}
	t.Run("of a deleted repository with the commit that is here", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://github.com/ann/cart")
		gone := obj{"number": 5, "headRefOid": f.git("rev-parse", "HEAD"), "isCrossRepository": true, "headRepositoryOwner": nil, "headRepository": nil}
		f.answer("find", findAnswer(nil, []any{gone}))
		f.answer("read", readAnswer(nil))
		f.mustPR()
	})
	t.Run("one that was checked out by its number", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://github.com/ann/cart")
		f.git("config", "branch.feat.remote", "origin")
		f.git("config", "branch.feat.merge", "refs/pull/12/head")
		f.answer("read", readAnswer(nil))
		f.mustPR()
		if in := f.file("stdin.1"); !strings.Contains(in, `"number":12`) {
			t.Errorf("asked %s", in)
		}
	})
}

// TestGitHubOfAFork is for a clone that has only the fork as a remote.
func TestGitHubOfAFork(t *testing.T) {
	t.Parallel()
	mine, other := found(7, "ann", true), found(9, "bob", true)
	own := found(5, "ann", false)
	onDefault := lists("ann", nil, nil)
	onDefault["defaultBranchRef"] = obj{"name": "feat"}
	for _, tt := range []struct {
		name         string
		fork, parent obj
		in           string // where it is read from
		number       int
	}{
		{"open in the parent", lists("ann", nil, nil), lists("shop", []any{other, mine}, nil), "shop", 7},
		{"over in the parent", lists("ann", nil, nil), lists("shop", []any{other}, []any{other, mine}), "shop", 7},
		{"over in the parent, of the default branch", onDefault, lists("shop", nil, []any{mine}), "", 0},
		{"open in both", lists("ann", []any{own}, nil), lists("shop", []any{mine}, nil), "ann", 5},
		{"open in the parent and over in the fork", lists("ann", nil, []any{own}), lists("shop", []any{mine}, nil), "shop", 7},
		{"over in both", lists("ann", nil, []any{own}), lists("shop", nil, []any{mine}), "ann", 5},
		{"of another fork", lists("ann", nil, nil), lists("shop", []any{other}, nil), "", 0},
		{"of the parent itself", lists("ann", nil, nil), lists("shop", []any{found(8, "shop", false)}, nil), "", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, "https://github.com/ann/cart")
			f.answer("find", findAnswerIn(tt.fork, tt.parent))
			f.answer("read", readAnswer(nil))
			_, err := f.pr()
			if tt.number == 0 {
				if e, ok := errors.AsType[*NoPRError](err); !ok || e.Error() != "no pull request for this branch in ann/cart or shop/cart" {
					t.Errorf("got %v", err)
				}
				return
			}
			in := f.file("stdin.2")
			if err != nil || !strings.Contains(in, fmt.Sprintf(`"number":%d,"owner":"%s"`, tt.number, tt.in)) {
				t.Errorf("got %v, and asked %s", err, in)
			}
		})
	}
}

// TestGitHubManyOfOneName is for a name of a branch that many forks have.
func TestGitHubManyOfOneName(t *testing.T) {
	t.Parallel()
	full := func(next bool) obj {
		return obj{"pageInfo": obj{"hasNextPage": next, "endCursor": "z"}, "nodes": []any{found(9, "bob", true)}}
	}
	for _, tt := range []struct {
		name, list, states string
	}{{"open", "open", `"states":["OPEN"]`}, {"over", "over", `"states":["MERGED","CLOSED"]`}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, "https://github.com/ann/cart")
			all := lists("ann", nil, nil)
			all[tt.list] = full(true)
			f.answer("find", findAnswerIn(all, nil))
			f.answer("read", readAnswer(nil))
			more := full(false)
			more["nodes"] = []any{found(7, "ann", false)}
			f.answer("more", toJSON(obj{"data": obj{"repository": obj{"more": more}}}))
			f.mustPR()
			if in := f.file("stdin.2"); !strings.Contains(in, tt.states) || !strings.Contains(in, `"after":"z"`) {
				t.Errorf("asked %s", in)
			}

			f.answer("more", toJSON(obj{"data": obj{"repository": obj{"more": full(true)}}}))
			before := strings.Count(f.file("calls"), "== gh")
			if _, err := f.pr(); !errors.Is(err, ErrTooMany) || errors.Is(err, ErrNoPR) {
				t.Errorf("got %v", err)
			}
			if n := strings.Count(f.file("calls"), "== gh") - before; n != maxListPages {
				t.Errorf("gh ran %d times", n)
			}
		})
	}
	t.Run("one that is not shown", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://github.com/ann/cart")
		f.answer("find", findAnswer([]any{nil}, nil))
		if _, err := f.pr(); err == nil || errors.Is(err, ErrNoPR) {
			t.Errorf("got %v", err)
		}
	})
}

// TestPushedElsewhere is for a branch that is pushed to where the forge cannot
// tell of. Only the commit tells whether a pull request is of this branch.
func TestPushedElsewhere(t *testing.T) {
	t.Parallel()
	for program, remote := range remotes {
		t.Run(program, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, remote)
			f.git("config", "branch.feat.pushRemote", "/srv/cart.git")
			answer := func(commit string) {
				of := found(7, "ann", false)
				of["headRefOid"] = commit
				f.answer("find", findAnswer([]any{of}, nil))
				f.answer("read", readAnswer(nil))
				f.answer(mr+".opened", toJSON([]any{mergeRequest(obj{"sha": commit})}))
				f.answer(mr+".all", "[]")
				f.answer(mr+"_3", toJSON(mergeRequest(nil)))
				f.answer(mr+"_3_notes", "[]")
				f.answer("projects_shop%2Fweb%2Fcart", toJSON(obj{"id": 10, "default_branch": "main"}))
				f.answer("list.active", toJSON([]any{azurePull(obj{"lastMergeSourceCommit": obj{"commitId": commit}})}))
				f.answer("list.all", "[]")
				f.answer("show", toJSON(azurePull(nil)))
			}
			answer(strings.Repeat("b", 40))
			if pr, err := f.pr(); !errors.Is(err, ErrNoPR) {
				t.Errorf("one of another took its place: %+v, %v", pr, err)
			}
			answer(f.git("rev-parse", "HEAD"))
			f.mustPR()
		})
	}
}

// TestGitHubPartly is for an answer without a part, which gh takes for a
// failure of all of it.
func TestGitHubPartly(t *testing.T) {
	t.Parallel()
	f := gitHub(t, nil)
	answer := strings.TrimSuffix(readAnswer(obj{"commits": list(obj{"commit": obj{"oid": "x", "statusCheckRollup": nil}}), "reviewThreads": nil}), "}") +
		`,"errors":[{"message":"Resource not accessible","path":["repository","pullRequest","commits","nodes",0,"commit","statusCheckRollup"]}]}`
	f.answer("read.sh", "cat <<'EOF'\n"+answer+"\nEOF\necho 'gh: Resource not accessible' >&2; exit 1\n")
	pr := f.mustPR()
	if pr.Title.String() != "Add carts" || fmt.Sprint(pr.Unread) != "[threads checks]" {
		t.Errorf("got %s", show(pr))
	}
	if !strings.Contains(f.log.String(), "Resource not accessible") {
		t.Errorf("the reason is not in the log:\n%s", f.log)
	}
}

func TestGitHubChecks(t *testing.T) {
	t.Parallel()
	many := func(from, n int, conclusion string) []any {
		var out []any
		for i := range n {
			out = append(out, checkRun(fmt.Sprintf("c%03d", from+i), conclusion))
		}
		return out
	}
	short := func(pr *PR) string {
		s := fmt.Sprintf("%+v %d", pr.Tally, len(pr.Checks))
		for i, c := range pr.Checks {
			if i == 0 || i == len(pr.Checks)-1 || c.Result != pr.Checks[i-1].Result {
				s += fmt.Sprintf(" %s:%s", c.Name, c.Result)
			}
		}
		return s
	}
	page := func(total int, next bool, checks []any) string {
		return toJSON(obj{"data": obj{"repository": obj{"object": obj{"statusCheckRollup": rollup(total, next, checks...)}}}})
	}

	t.Run("a failure on the last page", func(t *testing.T) {
		t.Parallel()
		f := gitHub(t, obj{"commits": checksOf(250, true, many(0, 100, "SUCCESS")...)})
		f.answer("page.2", page(250, true, many(100, 100, "SKIPPED")))
		f.answer("page.3", page(250, false, append(many(200, 49, "SUCCESS"), checkRun("c249", "FAILURE"))))
		// After the pages of the pull request come those of its checks.
		f.answer("checks.sh", `[ -e "$D/2" ] && cat "$D/page.3" || cat "$D/page.2"; : > "$D/2"`)
		if got, want := short(f.mustPR()), "{Passed:149 Failed:1 Pending:0 Skipped:100 Unread:0} 100 c000:passed c249:failed"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
		if in := f.file("stdin.3"); !strings.Contains(in, `"after":"c"`) || !strings.Contains(in, `"commit":"aaaa`) {
			t.Errorf("asked %s", in)
		}
	})
	t.Run("more failures than there is room for", func(t *testing.T) {
		t.Parallel()
		pr := &PR{}
		var checks []Check
		for i := range 350 {
			checks = append(checks, Check{Name: line(fmt.Sprintf("c%03d", i)), Result: []Result{Passed, Pending, Failed, Skipped}[i/100]})
		}
		pr.setChecks(checks, 3)
		if got, want := short(pr), "{Passed:100 Failed:100 Pending:100 Skipped:50 Unread:3} 100 c200:failed c299:failed"; got != want || pr.Tally.Total() != 353 {
			t.Errorf("got %s, want %s", got, want)
		}
		pr = &PR{}
		pr.setChecks(checks[:250], 0)
		if got, want := short(pr), "{Passed:100 Failed:50 Pending:100 Skipped:0 Unread:0} 100 c100:pending c200:failed c249:failed"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})
	t.Run("a page that fails", func(t *testing.T) {
		t.Parallel()
		f := gitHub(t, obj{"commits": checksOf(250, true, many(0, 100, "SUCCESS")...)})
		pr := f.mustPR()
		if pr.Tally != (Tally{Passed: 100, Unread: 150}) || fmt.Sprint(pr.Unread) != "[checks]" {
			t.Errorf("got %+v, unread %v", pr.Tally, pr.Unread)
		}
	})
	t.Run("pages without end", func(t *testing.T) {
		t.Parallel()
		f := gitHub(t, obj{"commits": checksOf(5000, true, many(0, 100, "SUCCESS")...)})
		f.answer("checks", page(5000, true, many(0, 100, "SUCCESS")))
		if got := f.mustPR().Tally.Total(); got != 5000 {
			t.Errorf("got %d", got)
		}
		if n := strings.Count(f.file("calls"), "== gh"); n != 2+maxCheckPages-1 {
			t.Errorf("gh ran %d times", n)
		}
	})
	t.Run("a workflow that ran again", func(t *testing.T) {
		t.Parallel()
		run := func(event, conclusion string, hour int) obj {
			c := checkRun("test", conclusion)
			c["startedAt"] = stamp(hour)
			c["checkSuite"] = obj{"workflowRun": obj{"event": event, "workflow": obj{"name": "CI"}}}
			return c
		}
		waiting := run("push", "", 0)
		waiting["status"], waiting["startedAt"] = "QUEUED", nil
		app := checkRun("scan", "FAILURE")
		pr := gitHub(t, obj{"commits": checksOf(7, false,
			run("pull_request", "SUCCESS", 3), run("pull_request", "CANCELLED", 2), //nolint:misspell // so GitHub writes it
			run("push", "FAILURE", 1), waiting,
			app, checkRun("scan", "SUCCESS"),
		)}).mustPR()
		if pr.Tally != (Tally{Passed: 2, Failed: 1, Pending: 1, Unread: 1}) {
			t.Errorf("got %+v of %s", pr.Tally, show(pr))
		}
	})
}

func TestGitHubStates(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		state string
		draft bool
		want  State
	}{{"OPEN", false, Open}, {"OPEN", true, Draft}, {"MERGED", false, Merged}, {"CLOSED", true, Closed}} {
		if got := gitHubState(tt.state, tt.draft); got != tt.want {
			t.Errorf("%s, draft %v: got %s", tt.state, tt.draft, got)
		}
	}
	for s, want := range map[string]Result{
		"SUCCESS": Passed, "FAILURE": Failed, "ERROR": Failed, "CANCELLED": Failed, "TIMED_OUT": Failed, "ACTION_REQUIRED": Failed, //nolint:misspell // so GitHub writes it
		"STARTUP_FAILURE": Failed, "NEUTRAL": Skipped, "SKIPPED": Skipped, "PENDING": Pending, "EXPECTED": Pending, "STALE": Pending, "NEW": Pending, "": Pending,
	} {
		if got := gitHubResult(s); got != want {
			t.Errorf("%q: got %s, want %s", s, got, want)
		}
	}
}
