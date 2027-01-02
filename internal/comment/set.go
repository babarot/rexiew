package comment

import (
	"cmp"
	"crypto/rand"
	"maps"
	"slices"
	"strings"
	"time"
)

// Set is the comments of a worktree that were not sent yet, or in a Set of
// their own those that were. None of its methods waits. It is for one goroutine.
//
// What the user does changes the Set at once. Unsaved then gives it to
// Store.Save, and Take brings in what came of that. All Results it is given
// must be of one Store, as their order is known only there. A Store can have
// several Sets.
type Set struct {
	me    *owner
	now   func() time.Time
	items map[string]*Item

	// unsaved is what no Store has written yet, by ID.
	unsaved map[string]change
	last    int // the number of the last change
	latest  Result
}

// owner tells one Set from another: each numbers its changes itself. It is not
// the Set, so that a Store that remembers it does not keep that in memory.
type owner struct{ _ byte }

// change is what the user did with a comment.
type change struct {
	n       int
	by      *owner
	comment Comment // as it is to be, or as it was when it was deleted
	deleted bool
	// seen are the versions of the comment the user has seen since it was last
	// known to be as in the file: that one, and each it was rewritten to. A
	// save of any of these can fail, or still be under way, so any can be in
	// the file. One that is not among them is of another rexiew.
	seen []Comment
}

// NewSet makes an empty Set. now is the clock, which is time.Now but for
// tests.
func NewSet(now func() time.Time) *Set {
	return &Set{me: new(owner), now: now, items: map[string]*Item{}, unsaved: map[string]change{}}
}

// Copy is for a send, which goes on while the user changes s: it can be used by
// another goroutine, and what is done to one is not done to the other. What was
// not saved yet can be saved from either, and is only written once. Give s the
// Results of the copy too.
func (s *Set) Copy() *Set {
	c := NewSet(s.now)
	c.unsaved, c.last, c.latest = maps.Clone(s.unsaved), s.last, s.latest
	for id, i := range s.items {
		at := *i
		c.items[id] = &at
	}
	return c
}

// Len is how many comments there are, those that no view shows now included.
func (s *Set) Len() int { return len(s.items) }

// Stale is how many of the comments are stale.
func (s *Set) Stale() int {
	n := 0
	for _, i := range s.items {
		if i.Place.Stale {
			n++
		}
	}
	return n
}

// Get is the comment with this ID.
func (s *Set) Get(id string) (Item, bool) {
	if i, ok := s.items[id]; ok {
		return *i, true
	}
	return Item{}, false
}

// Quoting is the comment that quotes what has this ID elsewhere. Two rexiew can
// each have written one, and all of them take the same.
func (s *Set) Quoting(quote string) (Item, bool) {
	var out *Item
	for _, i := range s.items {
		if quote != "" && i.Quote == quote && (out == nil || byAge(i.Comment, out.Comment) < 0) {
			out = i
		}
	}
	if out == nil {
		return Item{}, false
	}
	return *out, true
}

// Count is how many comments v shows in each file, by path.
func (s *Set) Count(v View) map[string]int {
	n := map[string]int{}
	for _, i := range s.items {
		if i.ShownIn(v) {
			n[i.Place.Path]++
		}
	}
	return n
}

// List is every comment: file by file in the order of paths, then the files
// that are not among those by name, and in each file by line.
func (s *Set) List(paths []string) []Item {
	rank := make(map[string]int, len(paths))
	for n, p := range paths {
		rank[p] = n - len(paths) // before the 0 of all others
	}
	out := make([]Item, 0, len(s.items))
	for _, i := range s.items {
		out = append(out, *i)
	}
	slices.SortFunc(out, func(a, b Item) int {
		return cmp.Or(
			cmp.Compare(rank[a.Place.Path], rank[b.Place.Path]),
			strings.Compare(a.Place.Path, b.Place.Path),
			cmp.Compare(a.Place.line(), b.Place.line()),
			cmp.Compare(a.Place.New.End, b.Place.New.End),
			byAge(a.Comment, b.Comment),
		)
	})
	return out
}

func (p Place) line() int {
	if p.New.None() {
		return p.Old.Start
	}
	return p.New.Start
}

// byAge is an order that every rexiew agrees on.
func byAge(a, b Comment) int {
	return cmp.Or(a.Created.Compare(b.Created), strings.Compare(a.ID, b.ID))
}

// Draft is a comment being written. Page.Start and Set.Edit make one, and
// Set.Save takes it. It holds nothing of the Set, which can change meanwhile.
type Draft struct {
	// ID is that of the comment being rewritten, and empty for a new one.
	ID string
	// Text is what to start with.
	Text string
	// Code is the lines it is on, and nil when those of a comment being
	// rewritten are not on the screen.
	Code *Code
	// Quote is as in Comment.
	Quote string

	was *Code // of the comment being rewritten
	// base is the comment being rewritten as it was then, and fresh the ID a new
	// one gets. It is known from the start, so that what was kept of a draft can
	// be told from the comment it became.
	base  Comment
	fresh string
}

// Edit rewrites a comment whose lines are not on the screen. Page.Edit is for
// those that are.
func (s *Set) Edit(id string) (Draft, bool) {
	i, ok := s.items[id]
	if !ok {
		return Draft{}, false
	}
	return Draft{ID: id, Text: i.toEdit(), Quote: i.Quote, was: i.Code, base: i.Comment}, true
}

// toEdit is the text to rewrite.
func (i Item) toEdit() string {
	if i.Quote == "" {
		return i.Text
	}
	return below(i.Text)
}

// Outcome is what came of saving a draft.
type Outcome uint8

const (
	// Nothing is for a new comment with no text, or one that was not changed.
	Nothing Outcome = iota
	Added
	Updated
	// Kept is for a comment rewritten to nothing: it stays as it was, since
	// deleting is asked for in another way.
	Kept
)

// Save makes a comment of what was written. Text with nothing but spaces in it
// counts as none.
//
// A stale comment that is rewritten is about the code it is on now. One that
// was deleted while it was rewritten, such as by a send in another rexiew, is
// there again, as nobody has seen the new text.
//
// It never refuses a new comment: Page.Start sees to it that no two are on the
// same lines, but for a quote, and should another rexiew have put one there meanwhile, both
// stay.
func (s *Set) Save(d Draft, text string) (Item, Outcome) {
	if d.Quote != "" { // it begins with empty lines below the quote
		text, d.Text = strings.TrimRight(text, " \n"), strings.TrimRight(d.Text, " \n")
	}
	i, there := s.items[d.ID]
	var was Item
	if there {
		was = *i
	}
	empty := strings.TrimSpace(text) == ""
	switch {
	case empty && there:
		return was, Kept
	case empty, there && text == was.Text, !there && d.ID != "" && text == d.Text:
		return was, Nothing
	}
	now := s.now().Round(0).UTC() // as it will be read from the file
	s.see(was.Comment)
	if !there {
		s.see(d.base)
		id := d.ID
		if id == "" {
			id = cmp.Or(d.fresh, rand.Text())
		}
		code := cmp.Or(d.Code, d.was)
		i = &Item{Comment: Comment{ID: id, Created: now, Code: code, Quote: d.Quote}, Place: code.written()}
		s.items[id] = i
	} else if was.Place.Stale && d.Code != nil {
		i.Code, i.Place = d.Code, d.Code.written()
	}
	i.Text, i.Updated = text, now
	s.changed(i.Comment, false)
	if there {
		return *i, Updated
	}
	return *i, Added
}

// changed notes what the user did. What was there before is to be given to see
// first.
func (s *Set) changed(c Comment, deleted bool) {
	s.last++
	ch := s.unsaved[c.ID]
	ch.n, ch.by, ch.comment, ch.deleted = s.last, s.me, c, deleted
	s.unsaved[c.ID] = ch
}

// see notes a version that is about to change. The zero Comment is none.
func (s *Set) see(c Comment) {
	if c.ID == "" {
		return
	}
	ch := s.unsaved[c.ID]
	// Changes has the slice too, so it is not added to in place.
	ch.seen = append(slices.Clip(ch.seen), c)
	s.unsaved[c.ID] = ch
}

// Delete deletes a comment, and tells whether it was there.
func (s *Set) Delete(id string) bool {
	i, ok := s.items[id]
	if ok {
		delete(s.items, id)
		s.see(i.Comment)
		s.changed(i.Comment, true)
	}
	return ok
}

// DeleteUnchanged deletes those of the comments that are still as they are
// given. One that was rewritten since stays.
func (s *Set) DeleteUnchanged(comments []Comment) {
	for _, c := range comments {
		if i, ok := s.items[c.ID]; ok && i.same(c) {
			s.Delete(c.ID)
		}
	}
}

// Clear deletes all comments.
func (s *Set) Clear() {
	for id := range s.items {
		s.Delete(id)
	}
}

// Revision is another one after every change that Unsaved tells of.
func (s *Set) Revision() (changes, unsaved int) { return s.last, len(s.unsaved) }

// Changes are for Store.Save.
type Changes struct{ byID map[string]change }

// Unsaved is what the user changed and no Result had yet. ok is false when
// there is nothing.
func (s *Set) Unsaved() (c Changes, ok bool) {
	return Changes{maps.Clone(s.unsaved)}, len(s.unsaved) > 0
}

// Take brings in what is in the file now. What the user changed since is not
// undone. follow tells that there are comments whose place is not known, so
// that Follow is to be run.
//
// After it, look at Unsaved again: it has what was changed during a save, and
// all there is when the file was lost.
//
// Results may come in any order, as Store.Next and Store.Save can run at the
// same time. One that came with an error is to be given too: it does nothing
// unless the file was lost.
func (s *Set) Take(r Result) (follow bool) {
	for id, saved := range r.saved {
		// The number alone could be that of a change another Set made.
		if ch, ok := s.unsaved[id]; ok && ch.n == saved.n && ch.by == saved.by {
			delete(s.unsaved, id)
		}
	}
	before := s.latest.n
	if r.n > before {
		s.latest = r
	}
	// Once more also when r is not the latest: that one may have been without
	// a comment that was still to be saved for all one knew.
	there := make(map[string]bool, len(s.latest.comments))
	for _, c := range s.latest.comments {
		there[c.ID] = true
		if _, ok := s.unsaved[c.ID]; ok {
			continue
		}
		i, ok := s.items[c.ID]
		if ok && i.Code == c.Code {
			i.Comment = c
			continue
		}
		s.items[c.ID] = &Item{Comment: c, Place: c.Code.written()}
		follow = true
	}
	for id, i := range s.items {
		if _, ok := s.unsaved[id]; ok || there[id] {
			continue
		}
		if s.latest.lost > before {
			s.changed(i.Comment, false)
		} else {
			delete(s.items, id)
		}
	}
	return follow
}
