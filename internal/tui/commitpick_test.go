package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/changes"
)

func TestCommitPicker(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			scoped(w)
			w.pickCommit()
			w.writes("in one commit", "on a commit")
			w.keys("G")
			w.want("in use", "●1", "merge")
			if !strings.Contains(w.cursorOf(), "8d0e4b7") {
				t.Errorf("the list is on %q, not on the commit in use", w.cursorOf())
			}
			golden(t, fmt.Sprintf("log-%d", width), w.text())
			w.keys("v", "k")
			golden(t, fmt.Sprintf("log-range-%d", width), w.text())
			if width > 50 {
				w.want("enter open 2", "j/k stretch", "v clear")
			}
			w.keys("esc") // the range first
			w.want("in use")
			w.keys("esc")
			w.wantNot("in use")
			w.inScope(oneCommit)

			w.keys("G", "v", "k", "enter")
			w.inScope(twoCommits)
			// It opens as it was left, and grows from there.
			w.keys("G", "j", "enter")
			w.inScope(changes.Commits{From: sha("b11f0c4"), To: sha("5c1a9e2")})
		})
	}
}

// TestCommitOfPR marks the last commit that the pull request has.
func TestCommitOfPR(t *testing.T) {
	t.Parallel()
	in(t, 124, 40, nil, func(w *world) {
		scoped(w)
		pr := shopPR()
		pr.HeadCommit = sha("b11f0c4")
		w.hub.has(pr)
		w.settle()
		w.keys("G")
		w.want("merge · pr ")
		if n := strings.Count(w.text(), "· pr "); n != 1 {
			t.Errorf("%d commits are marked", n)
		}
	})
}

func TestCommitMouse(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			scoped(w)
			w.keys("G")
			w.clickOn("8d0e4b7")
			w.want("commits")
			w.inScope(changes.Uncommitted{})
			w.clickOn("8d0e4b7")
			w.inScope(oneCommit)
			w.keys("G", "v")
			w.clickOn("5c1a9e2")
			w.clickOn("5c1a9e2")
			w.inScope(twoCommits)
		})
	}
}

// TestLastCommits has another title when the commits are not those of the
// branch alone.
func TestLastCommits(t *testing.T) {
	t.Parallel()
	in(t, 124, 20, nil, func(w *world) {
		w.refs.set(func() {
			w.refs.history.Since, w.refs.history.More, w.refs.branch = false, true, ""
			w.refs.history.Commits = slices.Concat(w.refs.history.Commits, w.refs.history.Commits, w.refs.history.Commits)
		})
		scoped(w)
		w.keys("G")
		w.want("the last commits (18+)", " more")
	})
}
