package send

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/text"
)

// MaxBytes is the longest review that is sent. It can be copied whatever its
// length is.
const MaxBytes = 256 << 10

// takeOutWait is how long it may take to take what was sent out of the file and
// to put it in that of the comments that were sent. It is done also when the
// program is to end, which then waits for it.
const takeOutWait = 5 * time.Second

var (
	// ErrTooLarge is the error for a review of more than MaxBytes.
	ErrTooLarge = errors.New("the review is too large to send")
	// ErrNothing is the error when no comment is left once they are read
	// again: another rexiew sent or deleted them.
	ErrNothing = errors.New("no comments left to send")
)

// Store is the file with the comments, as a *comment.Store has it.
type Store interface {
	LockSend() (unlock func(), err error)
	Load(ctx context.Context) (comment.Result, error)
	Save(ctx context.Context, c comment.Changes) (comment.Result, error)
}

// Record is the file with the comments that were sent, as a *comment.Store of
// comment.OpenSent has it.
type Record interface {
	Save(ctx context.Context, c comment.Changes) (comment.Result, error)
}

// Job is one send.
type Job struct {
	Store  Store
	Record Record
	// Comments is a Copy of the Set on the screen. Run changes it. Make it only
	// once the Done of the send before is taken in: until then the Set has the
	// comments that were sent, and with a file that cannot be written nothing
	// else tells that they were.
	Comments *comment.Set
	// Now reads the files as they are at this moment, for following items to:
	// once for each view they were written in, as comment.Follow tells.
	Now func(ctx context.Context, items []comment.Item) ([]comment.Now, error)

	To Agent
	// Paste puts the text in the input of To. It looks at the state of the
	// agent first, and gives an error when the agent is gone or at a prompt. An
	// error means that the comments are not sent, though a part may be there.
	Paste func(ctx context.Context, t text.Prose) error
	// Submit has the agent begin with the text, or finds out why it is not to.
	// It is optional, and is called at most once, after a paste that went well.
	Submit func(ctx context.Context) Submitted

	// Prefix and Worktree are as in Review.
	Prefix, Worktree string
	Clock            func() time.Time // time.Now but for tests
}

// Done is what came of a Job, for the Set on the screen. Take all of it in, in
// this order, also when Run gave an error.
type Done struct {
	// Results are for Set.Take, one by one.
	Results []comment.Result
	// Comments are those the agent got, for Set.DeleteUnchanged. When they
	// could be taken out of the file, that finds nothing to do. When not, it
	// has the Set try again.
	Comments []comment.Comment
	// Sent is for the History. It is nil when nothing was sent.
	Sent *Sent
	// Submitted is what came of Job.Submit, when it was called.
	Submitted Submitted
	// Left is why the comments that were sent are still in the file. It is no
	// failure of the send. Until they are out, another rexiew or the next one
	// can send them again.
	Left error
	// Records are the comments as they are kept from now on, for the Set of
	// those that were sent. Recorded is for Set.Take of that one, and
	// Unrecorded is why they are not in their file. That is no failure of the
	// send either: Set.Add has the Set try again.
	Records    []comment.Comment
	Recorded   comment.Result
	Unrecorded error
}

// Submitted is what came of having the agent begin with the text.
type Submitted struct {
	// State is what the agent does since, and empty when it did not begin.
	State State
	// Err is why it did not. The text is in its input all the same.
	Err error
}

func (d Done) String() string { return fmt.Sprintf("%d comments sent", len(d.Comments)) }

// MarshalText leaves the text out.
func (d Done) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// LogValue leaves the text out.
func (d Done) LogValue() slog.Value { return slog.StringValue(d.String()) }

// LogValue leaves the text out.
func (j Job) LogValue() slog.Value { return j.Comments.LogValue() }

// Run sends all comments there are. It blocks for some seconds when the agent
// is slow to take the text.
//
// The steps, of which each begins when the one before is over:
//
//  1. Take the lock for sending, or give up with comment.ErrSending.
//  2. Save what the screen has not saved yet, which reads the file again: what
//     another rexiew sent, deleted or wrote is known from here on.
//  3. Read the files again, and follow the comments to where they are now.
//  4. Make the text, and refuse one that is too large. The one to copy again is
//     made here too: later the end of ctx would keep it from being made, and what
//     was sent from being taken out.
//  5. Paste it.
//  6. Take the comments that were sent out of the file, except those that were
//     rewritten since step 2.
//  7. Keep them in the file of those that were sent. This is after step 6, so
//     that what is cut off here costs a record and not a second send.
//  8. Submit it, when that is asked for. This is within the lock, so that no
//     other rexiew of the worktree pastes meanwhile, and after step 7, as it
//     can take some seconds.
//  9. Let go of the lock.
//
// A comment is in the file until the agent has it. When the program is killed
// after the paste and before step 6 is over, the comments are back the next
// time and can be sent twice. The other way round they could be lost, which is
// worse: twice is seen by whoever reads the input of the agent.
//
// Comments that cannot be saved are sent all the same, and so are those of a
// folder where the lock cannot be made. When the file cannot be read, nothing
// is sent, as it could have been sent before. That the file is of a newer
// rexiew is comment.ErrNewer.
//
// When ctx ends before the paste is over, nothing is taken out. After it, the
// send goes on to its end, but without step 8.
func Run(ctx context.Context, j Job) (Done, error) {
	var d Done
	set := j.Comments
	take := func(r comment.Result) {
		d.Results = append(d.Results, r)
		set.Take(r)
	}

	unlock, err := j.Store.LockSend()
	if errors.Is(err, comment.ErrSending) {
		return d, err
	}
	if err == nil {
		defer unlock()
	}

	unsaved, _ := set.Unsaved()
	r, err := j.Store.Save(ctx, unsaved)
	take(r)
	if err != nil && ctx.Err() == nil && !errors.Is(err, comment.ErrNewer) {
		r, err = j.Store.Load(ctx)
		take(r)
	}
	if err != nil {
		return d, err
	}
	if set.Len() == 0 {
		return d, ErrNothing
	}

	now, err := j.Now(ctx, set.List(nil))
	if err != nil {
		return d, err
	}
	places, err := comment.Follow(ctx, set.List(nil), now...)
	if err != nil {
		return d, err
	}
	set.Move(places)

	// The ID comes before the text and not with the record, so that the text can
	// tell what to name a comment by: a comment.Ref of it, and the number that
	// the comment has in both.
	id, items := rand.Text(), set.List(nil)
	review := Review{Prefix: j.Prefix, Worktree: j.Worktree, Items: items, Now: now}
	again, err := review.Text(ctx)
	if err != nil {
		return d, err
	}
	review.Send = id
	t, err := review.Text(ctx)
	if err != nil {
		return d, err
	}
	if len(t.String()) > MaxBytes {
		return d, ErrTooLarge
	}

	if err := j.Paste(ctx, t); err != nil {
		return d, err
	}

	at := j.Clock()
	sent := newSent(id, at, j.To, items, again)
	d.Sent = &sent
	for _, i := range items {
		d.Comments = append(d.Comments, i.Comment)
	}
	set.DeleteUnchanged(d.Comments)
	unsaved, _ = set.Unsaved()
	toEnd, done := context.WithTimeout(context.WithoutCancel(ctx), takeOutWait)
	defer done()
	r, d.Left = j.Store.Save(toEnd, unsaved)
	take(r)
	by := comment.Sent{Send: id, At: at, To: j.To.Title().String(), Block: j.To.ID}
	d.Records = comment.Records(items, by, now...)
	records := comment.NewSet(j.Clock)
	for _, c := range d.Records {
		records.Add(c)
	}
	unsaved, _ = records.Unsaved()
	d.Recorded, d.Unrecorded = j.Record.Save(toEnd, unsaved)
	if j.Submit != nil && ctx.Err() == nil {
		d.Submitted = j.Submit(ctx)
	}
	return d, nil
}
