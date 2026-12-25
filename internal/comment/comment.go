// Package comment holds the review comments of a worktree: the rules of the
// set of them, where each is after its file changed, and the file they are
// kept in. It knows nothing of the screen, nor of who the comments go to.
//
// What a screen may call where it draws:
//
//   - Set and Page are plain memory. None of their methods waits, and they
//     belong to one goroutine.
//   - Follow computes, which can take long for large files. It touches nothing
//     but what it is given, so run it beside the screen.
//   - Every method of Store reads or writes files, and can wait for another
//     rexiew. Each gives one answer, as an event for the screen to take in.
//
// The package logs nothing, and its errors never have the text of a comment or
// of a file in them. Its types leave that text out when they are logged, but no
// type can do so from within an unexported field of another: do not log a
// value that has one of these inside.
package comment

import (
	"slices"
	"time"

	"github.com/babarot/rexiew/internal/diff"
)

// Scope is a way to look at the files.
type Scope string

// The scopes. In all but Commits, the new version is the file as it is now.
const (
	Uncommitted Scope = "uncommitted"
	Branch      Scope = "branch"
	LastTurn    Scope = "last-turn"
	Commits     Scope = "commits"
	Files       Scope = "files" // whole files, compared with nothing
)

// View is what a comment was written in: which versions were compared. Two
// views that are equal by == show the same lines.
type View struct {
	Scope Scope
	// Base is the branch compared with, in Branch only. It is its name: the
	// commit it is at may change.
	Base string
	// From and To are the oldest and the newest commit in Commits. In LastTurn
	// From is the snapshot the turn began with, which tells one turn from
	// another. They are empty in the others.
	From, To string
}

// Lines are lines of one version of a file, from 1, both ends included. The
// zero Lines are none.
type Lines struct{ Start, End int }

// None tells that there are no lines.
func (l Lines) None() bool { return l == Lines{} }

func (l Lines) has(n int) bool { return n != 0 && l.Start <= n && n <= l.End }

func (l Lines) with(n int) Lines {
	if l.None() {
		return Lines{n, n}
	}
	return Lines{min(l.Start, n), max(l.End, n)}
}

// Range is the lines a comment is about: New are those in the new version,
// changed or not, and Old the deleted ones.
type Range struct{ New, Old Lines }

// Code is the lines a comment is written on, with what it takes to find them
// again. It is never changed once made, so it can be shared.
type Code struct {
	View View
	Path string
	// From is what the file was called before, when the view showed it
	// renamed.
	From string
	// Rows are the lines as they were shown, without their endings. The
	// numbers can have gaps, where lines were folded away.
	Rows []diff.Row
	// Old and New are the whole versions of the file that Rows are from. One
	// that is not needed to follow the comment is left empty.
	Old, New string
}

// Range is the lines of c.
func (c *Code) Range() Range {
	var r Range
	for _, row := range c.Rows {
		if row.Kind == diff.Deleted {
			r.Old = r.Old.with(row.Old)
		} else {
			r.New = r.New.with(row.New)
		}
	}
	return r
}

// Now tells whether c is about lines of the file as it is now, whatever that
// is compared with. Lines of commits, and lines that were deleted, are only
// in the view they were seen in.
func (c *Code) Now() bool { return c.View.Scope != Commits && !c.Range().New.None() }

func (c *Code) equal(d *Code) bool {
	return c.View == d.View && c.Path == d.Path && c.From == d.From && c.Old == d.Old && c.New == d.New && slices.Equal(c.Rows, d.Rows)
}

// newCode is the code of rows. They are copied.
func newCode(v View, f File, rows []diff.Row) *Code {
	c := &Code{View: v, Path: f.Path, From: f.From, Rows: make([]diff.Row, len(rows))}
	for i, r := range rows {
		r.End = ""
		c.Rows[i] = r
	}
	if v.Scope == Commits { // they never change
		return c
	}
	r := c.Range()
	if !r.New.None() {
		c.New = f.New.Text
	}
	if !r.Old.None() {
		c.Old = f.Old.Text
	}
	return c
}

// Comment is a review comment. One without Sent was not sent yet.
type Comment struct {
	// ID is random, so that two rexiew never give the same one.
	ID   string
	Text string
	// Created is when it was written, and Updated when it was last rewritten.
	Created, Updated time.Time
	Code             *Code
	// Quote is the ID that what the comment quotes has elsewhere, such as a
	// thread of a pull request, and empty when it quotes nothing. It is there to
	// find the comment again, and not to quote the same twice.
	Quote string
	// Sent is nil until the comment is sent.
	Sent *Sent
}

func (c Comment) same(d Comment) bool {
	return c.Text == d.Text && c.Updated.Equal(d.Updated) && c.Created.Equal(d.Created)
}

// Place is where a comment is now.
type Place struct {
	Path string
	Range
	// Stale tells that the lines are not what they were: some were rewritten
	// or are gone. The comment is at what took their place.
	Stale bool
	// Gone tells that there is nothing to put the comment on: no file, or no
	// text in it. Path and Range are those it was written on then.
	Gone bool
	// Change is what became of the lines of a comment since it was sent, and
	// Unknown for one that was not.
	Change Change
}

// written is the place a comment is at until it is followed.
func (c *Code) written() Place { return Place{Path: c.Path, Range: c.Range()} }

// Item is a comment with where it is now.
type Item struct {
	Comment
	Place Place
}

// ShownIn tells whether the comment is to be seen in v, provided that v has
// its file. One about lines of the file as it is now is, in every view that
// has the file as it is now. Others are only where they were written.
func (i Item) ShownIn(v View) bool {
	if i.Place.Gone {
		return false
	}
	return i.Code.View == v || i.Code.Now() && v.Scope != Commits
}
