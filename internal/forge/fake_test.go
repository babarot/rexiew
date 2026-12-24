package forge

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

// fakeProgram stands for gh and glab. It answers from the files of its
// folder:
//
//	find, more, read,
//	teams, checks         gh, by the query
//	graphql               glab, for GraphQL
//	<path of the API>     glab, without the part after ? and with _ for /
//
// A file with .sh after the name is run instead. Each run writes its arguments
// to calls, one to a line, its stdin to stdin.<n>, and its environment to env.
const fakeProgram = `#!/bin/sh
D='%s'
in=$(cat)
n=1; while [ -e "$D/stdin.$n" ]; do n=$((n+1)); done; printf '%%s' "$in" > "$D/stdin.$n"
{ echo "== ${0##*/} in $PWD"; for a in "$@"; do printf '%%s\n' "$a"; done; } >> "$D/calls"
env > "$D/env"
case "${0##*/} $1 $2" in
"gh api graphql")
	case "$in" in *defaultBranchRef*) k=find ;; *"more: pull"*) k=more ;; *combinedSlug*) k=teams ;; *'pullRequest(number'*) k=read ;; *) k=checks ;; esac ;;
"glab api "*)
	for k in "$@"; do :; done; case "$k" in *state=*) k="${k%%%%\?*}.${k##*state=}" ;; esac
	k=$(printf '%%s' "${k%%%%\?*}" | tr / _)
	case "$*" in *" graphql "*) k=graphql ;; esac ;;
esac
if [ -e "$D/$k.sh" ]; then . "$D/$k.sh"; exit; fi
[ -e "$D/$k" ] || { echo "no answer for $k" >&2; exit 1; }
cat "$D/$k"
`

// fake is a Client with fakes of the programs, for a repository in repo.
type fake struct {
	*Client
	t         *testing.T
	dir, repo string
	log       *strings.Builder
}

// newFake makes a repository with one commit on the branch feat and the remote
// origin, which is none when empty.
func newFake(t *testing.T, origin string, programs ...string) *fake {
	t.Helper()
	f := &fake{t: t, dir: t.TempDir(), repo: filepath.Join(t.TempDir(), "repo"), log: &strings.Builder{}}
	if programs == nil {
		programs = []string{gh, glab}
	}
	bin := filepath.Join(f.dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range programs {
		gittest.Program(t, filepath.Join(bin, p), fmt.Sprintf(fakeProgram, f.dir))
	}
	// The real programs may be in any folder of the PATH, so that has no other
	// one, and what is needed besides comes by a link.
	env := gittest.Env(t)
	for _, p := range []string{"git", "cat", "env", "head", "sleep", "touch", "tr", "yes"} {
		path, err := run.LookPath(env, p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, p)); err != nil {
			t.Fatal(err)
		}
	}
	env = append(env, "PATH="+bin)
	gittest.Init(t, f.repo)
	f.git("commit", "-q", "--allow-empty", "-m", "one")
	// Written by hand, as each run of git takes its time.
	inGit := func(name string) string { return filepath.Join(f.repo, ".git", name) }
	head, err := os.ReadFile(inGit("refs/heads/main"))
	if err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(inGit("config"))
	if err != nil {
		t.Fatal(err)
	}
	if origin != "" {
		config = fmt.Appendf(config, "[remote \"origin\"]\n\turl = %s\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n", origin)
	}
	for name, content := range map[string][]byte{"HEAD": []byte("ref: refs/heads/feat\n"), "refs/heads/feat": head, "config": config} {
		if err := os.WriteFile(inGit(name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.Client = New(env, slog.New(slog.NewTextHandler(f.log, nil)), f.repo, func() Hosts { return Hosts{} })
	return f
}

func (f *fake) git(args ...string) string {
	f.t.Helper()
	return strings.TrimSpace(gittest.Git(f.t, f.repo, args...))
}

func (f *fake) answer(name, content string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fake) file(name string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil && !os.IsNotExist(err) {
		f.t.Fatal(err)
	}
	return string(b)
}

func (f *fake) env(more ...string) {
	f.Client.env = append(append(xdg.Env{}, f.Client.env...), more...)
}

// pr reads the pull request of the branch.
func (f *fake) pr() (*PR, error) {
	f.t.Helper()
	p, err := f.Place(f.t.Context())
	if err != nil {
		f.t.Fatalf("the place: %v", err)
	}
	return f.Read(f.t.Context(), p)
}

func (f *fake) mustPR() *PR {
	f.t.Helper()
	pr, err := f.pr()
	if err != nil {
		f.t.Fatalf("got the error %v", err)
	}
	return pr
}

type obj map[string]any

func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func list(v ...any) obj { return obj{"nodes": v} }

// found is a pull request as the list of GitHub has it.
// fork is that it is from another repository.
func found(number int, owner string, fork bool) obj {
	return obj{"number": number, "headRefOid": "", "isCrossRepository": fork, "headRepositoryOwner": obj{"login": owner}, "headRepository": obj{"id": "id of " + owner}}
}

func findAnswer(open, over []any) string { return findAnswerIn(lists("ann", open, over), nil) }

// findAnswerIn is the answer for a repository and the one it is a fork of.
func findAnswerIn(repo, parent obj) string {
	if parent != nil {
		repo["parent"] = parent
	}
	return toJSON(obj{"data": obj{"repository": repo}})
}

func lists(owner string, open, over []any) obj {
	return obj{
		"id": "id of " + owner, "name": "cart", "owner": obj{"login": owner},
		"defaultBranchRef": obj{"name": "main"}, "open": list(open...), "over": list(over...),
	}
}

// readAnswer is a pull request with the fields of more in place of those here.
func readAnswer(more obj) string {
	pr := obj{
		"number": 7, "title": "Add carts", "state": "OPEN", "isDraft": false, "url": "https://github.com/shop/cart/pull/7",
		"createdAt": "2030-01-02T03:04:05Z", "body": "Adds **carts**.\r\n", "mergeable": "MERGEABLE",
		"reviewDecision": nil, "headRefName": "feat", "baseRefName": "main", "headRefOid": strings.Repeat("a", 40),
		"author": obj{"login": "ann"}, "reviews": list(), "comments": list(), "reviewThreads": list(), "commits": checksOf(0, false),
		"assignees": list(), "labels": list(), "milestone": nil, "closingIssuesReferences": list(), "reviewRequests": list(),
		"latestOpinionatedReviews": list(),
	}
	maps.Copy(pr, more)
	return toJSON(obj{"data": obj{"repository": obj{"nameWithOwner": "shop/cart", "pullRequest": pr}}})
}

func rollup(total int, next bool, checks ...any) obj {
	return obj{"contexts": obj{"totalCount": total, "pageInfo": obj{"hasNextPage": next, "endCursor": "c"}, "nodes": checks}}
}

func checksOf(total int, next bool, checks ...any) obj {
	return list(obj{"commit": obj{"oid": strings.Repeat("a", 40), "statusCheckRollup": rollup(total, next, checks...)}})
}

func checkRun(name, conclusion string) obj {
	return obj{"name": name, "status": "COMPLETED", "conclusion": conclusion}
}

// gitHub is a fake with the pull request 7 on GitHub, with more as for
// readAnswer.
func gitHub(t *testing.T, more obj) *fake {
	t.Helper()
	f := newFake(t, "git@github.com:shop/cart.git")
	f.answer("find", findAnswer([]any{found(7, "Shop", false)}, nil))
	f.answer("read", readAnswer(more))
	return f
}

func date(hour int) time.Time { return time.Date(2030, 1, 2, hour, 0, 0, 0, time.UTC) }
func stamp(hour int) string   { return date(hour).Format(time.RFC3339) }

// show is a PR in short, for comparing.
func show(pr *PR) string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("%s %d %s | %s by %s | %s to %s | %s", pr.Forge, pr.Number, pr.Title, pr.State, pr.Author, pr.Head, pr.Base, pr.URL)
	p("%q cut=%v merge=%d %q unread=%v", pr.Body.Text, pr.Body.Cut, pr.Merge, pr.Decision, pr.Unread)
	for _, r := range pr.Reviews {
		p("review %s %q %q", r.Author, r.Says, r.Body.Text)
	}
	for _, c := range pr.Checks {
		took, _ := c.Took(date(12))
		p("check %s %s/%s %s %q %s", c.Result, c.Workflow, c.Name, took, c.Summary.Text, c.URL)
	}
	if pr.More != (More{}) {
		p("and %+v", pr.More)
	}
	if pr.Tally != (Tally{}) {
		p("%+v", pr.Tally)
	}
	for _, t := range pr.Threads {
		p("thread %s:%d-%d removed=%v outdated=%v resolved=%v online=%v more=%d", t.Path, t.Start, t.Line, t.Removed, t.Outdated, t.Resolved, t.OnLine(), t.More)
		for _, c := range t.Code {
			p("  %c%s", c.Mark, c.Text)
		}
		for _, c := range t.Comments {
			p("  %s %d: %s %s", c.Author, c.Created.Hour(), strings.TrimSpace(c.Body.Text.String()), c.URL)
		}
	}
	for _, c := range pr.Comments {
		p("comment %s %d: %s %s hidden=%v", c.Author, c.Created.Hour(), strings.TrimSpace(c.Body.Text.String()), c.URL, c.Hidden)
	}
	return b.String()
}

func same(t *testing.T, got, want string) {
	t.Helper()
	if got = strings.TrimSpace(got); got != strings.TrimSpace(want) {
		t.Errorf("got\n%s\nwant\n%s", got, strings.TrimSpace(want))
	}
}
