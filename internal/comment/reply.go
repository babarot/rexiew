package comment

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"time"
)

const (
	// MaxReplies is how many replies a comment can have, and MaxReplyBytes how
	// long each can be. An agent that is caught in a loop fills no file.
	MaxReplies    = 10
	MaxReplyBytes = 8 << 10

	// refLen is how much of the ID of a send is in a Ref. An agent writes it
	// out by hand, and it only tells the sends of one file apart.
	refLen = 8
)

// The errors of Store.Reply. Nothing was saved with any of them.
var (
	// ErrNoRecord is for a comment that is not in the file: it was dismissed, is
	// too old, was sent from another worktree, or is not there yet.
	ErrNoRecord = errors.New("no such comment was sent")
	// ErrOtherAgent is for a comment that was sent to another block.
	ErrOtherAgent = errors.New("the comment was sent to an agent in another pane")
	// ErrManyReplies is for a comment that has MaxReplies.
	ErrManyReplies = errors.New("the comment has as many replies as it can have")
	// ErrLongReply is for more than MaxReplyBytes.
	ErrLongReply = errors.New("the reply is too long")
	// ErrNoRoom is for a file that would grow over what it is to hold. The
	// oldest comments would have to go for the reply.
	ErrNoRoom = errors.New("the file of the comments that were sent is full")

	errTwoRecords = errors.New("two comments that were sent have this ID")
)

// Reply is what the agent says to a comment that was sent. It is text of
// others, to be made fit before it is drawn.
type Reply struct {
	Text string
	At   time.Time
}

// Ref is what an agent names a comment by: the send with this ID, and the number
// the comment has in the text of it, from 1. The number alone would be that of
// another comment in the next send.
func Ref(send string, number int) string {
	return send[:min(len(send), refLen)] + "." + strconv.Itoa(number)
}

var ref = regexp.MustCompile(`\A[A-Z2-7]{` + strconv.Itoa(refLen) + `}\.[1-9][0-9]*\z`)

// IsRef tells whether s has the form of a Ref.
func IsRef(s string) bool { return ref.MatchString(s) }

// Ref is that of a comment that was sent, and empty for one that is not known
// by its number: an older rexiew sent it, or nobody did.
func (c Comment) Ref() string {
	if c.Sent == nil || c.Sent.Number == 0 {
		return ""
	}
	return Ref(c.Sent.Send, c.Sent.Number)
}

// Reply adds what the agent in block says to the comment with this Ref, and
// gives that comment. It is for the file of the comments that were sent, and
// for a program of its own beside those that show them, which find it by Next.
//
// What is said once more right after is there already, and is no error: the
// agent may not have seen that it was saved. It waits as Save does. After an
// error the file is as it was, also when it cannot be understood: setting it
// aside is for a rexiew that has the comments in memory.
func (s *Store) Reply(ctx context.Context, ref, block, text string) (Comment, error) {
	if len(text) > MaxReplyBytes {
		return Comment{}, ErrLongReply
	}
	if err := s.take(ctx); err != nil {
		return Comment{}, err
	}
	defer s.leave()
	if at, err := stampOf(s.path()); err != nil {
		return Comment{}, err
	} else if at.info == nil { // the lock would make a folder
		return Comment{}, ErrNoRecord
	}
	unlock, err := lock(ctx, s.dir)
	if err != nil {
		return Comment{}, err
	}
	defer unlock()
	s.sweep()
	d, _, err := s.read()
	if err != nil {
		return Comment{}, err
	}
	now := s.now().Round(0).UTC() // as it will be read from the file
	d.expire(now)
	at := -1
	for n, r := range d.records {
		if ref == "" || r.comment.Ref() != ref {
			continue
		}
		if at >= 0 {
			return Comment{}, errTwoRecords
		}
		at = n
	}
	if at < 0 {
		return Comment{}, ErrNoRecord
	}
	c := d.records[at].comment
	if block == "" || block != c.Sent.Block {
		return Comment{}, ErrOtherAgent
	}
	had := c.Sent.Replies
	if len(had) > 0 && had[len(had)-1].Text == text {
		return c, nil
	}
	if len(had) >= MaxReplies {
		return Comment{}, ErrManyReplies
	}
	if len(had) > 0 && !now.After(had[len(had)-1].At) {
		// The clock was set back. The time orders the replies, and tells two of
		// the same words apart.
		now = had[len(had)-1].At.Add(1)
	}
	c = c.with([]Reply{{Text: text, At: now}})
	d.records[at] = record{comment: c}
	b, err := d.encode(s.worktree, s.format)
	if err != nil {
		return Comment{}, err
	}
	if len(b) > s.most {
		return Comment{}, ErrNoRoom
	}
	if err := s.write(d); err != nil {
		return Comment{}, err
	}
	s.looked = false // so that Next tells of it here too
	return c, nil
}

// with is c with more replies, but for those it has. The Sent of c stays as it
// is, as others have it.
func (c Comment) with(more []Reply) Comment {
	if c.Sent == nil {
		return c
	}
	sent := *c.Sent
	sent.Replies = slices.Clone(sent.Replies)
	for _, r := range more {
		if !slices.ContainsFunc(c.Sent.Replies, r.same) {
			sent.Replies = append(sent.Replies, r)
		}
	}
	if len(sent.Replies) == len(c.Sent.Replies) {
		return c
	}
	slices.SortStableFunc(sent.Replies, func(a, b Reply) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.Text, b.Text)) })
	c.Sent = &sent
	return c
}

func (r Reply) same(o Reply) bool { return r.Text == o.Text && r.At.Equal(o.At) }

// replies are those of c, which has none when it was not sent.
func (c Comment) replies() []Reply {
	if c.Sent == nil {
		return nil
	}
	return c.Sent.Replies
}

// sawAll tells whether who saw c saw all of d, replies included.
func (c Comment) sawAll(d Comment) bool {
	return c.same(d) && !slices.ContainsFunc(d.replies(), func(r Reply) bool { return !slices.ContainsFunc(c.replies(), r.same) })
}
