package comment

import (
	"cmp"
	"crypto/rand"
	"slices"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/diff"
)

const (
	// nearby is how many lines above and below those of a comment count as
	// near it: as many as a diff shows around a change.
	nearby = 3
	// maxSent and maxSentBytes are what the file of the comments that were sent
	// holds. The oldest go first. The lock is one for all worktrees, so a file
	// that takes long to write would hold up a send in another.
	maxSent      = 200
	maxSentBytes = 8 << 20
)

// Sent is what is kept of the sending of a comment. A comment that has it is in
// a Set and a Store of its own, apart from those still to be sent: were they
// together, one that is mistaken for unsent would be sent twice.
type Sent struct {
	// Send is the ID of the send, which the comments that went together share.
	Send string
	At   time.Time
	// To is the agent as it was called then.
	To string
	// Number is the one the comment had in the text of the send, from 1, and 1
	// when it was alone. Block is the ID of the block the text went to. An older
	// rexiew kept neither.
	Number int
	Block  string
	// Origin is the ID the comment had before. It is not that of the record, as
	// a comment that is rewritten during a send is sent in one text and stays
	// unsent in the other.
	Origin string
	// Based tells that the Code is the lines and the file as they were sent, so
	// that what changed since can be told.
	Based bool
	// Replies are what the agent said to it, from the oldest on. Like all of a
	// Sent they are not changed once made.
	Replies []Reply
}

// Change is what became of the lines of a comment since it was sent. It tells
// nothing of whether the change is what the comment asked for.
type Change uint8

const (
	// Unknown is for lines that nothing can be told of, such as deleted ones,
	// those of a commit, and those of a file that is gone.
	Unknown Change = iota
	Unchanged
	// Elsewhere is for a change in the file, but not near the lines.
	Elsewhere
	// Nearby is for lines that came in between, or a change close by.
	Nearby
	// Rewritten is for lines that are not there as they were.
	Rewritten
)

// change is what became of l and of what is around it.
func (t *track) change(l Lines) Change {
	if _, stale, ok := t.lines(l); stale || !ok {
		return Rewritten
	}
	if len(t.mid) == 0 && t.shift == 0 {
		return Unchanged
	}
	last := t.count - t.shift // of the version it was sent on
	from, to := max(l.Start-nearby, 1), min(l.End+nearby, last)
	before := 0
	for n := from; n <= to; n++ {
		at := t.line(n)
		if at.fate != kept || (n > from || n == 1) && at.to != before+1 {
			return Nearby
		}
		before = at.to
	}
	if to == last && before != t.count {
		return Nearby
	}
	return Elsewhere
}

// Records are items as they are to be kept once they are sent, each with an ID
// of its own, and with the number of its place among them. by is what is the same
// for all. nows are what the items were
// followed to: the lines and the file as they are there are what later changes
// are told from.
func Records(items []Item, by Sent, nows ...Now) []Comment {
	by.At = by.At.Round(0).UTC() // as it will be read from the file
	sights := sightsOf(nows)
	out := make([]Comment, len(items))
	for n, i := range items {
		c, s := i.Comment, by
		s.Origin, s.Number = c.ID, n+1
		c.ID, c.Quote = rand.Text(), ""
		if code := i.asSent(sights); code != nil {
			c.Code, s.Based = code, true
		}
		c.Sent = &s
		out[n] = c
	}
	return out
}

// asSent is the lines i is on now, and nil when they are not known or not lines
// of the file as it is.
func (i Item) asSent(sights []sight) *Code {
	s := sightFor(sights, i)
	if s == nil || i.Place.Gone || !i.Code.Now() {
		return nil
	}
	f := s.byPath[i.Place.Path]
	if f == nil || !f.New.There || f.New.Unread {
		return nil
	}
	c := &Code{View: i.Code.View, Path: f.Path, New: f.New.Text}
	n := 0
	for l := range strings.Lines(f.New.Text) {
		if n++; n > i.Place.New.End {
			break
		}
		if n >= i.Place.New.Start {
			c.Rows = append(c.Rows, diff.Row{Kind: diff.Added, New: n, Text: strings.TrimSuffix(strings.TrimSuffix(l, "\n"), "\r")})
		}
	}
	if len(c.Rows) == 0 {
		return nil
	}
	return c
}

// Add puts in a comment that is made already, such as one of Records.
func (s *Set) Add(c Comment) {
	s.items[c.ID] = &Item{Comment: c, Place: c.Code.written()}
	s.changed(c, false)
}

// Unsent tells whether the comment that was sent is here still, as it was sent.
// It is when it could not be taken out of the file.
func (s *Set) Unsent(sent Comment) bool {
	if sent.Sent == nil {
		return false
	}
	i, ok := s.items[sent.Sent.Origin]
	return ok && i.same(sent)
}

// expire drops what was sent too long before now, and all but the latest.
func (d *document) expire(now time.Time) (differs bool) {
	n := len(d.records)
	d.records = slices.DeleteFunc(d.records, func(r record) bool { return now.Sub(r.comment.Sent.At) > keepFor })
	d.latestFirst()
	d.records = d.records[:min(len(d.records), maxSent)]
	return len(d.records) != n
}

func (d *document) latestFirst() {
	slices.SortStableFunc(d.records, func(a, b record) int {
		return cmp.Or(b.comment.Sent.At.Compare(a.comment.Sent.At), byAge(a.comment, b.comment))
	})
}

// fit drops the oldest until the file takes no more than size bytes, with all that
// is in it beside the comments. d was encoded before, with the same worktree and
// format.
func (d *document) fit(size int, worktree string, format int) {
	d.latestFirst()
	if empty, err := new(document).encode(worktree, format); err == nil {
		size -= len(empty)
	}
	texts := map[string]bool{}
	for n, r := range d.records {
		size -= len(r.raw) + len(",")
		for _, hash := range []string{r.old, r.new} {
			if hash != "" && !texts[hash] {
				texts[hash] = true
				size -= len(d.texts[hash]) + len(hash) + len(`"":"",`)
			}
		}
		if size < 0 {
			d.records = d.records[:n]
			return
		}
	}
}
