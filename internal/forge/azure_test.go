package forge

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
)

func azurePull(more obj) obj {
	v := obj{
		"pullRequestId": 9, "title": "Add carts", "status": "active", "isDraft": false, "creationDate": "2030-01-02T01:00:00.1234567Z",
		"description": "Cut", "sourceRefName": "refs/heads/feat", "targetRefName": "refs/heads/main", "mergeStatus": "succeeded",
		"createdBy": obj{"displayName": "Ann"}, "reviewers": []any{},
		"repository": obj{"name": "cart", "project": obj{"name": "web"}},
	}
	maps.Copy(v, more)
	return v
}

func TestAzure(t *testing.T) {
	t.Parallel()
	f := newFake(t, "https://ann:pass@dev.azure.com/shop/web/_git/cart")
	f.answer("list.active", toJSON([]any{azurePull(nil)}))
	f.answer("show", toJSON(azurePull(obj{"description": "All of it", "reviewers": []any{
		obj{"displayName": "Ren", "vote": -5}, obj{"displayName": "Bob", "vote": 0}, obj{"displayName": "Eve", "vote": 5},
	}})))
	pr := f.mustPR()
	same(t, show(pr), `
Azure DevOps 9 Add carts | open by Ann | feat to main | https://dev.azure.com/shop/web/_git/cart/pullrequest/9
"All of it" cut=false merge=1 "" unread=[checks threads comments]
review Ren "changes requested" ""
review Eve "approved" ""
`)
	if pr.Created.IsZero() {
		t.Error("there is no time")
	}
	same(t, f.file("calls"), `
== az in /
repos
pr
list
--project=web
--repository=cart
--source-branch=refs/heads/feat
--status=active
--top=100
--skip=0
--organization=https://dev.azure.com/shop
--detect=false
--output=json
== az in /
repos
pr
show
--id=9
--organization=https://dev.azure.com/shop
--detect=false
--output=json`)
}

func TestAzureWhichPR(t *testing.T) {
	t.Parallel()
	fork := azurePull(obj{"pullRequestId": 8, "forkSource": obj{"repository": obj{"name": "cart", "project": obj{"name": "ann"}}}})
	over := azurePull(obj{"status": "abandoned"})
	for _, tt := range []struct {
		name        string
		active, all []any
		setup       [][]string
		want        int
	}{
		{"an active one", []any{fork, azurePull(nil)}, nil, nil, 9},
		{"one that is over", nil, []any{fork, over}, nil, 9},
		{"none", nil, nil, nil, 0},
		{"of the fork it is pushed to", []any{azurePull(nil), fork}, nil,
			[][]string{{"config", "branch.feat.pushRemote", "https://dev.azure.com/shop/ann/_git/cart"}}, 8},
		{"one that is over of the default branch", nil, []any{over}, [][]string{
			{"update-ref", "refs/remotes/origin/feat", "HEAD"}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/feat"},
		}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, "https://dev.azure.com/shop/web/_git/cart")
			for _, args := range tt.setup {
				f.git(args...)
			}
			f.answer("list.active", toJSON(append([]any{}, tt.active...)))
			f.answer("list.all", toJSON(append([]any{}, tt.all...)))
			f.answer("show", toJSON(azurePull(nil)))
			_, err := f.pr()
			if tt.want == 0 && !errors.Is(err, ErrNoPR) || tt.want != 0 && err != nil {
				t.Fatalf("got the error %v", err)
			}
			if id := "--id=9"; tt.want == 9 && !strings.Contains(f.file("calls"), id) {
				t.Errorf("it did not show %s", id)
			}
			if tt.want == 8 && !strings.Contains(f.file("calls"), "--id=8") {
				t.Error("it did not show 8")
			}
		})
	}
}

func TestAzureManyOfOneName(t *testing.T) {
	t.Parallel()
	f := newFake(t, "https://dev.azure.com/shop/web/_git/cart")
	fork := azurePull(obj{"pullRequestId": 8, "forkSource": obj{"repository": obj{"name": "cart", "project": obj{"name": "ann"}}}})
	f.answer("full", toJSON(slices.Repeat([]any{fork}, 100)))
	f.answer("last", toJSON([]any{azurePull(nil)}))
	f.answer("list.active.sh", `case "$*" in *--skip=100*) cat "$D/last" ;; *) cat "$D/full" ;; esac`)
	f.answer("show", toJSON(azurePull(nil)))
	f.mustPR()
	f.answer("list.active.sh", `cat "$D/full"`)
	if _, err := f.pr(); !errors.Is(err, ErrTooMany) {
		t.Errorf("got %v", err)
	}
}

func TestAzureStates(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]State{"active": Open, "completed": Merged, "abandoned": Closed} {
		if got := azureState(s, false); got != want {
			t.Errorf("%s: got %s", s, got)
		}
	}
	if got := azureState("active", true); got != Draft {
		t.Errorf("a draft is %s", got)
	}
}
