package send

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/comment"
)

// recordFunc is a Record that does as it likes.
type recordFunc func(ctx context.Context, c comment.Changes) (comment.Result, error)

func (f recordFunc) Save(ctx context.Context, c comment.Changes) (comment.Result, error) {
	return f(ctx, c)
}

// keptIn is what the file of the comments that were sent has.
func keptIn(t testing.TB, dir string) []comment.Item {
	t.Helper()
	r, err := comment.OpenSent(dir, "/shop", time.Now).Load(t.Context())
	must(t, err)
	s := comment.NewSet(time.Now)
	s.Take(r)
	return s.List(nil)
}

func saysOf(items []comment.Item) string {
	var out []string
	for _, i := range items {
		out = append(out, i.Text)
	}
	slices.Sort(out)
	return strings.Join(out, "|")
}

func TestRecord(t *testing.T) {
	dir := t.TempDir()
	p := open(dir)
	p.add(t, "says one")
	write(t, p.set, uncommitted, p.now, "\tsum += it.Price * it.Qty", "\tsum += it.Price * it.Qty", "says two")
	d, err := p.send(t.Context())
	must(t, err)
	must(t, d.Unrecorded)
	items := keptIn(t, dir)
	check(t, "kept", saysOf(items), "says one|says two")
	check(t, "on the screen", saysOf(p.kept.List(nil)), "says one|says two")
	for _, i := range items {
		if i.Sent.Send != d.Sent.ID || !i.Sent.Based || i.Sent.To != "claude" || i.Code.New != p.now.New.Text {
			t.Errorf("got %+v", i.Sent)
		}
	}
	if _, err := p.send(t.Context()); !errors.Is(err, ErrNothing) {
		t.Errorf("what was sent can be sent again: %v", err)
	}
}

// What was rewritten during the send is sent in one text and unsent in the other.
func TestRecordOfRewritten(t *testing.T) {
	dir := t.TempDir()
	p := open(dir)
	it := p.add(t, "says one")
	p.atPaste = func() {
		rewrite(t, p.set, it.ID, "says two")
		must(t, p.save(t.Context()))
	}
	d, err := p.send(t.Context())
	must(t, err)
	check(t, "kept", saysOf(keptIn(t, dir)), "says one")
	check(t, "unsent", inFile(t, dir), "says two")
	if p.set.Unsent(d.Records[0]) {
		t.Error("the text that was sent counts as unsent")
	}
}

// Whatever becomes of the record, the comments were sent once, and the record can
// be tried again.
func TestCannotRecord(t *testing.T) {
	dir := t.TempDir()
	p := open(dir)
	p.add(t, "says one")
	file := p.record
	p.record = recordFunc(func(context.Context, comment.Changes) (comment.Result, error) {
		check(t, "unsent when it is recorded", inFile(t, dir), "")
		return comment.Result{}, errors.New("no space")
	})
	d, err := p.send(t.Context())
	must(t, err)
	must(t, d.Left)
	if d.Unrecorded == nil {
		t.Fatal("it does not tell")
	}
	check(t, "sent", got(t, dir), "one")
	check(t, "unsent", inFile(t, dir), "")
	for _, c := range d.Records {
		p.kept.Add(c)
	}
	c, _ := p.kept.Unsaved()
	_, err = file.Save(t.Context(), c)
	must(t, err)
	check(t, "kept", saysOf(keptIn(t, dir)), "says one")
}

// A record that takes long holds up the end no longer than taking the comments
// out does alone.
func TestRecordShares(t *testing.T) {
	p := open(t.TempDir())
	p.add(t, "says one")
	p.record = recordFunc(func(ctx context.Context, _ comment.Changes) (comment.Result, error) {
		if at, ok := ctx.Deadline(); !ok || time.Until(at) > takeOutWait {
			t.Errorf("it can take until %v", at)
		}
		return comment.Result{}, nil
	})
	_, err := p.send(t.Context())
	must(t, err)
}

// Nothing is kept of a send that failed.
func TestNoRecord(t *testing.T) {
	dir := t.TempDir()
	p := open(dir)
	p.add(t, "says one")
	p.fails = errors.New("no")
	d, err := p.send(t.Context())
	if err == nil || len(d.Records) > 0 || len(keptIn(t, dir)) > 0 {
		t.Errorf("got %d records, %v", len(d.Records), err)
	}
}
