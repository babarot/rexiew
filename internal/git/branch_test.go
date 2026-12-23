package git

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

var dates = regexp.MustCompile(`(?m)> \d+ [+-]\d{4}$`)

// ref points a ref at a copy of the commit checked out, made sec seconds after
// a fixed time.
func ref(t *testing.T, dir, name string, sec int) {
	t.Helper()
	raw := gittest.Git(t, dir, "cat-file", "commit", "HEAD")
	raw = dates.ReplaceAllString(raw, fmt.Sprintf("> %d +0000", 1_700_000_000+sec))
	id := strings.TrimSpace(gittest.GitInput(t, dir, raw, "hash-object", "-w", "-t", "commit", "--stdin"))
	gittest.Git(t, dir, "update-ref", name, id)
}

func branchNames(t *testing.T, r *Repo) []string {
	t.Helper()
	bs, err := r.Branches(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range bs {
		name := b.Name
		if b.Current {
			name += "*"
		}
		out = append(out, name)
	}
	return out
}

func TestBranches(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	for name, sec := range map[string]int{
		"refs/heads/main": 10, "refs/heads/feat": 20, "refs/remotes/origin/main": 30, "refs/heads/-x": 40,
		"refs/remotes/origin/feat/日本語-é": 50, "refs/remotes/upstream/main": 60, "refs/tags/v1": 70,
	} {
		ref(t, dir, name, sec)
	}
	gittest.Git(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	got := branchNames(t, r)
	if want := []string{"origin/feat/日本語-é", "-x", "origin/main", "feat*"}; !slices.Equal(got, want) {
		t.Fatalf("Branches = %q, want %q", got, want)
	}
	bs, _ := r.Branches(t.Context())
	if got := bs[2].Time.Unix(); got != 1_700_000_030 {
		t.Errorf("the time of origin/main is %d", got)
	}
	gittest.Git(t, dir, "checkout", "-q", "--detach")
	if got := branchNames(t, r); strings.Contains(strings.Join(got, " "), "*") {
		t.Errorf("one is marked while none is checked out: %q", got)
	}
}

func TestBranchesOfOrigin(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	ref(t, dir, "refs/heads/main", 1)
	ref(t, dir, "refs/remotes/origin/feat", 2)
	if got := branchNames(t, r); !slices.Equal(got, []string{"origin/feat*", "main"}) {
		t.Errorf("Branches = %q, want the branch checked out as origin has it", got)
	}
}

func TestNoBranches(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	r := open(t, dir)
	if got := branchNames(t, r); got != nil {
		t.Errorf("Branches = %q before the first commit", got)
	}
	if got, err := r.CurrentBranch(t.Context()); got != "main" || err != nil {
		t.Errorf("CurrentBranch = %q, %v", got, err)
	}
	if got, err := r.DefaultBase(t.Context()); got != "HEAD" || err != nil {
		t.Errorf("DefaultBase = %q, %v", got, err)
	}
}

func TestDefaultBase(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	want := func(want string) {
		t.Helper()
		if got, err := r.DefaultBase(t.Context()); got != want || err != nil {
			t.Errorf("DefaultBase = %q, %v; want %q", got, err, want)
		}
	}
	want("main")
	ref(t, dir, "refs/remotes/origin/develop", 1)
	gittest.Git(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")
	want("origin/develop")
	gittest.Git(t, dir, "update-ref", "-d", "refs/remotes/origin/develop")
	want("main") // origin/HEAD leads to nothing now
	gittest.Git(t, dir, "branch", "-m", "main", "trunk")
	want("trunk")
	ref(t, dir, "refs/heads/master", 1)
	want("master")
	gittest.Git(t, dir, "branch", "-D", "trunk", "master")
	ref(t, dir, "refs/remotes/origin/master", 1)
	want("origin/master")
	gittest.Git(t, dir, "update-ref", "-d", "refs/remotes/origin/master")
	want("HEAD")
}
