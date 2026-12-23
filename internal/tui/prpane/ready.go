package prpane

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/text"
)

// Ready is a pull request made ready to draw. It is not changed once it is made.
type Ready struct {
	PR *forge.PR
	// items are in the order of the list.
	items []Item
	texts map[text.Prose]*parsed
}

// parsed is a text split into blocks, with the colors of the code in each. A nil
// doc is a text that is shown as it was written.
type parsed struct {
	doc  *markdown.Doc
	code [][]highlight.Lines // by block, and by piece of code in it
}

// Colorer finds the colors of a piece of code. It can give nil.
type Colorer func(ctx context.Context, lang, code string) highlight.Lines

const (
	// parsers is how many texts are split at the same time.
	parsers = 4
	// enough is how long all texts may take. What is not done by then is shown
	// as it was written: a pull request with texts made to be hard is still to be
	// read.
	enough = 5 * time.Second
)

// Prepare makes a pull request ready to draw, which can take a while. Texts that
// before has are taken from there, as most stay what they were. before and color
// can be nil. The error is the cause of the end of ctx.
func Prepare(ctx context.Context, pr *forge.PR, before *Ready, color Colorer) (*Ready, error) {
	r := &Ready{PR: pr, items: itemsOf(pr), texts: map[text.Prose]*parsed{}}
	var todo []text.Prose
	for _, t := range textsOf(pr) {
		if _, ok := r.texts[t]; ok || t == (text.Prose{}) {
			continue
		}
		if before != nil {
			if p := before.texts[t]; p != nil && p.doc != nil {
				r.texts[t] = p
				continue
			}
		}
		r.texts[t] = &parsed{}
		todo = append(todo, t)
	}
	within, done := context.WithTimeout(ctx, enough)
	defer done()
	next := make(chan text.Prose)
	var wg sync.WaitGroup
	for range min(parsers, len(todo)) {
		wg.Go(func() {
			for t := range next {
				r.texts[t].fill(within, t, color)
			}
		})
	}
	for _, t := range todo {
		next <- t
	}
	close(next)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return r, nil
}

func (p *parsed) fill(ctx context.Context, t text.Prose, color Colorer) {
	doc, err := markdown.ParseMessage(ctx, t)
	if err != nil {
		return
	}
	code := make([][]highlight.Lines, len(doc.Blocks))
	for i, b := range doc.Blocks {
		for _, c := range b.Code {
			var l highlight.Lines
			if color != nil && ctx.Err() == nil {
				l = color(ctx, c.Lang, c.Text)
			}
			code[i] = append(code[i], l)
		}
	}
	p.doc, p.code = doc, code
}

func textsOf(pr *forge.PR) []text.Prose {
	out := []text.Prose{pr.Body.Text}
	for _, c := range pr.Checks {
		out = append(out, c.Summary.Text)
	}
	for _, r := range pr.Reviews {
		out = append(out, r.Body.Text)
	}
	for _, c := range pr.Comments {
		out = append(out, c.Body.Text)
	}
	for _, t := range pr.Threads {
		for _, c := range t.Comments {
			out = append(out, c.Body.Text)
		}
	}
	return out
}

// Kind is what an Item is.
type Kind uint8

const (
	Description Kind = iota
	Check
	Thread  // a comment on a file, with the answers
	Comment // a comment on the whole
	Review  // what a reviewer said of the whole
)

// Item is a part of the pull request that can be chosen. Of the pointers the one
// of its kind is set.
type Item struct {
	// ID stays the same when the pull request is read again.
	ID   string
	Kind Kind

	Check   *forge.Check
	Thread  *forge.Thread
	Comment *forge.Comment
	Review  *forge.Review
}

// said reports whether i is something that somebody said.
func (i Item) said() bool { return i.Kind == Thread || i.Kind == Comment || i.Kind == Review }

// URL is where i is on the web, and the zero Link when that is not known.
func (i Item) URL() forge.Link {
	switch i.Kind {
	case Check:
		return i.Check.URL
	case Thread:
		return i.Thread.Comments[0].URL
	case Comment:
		return i.Comment.URL
	case Review:
		return i.Review.URL
	}
	return forge.Link{}
}

func (i Item) created() time.Time {
	switch i.Kind {
	case Thread:
		return i.Thread.Comments[0].Created
	case Comment:
		return i.Comment.Created
	case Review:
		return i.Review.Created
	}
	return time.Time{}
}

// itemsOf is what there is to choose, in the order of the list: the description,
// the checks that need a look, the others, what was said and is open, and what is
// resolved.
func itemsOf(pr *forge.PR) []Item {
	out := []Item{{ID: "description", Kind: Description}}
	for _, want := range []func(forge.Result) bool{
		func(r forge.Result) bool { return r == forge.Failed },
		pending,
		done,
	} {
		for i := range pr.Checks {
			if c := &pr.Checks[i]; want(c.Result) {
				id := "check " + c.Workflow.String() + "\n" + c.Name.String()
				out = append(out, Item{ID: id, Kind: Check, Check: c})
			}
		}
	}
	var said []Item
	for i := range pr.Threads {
		t := &pr.Threads[i]
		first := t.Comments[0]
		id := fmt.Sprintf("%s:%d %s %s", t.Path.Slash(), t.Line, first.Author, first.Created)
		said = append(said, Item{ID: idOf("thread ", first.URL, id), Kind: Thread, Thread: t})
	}
	for i := range pr.Comments {
		c := &pr.Comments[i]
		said = append(said, Item{ID: idOf("comment ", c.URL, fmt.Sprintf("%s %s", c.Author, c.Created)), Kind: Comment, Comment: c})
	}
	for i := range pr.Reviews {
		r := &pr.Reviews[i]
		said = append(said, Item{ID: idOf("review ", r.URL, fmt.Sprintf("%s %s", r.Author, r.Created)), Kind: Review, Review: r})
	}
	slices.SortStableFunc(said, func(a, b Item) int { return b.created().Compare(a.created()) })
	for _, resolved := range []bool{false, true} {
		for _, i := range said {
			if (i.Kind == Thread && i.Thread.Resolved) == resolved {
				out = append(out, i)
			}
		}
	}
	seen := map[string]int{}
	for i := range out {
		id := out[i].ID
		if seen[id]++; seen[id] > 1 { // checks can have one name, and a forge tell the same twice
			out[i].ID = fmt.Sprintf("%s #%d", id, seen[id])
		}
	}
	return out
}

func idOf(kind string, url forge.Link, other string) string {
	if s := url.String(); s != "" {
		return kind + s
	}
	return kind + other
}

func done(r forge.Result) bool { return r == forge.Passed || r == forge.Skipped }

func pending(r forge.Result) bool { return r != forge.Failed && !done(r) }
