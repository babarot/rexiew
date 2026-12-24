package tui

import (
	"context"
	"fmt"
	"image/color"
	"io/fs"
	"strings"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
)

// hub is a forge with at most one pull request, and the browser.
type hub struct {
	wait func() time.Duration

	mu       sync.Mutex
	at       forge.Place
	placeErr error
	pr       *forge.PR
	err      error
	// commits are the files of each commit, by its ID and their path.
	commits map[string]map[string]string
	poked   chan struct{} // holds one when a ref changed

	reads, now, most int
	opened           []string
	fails            error // of the browser
}

func newHub(wait func() time.Duration) *hub {
	h := &hub{wait: wait, placeErr: forge.ErrNoForge, commits: map[string]map[string]string{}, poked: make(chan struct{}, 1)}
	h.poked <- struct{}{}
	return h
}

// set changes something, and tells of it with refs as a commit does.
func (h *hub) set(refs bool, change func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	change()
	if refs {
		select {
		case h.poked <- struct{}{}:
		default:
		}
	}
}

func (h *hub) Changed(ctx context.Context) error {
	select {
	case <-h.poked:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// takes lets the time of one call pass.
func (h *hub) takes(ctx context.Context) error {
	select {
	case <-time.After(h.wait()):
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (h *hub) Place(ctx context.Context) (forge.Place, error) {
	if err := h.takes(ctx); err != nil {
		return forge.Place{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.at, h.placeErr
}

func (h *hub) Read(ctx context.Context, _ forge.Place) (*forge.PR, error) {
	h.mu.Lock()
	h.reads++
	h.now++
	h.most = max(h.most, h.now)
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.now--
		h.mu.Unlock()
	}()
	if err := h.takes(ctx); err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err != nil {
		return nil, h.err
	}
	pr := *h.pr // each reading makes a new one
	return &pr, nil
}

func (h *hub) FileAt(ctx context.Context, commit, path string) (git.Content, git.Skip, error) {
	if err := h.takes(ctx); err != nil {
		return git.Content{}, git.NotSkipped, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.commits[commit][path]
	if !ok {
		return git.Content{}, git.NotSkipped, fs.ErrNotExist
	}
	return git.Content{Text: s}, git.NotSkipped, nil
}

func (h *hub) Open(_ context.Context, url forge.Link) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fails != nil {
		return h.fails
	}
	h.opened = append(h.opened, url.String())
	return nil
}

// has gives the branch feat this pull request.
func (h *hub) has(pr *forge.PR) {
	h.set(true, func() {
		h.at, h.placeErr = forge.Place{Forge: forge.GitHub, Branch: text.Const("feat")}, nil
		h.pr, h.err = pr, nil
	})
}

const headCommit = "1111111111111111111111111111111111111111"

func messageOf(s string) forge.Body { return forge.Body{Text: text.Clean(s)} }

func address(s string) forge.Link { return forge.ParseLink("https://github.com/o/shop/pull/42" + s) }

// said is a comment that was written some minutes ago.
func saidBy(who string, minutes int, words, at string) forge.Comment {
	return forge.Comment{Author: text.Clean(who).Line(), Created: time.Now().Add(-time.Duration(minutes) * time.Minute), Body: messageOf(words), URL: address(at)}
}

func person(name string) forge.Person {
	return forge.Person{Name: text.Clean(name).Line(), URL: forge.ParseLink("https://github.com/" + name)}
}

// prName is the item of the pull request that is chosen, in a few words.
func (w *world) prName() string {
	i, ok := w.m.pr.pane.Chosen()
	switch {
	case !ok:
		return ""
	case i.Thread != nil:
		name := i.Thread.Path.Slash()
		name = name[strings.LastIndexByte(name, '/')+1:]
		if i.Thread.Line > 0 {
			name += fmt.Sprintf(":%d", i.Thread.Line)
		}
		return name
	case i.Check != nil:
		return i.Check.Name.String()
	case i.Comment != nil:
		return i.Comment.Author.String()
	case i.Review != nil:
		return i.Review.Author.String()
	}
	return "description"
}

// shopPR is a pull request of shop with something of everything. It has to be
// made within the bubble, as it tells times.
func shopPR() *forge.PR {
	ago := func(minutes int) time.Time { return time.Now().Add(-time.Duration(minutes) * time.Minute) }
	check := func(name string, r forge.Result, took time.Duration) forge.Check {
		return forge.Check{Name: text.Clean(name).Line(), Workflow: text.Const("ci"), Result: r, Started: ago(10), Finished: ago(10).Add(took), URL: address("/checks/" + name)}
	}
	lint := check("lint", forge.Failed, 41*time.Second)
	lint.Summary = messageOf("cart/cart.go:31:3: ineffectual assignment to **sum**")
	pr := &forge.PR{
		Forge: forge.GitHub, Number: 42, Title: text.Const("Add Remove to the cart"), State: forge.Open, URL: address(""),
		Author: text.Const("ken"), Head: text.Const("feat"), Base: text.Const("main"), Created: ago(180),
		Body:  messageOf("Adds `Remove`, which the page of the cart needs.\n\n- takes the SKU\n- tells whether it was there\n\n<details><summary>How it was tested</summary>\n\nBy hand, with an empty cart.\n\n</details>\n"),
		Merge: forge.MergeConflicts,
		Checks: []forge.Check{lint, {Name: text.Const("e2e"), Result: forge.Pending, Started: ago(2)},
			check("build", forge.Passed, 12*time.Second), check("test", forge.Passed, 95*time.Second), check("docs", forge.Skipped, 0)},
		Tally:   forge.Tally{Failed: 1, Pending: 1, Passed: 2, Skipped: 1},
		Reviews: []forge.Review{{Author: text.Const("mika"), Says: forge.ChangesRequested, Created: ago(30), Body: messageOf("Close, but see the comment on the sum."), URL: address("#review")}},
		Threads: []forge.Thread{
			{Path: forge.ParsePath("cart/cart.go"), Start: 31, Line: 31, Code: []forge.Code{{Mark: ' ', Text: text.Code("	for _, it := range c.items {")}, {Mark: '+', Text: text.Code("		sum += it.Price * it.Qty")}},
				Comments: []forge.Comment{saidBy("ren", 40, "This can overflow.\n\nUse a wider type?", "#r1"), saidBy("mika", 35, "I agree.", "#r2")}},
			{Path: forge.ParsePath("go.mod"), Start: 1, Line: 1, Outdated: true, Comments: []forge.Comment{saidBy("ren", 60, "Why this name?", "#r3")}},
			{Path: forge.ParsePath("README.md"), Comments: []forge.Comment{saidBy("ken", 90, "Is this file still true?", "#r4")}},
			{Path: forge.ParsePath("cart/cart_test.go"), Start: 3, Line: 5, Resolved: true, Comments: []forge.Comment{saidBy("ren", 100, "Name the cases.", "#r5")}},
		},
		Comments:   []forge.Comment{saidBy("aoi", 50, "日本語でもよいですか。", "#c1")},
		HeadCommit: headCommit, HeadHere: true, Unpushed: 2, UnpushedKnown: true,
		Info: forge.Info{Updated: ago(30),
			Reviewers: []forge.Reviewer{{Person: person("mika"), Says: forge.ChangesRequested}, {Person: person("sora"), Says: forge.Approved},
				{Person: person("aoi")}, {Person: person("shop/web"), Waiting: true}},
			Assignees: []forge.Person{person("ken")},
			Labels: []forge.Label{{Name: text.Const("feature"), Color: color.RGBA{0xa2, 0xee, 0xef, 0xff}}, {Name: text.Const("cart"), Color: color.RGBA{0x70, 0x57, 0xff, 0xff}},
				{Name: text.Const("needs docs"), Color: color.RGBA{0xfb, 0xca, 0x04, 0xff}}},
			Milestone: forge.Milestone{Title: text.Const("v1.2"), Due: time.Now().AddDate(0, 0, 8), URL: forge.ParseLink("https://github.com/o/shop/milestone/3")},
			Closes:    []forge.Issue{{Name: text.Const("#38"), Title: text.Const("Items cannot be removed"), URL: forge.ParseLink("https://github.com/o/shop/issues/38")}},
			Size:      forge.Size{Files: 5, Added: 84, Deleted: 12, Commits: 6},
		},
	}
	return pr
}

// openPR has the changes of shop and the pull request of it on the screen, with
// the branch pushed as it is.
func (w *world) openPR(pr *forge.PR) {
	w.t.Helper()
	w.hub.commits[headCommit] = map[string]string{"cart/cart.go": newCart, "cart/cart_test.go": numbered("test", 14), "plain.txt": numbered("plain", 9)}
	w.tree.mu.Lock()
	w.tree.files["cart/cart.go"], w.tree.files["cart/cart_test.go"], w.tree.files["plain.txt"] = newCart, numbered("test", 14), numbered("plain", 9)
	w.tree.mu.Unlock()
	w.files(shop()...)
	w.hub.has(pr)
	w.settle()
	w.keys("3")
}
