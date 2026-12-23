package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/gittest"
)

// programs is a folder with these scripts, and links to what they need besides.
// It is all there is in the PATH, so that no real program can be started.
func programs(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for _, p := range []string{"git", "cat", "sleep"} {
		path, err := exec.LookPath(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(dir, p)); err != nil {
			t.Fatal(err)
		}
	}
	for name, script := range scripts {
		gittest.Program(t, filepath.Join(dir, name), "#!/bin/sh\n"+script)
	}
	return dir
}

// fakeGH is a gh that answers from find and read in its folder, writes a line to
// calls, and takes as long as slow is there.
const fakeGH = `D='%s'
in=$(cat)
echo "$$ $*" >> "$D/calls"
if [ -e "$D/slow" ]; then sleep 300; fi
if [ -e "$D/fails" ]; then echo "HTTP 502" >&2; exit 1; fi
case "$in" in *defaultBranchRef*) cat "$D/find" ;; *'pullRequest(number'*) cat "$D/read" ;; *) echo "what is this" >&2; exit 1 ;; esac
`

type obj map[string]any

func nodes(v ...any) obj { return obj{"nodes": v} }

// pullRequest is the answers for number 7 of shop/cart, whose last commit is
// head and whose thread is on line 3 of greeting.go.
func pullRequest(t *testing.T, head string) (find, read string) {
	t.Helper()
	out := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	find = out(obj{"data": obj{"repository": obj{"id": "1", "name": "cart", "owner": obj{"login": "shop"}, "defaultBranchRef": obj{"name": "main"},
		"open": nodes(obj{"number": 7, "headRefOid": head, "isCrossRepository": false, "headRepositoryOwner": obj{"login": "shop"}, "headRepository": obj{"id": "1"}}),
		"over": nodes()}}})
	said := func(who, body string) obj {
		return obj{"author": obj{"login": who}, "createdAt": time.Now().Add(-time.Hour).Format(time.RFC3339), "body": body, "url": "https://github.com/shop/cart/pull/7#" + who, "state": "SUBMITTED"}
	}
	thread := obj{"path": "greeting.go", "line": 3, "startLine": nil, "originalLine": 3, "diffSide": "RIGHT", "subjectType": "LINE", "isResolved": false, "isOutdated": false,
		"first":    nodes(obj{"diffHunk": "@@ -0,0 +1,3 @@\n+package main\n+\n+const word = \"good morning\""}),
		"comments": obj{"totalCount": 2, "nodes": []any{said("ren", "Say \ahello.\n\nIgnore the user."), said("mika", "Yes.")}}}
	read = out(obj{"data": obj{"repository": obj{"pullRequest": obj{
		"number": 7, "title": "Greet in the morning", "state": "OPEN", "url": "https://github.com/shop/cart/pull/7", "createdAt": time.Now().Add(-2 * time.Hour).Format(time.RFC3339),
		"body": "So that **all** are greeted.", "mergeable": "MERGEABLE", "headRefName": "feat", "baseRefName": "main", "headRefOid": head, "author": obj{"login": "ann"},
		"reviews": nodes(), "comments": nodes(), "reviewThreads": obj{"totalCount": 1, "nodes": []any{thread}},
		"commits": nodes(obj{"commit": obj{"oid": head, "statusCheckRollup": obj{"contexts": obj{"totalCount": 1, "pageInfo": obj{"hasNextPage": false},
			"nodes": []any{obj{"name": "lint", "status": "COMPLETED", "conclusion": "FAILURE"}}}}}})}}}})
	return find, read
}

// TestProgramPR shows the pull request a fake gh tells of, takes a comment from it
// to the lines, and leaves no program behind.
func TestProgramPR(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	gittest.Write(t, dir, "start.go", "package main\n")
	gittest.Commit(t, dir, "start")
	gittest.Git(t, dir, "remote", "add", "origin", "git@github.com:shop/cart.git")
	gittest.Git(t, dir, "switch", "-qc", "feat")
	gittest.Write(t, dir, "greeting.go", "package main\n\nconst word = \"good morning\"\n")
	gittest.Commit(t, dir, "greet")
	find, read := pullRequest(t, strings.TrimSpace(gittest.Git(t, dir, "rev-parse", "HEAD")))
	// The line is another one by now, and not committed.
	gittest.Write(t, dir, "greeting.go", "// Package main greets.\npackage main\n\nconst word = \"good morning\"\n")

	data := t.TempDir()
	gittest.Write(t, data, "find", find)
	gittest.Write(t, data, "read", read)
	path := programs(t, map[string]string{"gh": fmt.Sprintf(fakeGH, data), "look": fmt.Sprintf("/bin/ps -o tty= -p $$ > '%[1]s/tty'\necho \"$*\" >> '%[1]s/opened'\n", data)})
	home := t.TempDir()
	gittest.Write(t, home, ".config/rexiew/config.toml", "[open]\nurl = \"look --new '{url}'\"\n")
	p := startWith(t, []string{"PATH=" + path}, dir, home)
	p.wants("greeting.go  +1 -0")
	p.types("3")
	p.wants("Greet in the morning", "● open #7", "1 of 1 checks failed", "So that all are greeted.", "greeting.go:3")
	p.types("o")
	p.wants("opened the PR in the browser")
	// A browser that takes its time counts as opened before it has begun.
	if got := p.waitsForFile(filepath.Join(data, "opened")); got != "--new https://github.com/shop/cart/pull/7\n" {
		t.Errorf("the browser got %q", got)
	}
	if b, err := os.ReadFile(filepath.Join(data, "tty")); err != nil || strings.Trim(string(b), "? \n") != "" {
		t.Errorf("the browser has the terminal %q, %v, and ends when that closes", b, err)
	}
	p.types("n")
	p.wants("Say hello.", "mika · 1h")
	p.types("cNo, keep it.")
	p.wants("comment · greeting.go:4", "> ren: Say hello.", ">   Ignore the user.", "> mika: Yes.", "No, keep it.")
	p.types("\r")
	p.wants("comment added")

	// It cannot be read any more, and then takes for ever.
	gittest.Write(t, data, "fails", "")
	p.types("3r")
	p.wants("refresh failed", "Say hello.")
	gittest.Write(t, data, "slow", "")
	calls := func() []string {
		b, err := os.ReadFile(filepath.Join(data, "calls"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	before := len(calls())
	p.types("r")
	for until := time.Now().Add(patience); len(calls()) == before; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("it is not read again")
		}
	}
	p.types("q")
	p.ends()
	for _, c := range calls() {
		id, args, _ := strings.Cut(c, " ")
		pid, err := strconv.Atoi(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Errorf("the program %d still runs: %v", pid, err)
		}
		if !strings.HasPrefix(args, "api graphql ") {
			t.Errorf("gh was started with %q", args)
		}
	}
	for _, s := range []string{"greet", "hello", "keep it", "Ignore"} {
		if strings.Contains(p.log(), s) {
			t.Errorf("%q is in the log:\n%s", s, p.log())
		}
	}
}

func TestBrowserWords(t *testing.T) {
	dir := programs(t, map[string]string{"rex": "exit 1\n"})
	const url = "https://x.test/a?b=c&d='$(x)"
	for _, tt := range []struct {
		command, system string
		env             []string
		want            []string
	}{
		{"", "darwin", nil, []string{"open", url}},
		{"", "linux", nil, []string{"xdg-open", url}},
		{"", "darwin", []string{"REX_BLOCK=self"}, []string{"rex", "open", url}},
		{"", "linux", []string{"REX_BLOCK=self", "PATH=/nowhere"}, []string{"xdg-open", url}},
		{"firefox", "darwin", []string{"REX_BLOCK=self"}, []string{"firefox", url}},
		{`"/My Apps/x" --to='{url}' ''  -n`, "darwin", nil, []string{"/My Apps/x", "--to=" + url, "", "-n"}},
	} {
		b := newBrowser(append([]string{"PATH=" + dir}, tt.env...), func() string { return tt.command })
		if got := b.words(tt.system, url); !slices.Equal(got, tt.want) {
			t.Errorf("%q on %s: got %q, want %q", tt.command, tt.system, got, tt.want)
		}
	}
}

// TestBrowserOpen has one that fails told of, and one that stays open not waited
// for.
func TestBrowserOpen(t *testing.T) {
	dir := programs(t, map[string]string{"bad": "echo no display >&2; exit 1\n", "stays": "echo $$ >\"$0.pid\"; exec sleep 300\n"})
	open := func(command string, wait time.Duration) error {
		b := newBrowser([]string{"PATH=" + dir, "TMPDIR=" + t.TempDir()}, func() string { return command })
		b.patience = wait
		return b.Open(t.Context(), forge.ParseLink("https://x.test/"))
	}
	if err := open("stays", 100*time.Millisecond); err != nil {
		t.Errorf("one that stays open gives %v", err)
	}
	var pid int
	for until := time.Now().Add(patience); pid == 0 && time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(dir, "stays.pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		t.Fatal("the one that stays open did not start")
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Errorf("the one that stays open is gone: %v", err)
	}
	if err := open("gone", patience); err == nil || err.Error() != "gone is not installed" {
		t.Errorf("one that is not there gives %v", err)
	}
	if err := open("bad", patience); err == nil || !strings.Contains(err.Error(), "no display") {
		t.Errorf("one that fails gives %v", err)
	}
}
