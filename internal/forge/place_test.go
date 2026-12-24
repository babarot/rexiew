package forge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

func TestPlace(t *testing.T) {
	t.Parallel()
	const origin = "git@github.com:ann/cart.git"
	for _, tt := range []struct {
		name  string
		setup [][]string
		want  string // the head, the branch there and the number
	}{
		{"never pushed", nil, "ann/cart feat 0"},
		{"pushed under its name", [][]string{
			{"update-ref", "refs/remotes/origin/feat", "HEAD"},
			{"config", "branch.feat.remote", "origin"}, {"config", "branch.feat.merge", "refs/heads/feat"},
		}, "ann/cart feat 0"},
		// Such a branch goes to one of its own name when it is pushed.
		{"made from another branch", [][]string{
			{"config", "branch.feat.remote", "origin"}, {"config", "branch.feat.merge", "refs/heads/main"},
		}, "ann/cart feat 0"},
		{"pushed under another name", [][]string{
			{"config", "push.default", "upstream"},
			{"config", "branch.feat.remote", "origin"}, {"config", "branch.feat.merge", "refs/heads/cart/feat"},
		}, "ann/cart cart/feat 0"},
		{"pushed by a refspec", [][]string{
			{"config", "remote.origin.push", "refs/heads/*:refs/heads/ann/*"},
		}, "ann/cart ann/feat 0"},
		{"pushed to a remote of its own", [][]string{
			{"remote", "add", "bob", "https://github.com/bob/cart"}, {"config", "branch.feat.pushRemote", "bob"},
		}, "bob/cart feat 0"},
		{"pushed to an address", [][]string{
			{"config", "branch.feat.pushRemote", "https://bob:pass@github.com/bob/cart.git"},
		}, "bob/cart feat 0"},
		{"pushed to another forge", [][]string{
			{"remote", "add", "bob", "https://gitlab.com/bob/cart"}, {"config", "branch.feat.pushRemote", "bob"},
		}, "away feat 0"},
		{"made from a local branch", [][]string{
			{"config", "branch.feat.remote", "."}, {"config", "branch.feat.merge", "refs/heads/main"},
		}, "ann/cart feat 0"},
		{"pushed to a remote that begins with a dash", [][]string{
			{"config", "branch.feat.pushRemote", "--upload-pack=touch x"},
		}, "away feat 0"},
		{"a pull request that was checked out", [][]string{
			{"config", "branch.feat.remote", "origin"}, {"config", "branch.feat.merge", "refs/pull/12/head"},
		}, "ann/cart feat 12"},
		{"one that was checked out from its address", [][]string{
			{"config", "branch.feat.remote", "https://github.com/Ann/cart.git"}, {"config", "branch.feat.merge", "refs/pull/12/head"},
		}, "Ann/cart feat 12"},
		{"one of another repository", [][]string{
			{"config", "branch.feat.remote", "https://github.com/bob/cart.git"}, {"config", "branch.feat.merge", "refs/pull/12/head"},
		}, "bob/cart feat 0"},
		{"an address that is written short", [][]string{
			{"config", "url.https://github.com/bob/.insteadOf", "bob:"}, {"config", "branch.feat.pushRemote", "bob:cart"},
		}, "bob/cart feat 0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, origin)
			for _, args := range tt.setup {
				f.git(args...)
			}
			p, err := f.Place(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			head := p.head.owner + "/" + p.head.name
			if p.away {
				head = "away"
			}
			if got := fmt.Sprintf("%s %s %d", head, p.name, p.number); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if p.Forge != GitHub || p.Branch.String() != "feat" || p.base != (repo{"github.com", "ann", "cart"}) || p.commit != f.git("rev-parse", "HEAD") {
				t.Errorf("got %+v", p)
			}
		})
	}
}

func TestPlaceOfAFork(t *testing.T) {
	t.Parallel()
	f := newFake(t, "git@github.com:ann/cart.git")
	f.git("remote", "add", "upstream", "https://github.com/shop/cart")
	f.git("remote", "add", "other", "https://github.com/bob/cart")
	p, err := f.Place(t.Context())
	if err != nil || p.base.owner != "shop" || p.head.owner != "ann" || p.remote != "upstream" {
		t.Errorf("got %+v, %v", p, err)
	}
}

func TestPlaceWithOnlyUpstream(t *testing.T) {
	t.Parallel()
	f := newFake(t, "https://github.com/shop/cart")
	f.git("remote", "rename", "origin", "upstream")
	if p, err := f.Place(t.Context()); err != nil || !p.fromBase() || p.remote != "upstream" {
		t.Errorf("got %+v, %v", p, err)
	}
}

func TestPlaceTellsWhatChanged(t *testing.T) {
	t.Parallel()
	f := newFake(t, "git@github.com:ann/cart.git")
	place := func() Place {
		t.Helper()
		p, err := f.Place(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := place()
	if place() != first {
		t.Error("the place changed by itself")
	}
	gittest.Commit(t, f.repo, "two")
	second := place()
	f.git("config", "push.default", "current")
	f.git("config", "branch.feat.remote", "origin")
	f.git("update-ref", "refs/remotes/origin/feat", "HEAD")
	third := place()
	if second == first || third == second {
		t.Error("a commit or a push was not seen")
	}
	if !first.SameBranch(second) || !second.SameBranch(third) {
		t.Error("a commit or a push made it another branch")
	}
	f.git("checkout", "-q", "main")
	if fourth := place(); fourth.SameBranch(third) {
		t.Error("another branch is the same")
	}
}

func TestNoPlace(t *testing.T) {
	t.Parallel()
	t.Run("no remote", func(t *testing.T) {
		t.Parallel()
		if _, err := newFake(t, "").Place(t.Context()); !errors.Is(err, ErrNoForge) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("a remote on no forge", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://ann:pass@git.example.com/shop/cart")
		_, err := f.Place(t.Context())
		if !errors.Is(err, ErrNoForge) || strings.Contains(err.Error()+f.log.String(), "pass") {
			t.Errorf("got %v", err)
		}
	})
	t.Run("no branch", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://github.com/shop/cart")
		f.git("checkout", "-q", "--detach")
		if _, err := f.Place(t.Context()); !errors.Is(err, ErrNoBranch) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("a branch with no commit", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://github.com/shop/cart")
		f.git("checkout", "-q", "--orphan", "new")
		if p, err := f.Place(t.Context()); err != nil || p.name != "new" || p.commit != "" {
			t.Errorf("got %+v, %v", p, err)
		}
	})
}

func TestUnpushed(t *testing.T) {
	t.Parallel()
	head := func(f *fake) string { return f.git("rev-parse", "HEAD") }
	t.Run("two commits", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://github.com/shop/cart")
		f.answer("find", findAnswer([]any{found(7, "shop", false)}, nil))
		f.answer("read", readAnswer(obj{"headRefOid": head(f)}))
		if pr := f.mustPR(); !pr.HeadHere || pr.Unpushed != 0 || !pr.UnpushedKnown {
			t.Errorf("at the same commit: %v %d", pr.HeadHere, pr.Unpushed)
		}
		gittest.Commit(t, f.repo, "two")
		gittest.Commit(t, f.repo, "three")
		if pr := f.mustPR(); !pr.HeadHere || pr.Unpushed != 2 {
			t.Errorf("two more: %v %d", pr.HeadHere, pr.Unpushed)
		}
	})
	t.Run("after a rebase", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://github.com/shop/cart")
		gittest.Commit(t, f.repo, "of the branch")
		f.answer("find", findAnswer([]any{found(7, "shop", false)}, nil))
		f.answer("read", readAnswer(obj{"headRefOid": head(f)}))
		f.git("checkout", "-q", "main")
		for _, m := range []string{"a", "b", "c"} {
			gittest.Commit(t, f.repo, m)
		}
		f.git("update-ref", "refs/remotes/origin/main", "HEAD")
		f.git("checkout", "-q", "-B", "feat")
		gittest.Commit(t, f.repo, "of the branch")
		if pr := f.mustPR(); pr.Unpushed != 1 {
			t.Errorf("got %d, want only the one of the branch", pr.Unpushed)
		}
	})
	t.Run("git that cannot count", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://github.com/shop/cart")
		// A commit whose parent is gone, as after a damage.
		gittest.Commit(t, f.repo, "two")
		parent := f.git("rev-parse", "HEAD")
		gittest.Commit(t, f.repo, "three")
		f.answer("find", findAnswer([]any{found(7, "shop", false)}, nil))
		f.answer("read", readAnswer(obj{"headRefOid": f.git("rev-parse", "main")}))
		if err := os.Remove(filepath.Join(f.repo, ".git", "objects", parent[:2], parent[2:])); err != nil {
			t.Fatal(err)
		}
		pr := f.mustPR()
		if !pr.HeadHere || pr.UnpushedKnown || !strings.Contains(f.log.String(), "cannot be compared") {
			t.Errorf("got %v %d %v, and the log %s", pr.HeadHere, pr.Unpushed, pr.UnpushedKnown, f.log)
		}
	})
	t.Run("a commit that is not here", func(t *testing.T) {
		t.Parallel()
		if pr := gitHub(t, nil).mustPR(); pr.HeadHere || pr.UnpushedKnown || pr.HeadCommit == "" {
			t.Errorf("got %v %q", pr.HeadHere, pr.HeadCommit)
		}
	})
	t.Run("a commit that is none", func(t *testing.T) {
		t.Parallel()
		if pr := gitHub(t, obj{"headRefOid": "--all"}).mustPR(); pr.HeadHere || pr.HeadCommit != "" {
			t.Errorf("got %v %q", pr.HeadHere, pr.HeadCommit)
		}
	})
}

// TestAzureDevOps has a service that is not read, as any other that is not
// known: no program is run for it.
func TestAzureDevOps(t *testing.T) {
	t.Parallel()
	f := newFake(t, "x")
	for _, url := range []string{
		"https://shop@dev.azure.com/shop/web/_git/cart",
		"https://dev.azure.com/shop/cart",
		"git@ssh.dev.azure.com:v3/shop/web/cart",
		"https://shop.visualstudio.com/web/_git/cart",
		"shop@vs-ssh.visualstudio.com:v3/shop/web/cart",
	} {
		f.git("remote", "set-url", "origin", url)
		p, err := f.Place(t.Context())
		if !errors.Is(err, ErrNoForge) {
			t.Errorf("%s: got %+v, %v", url, p, err)
		}
		if _, err := f.Read(t.Context(), p); !errors.Is(err, ErrNoForge) {
			t.Errorf("%s: it was read: %v", url, err)
		}
	}
	if calls := f.file("calls"); calls != "" {
		t.Errorf("ran %s", calls)
	}
}
