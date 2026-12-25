package send

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/text"
)

// TestReviewTellsHowToReply has the way to reply in what is sent, whatever the
// user wants to say first, and nowhere else.
func TestReviewTellsHowToReply(t *testing.T) {
	s, f := comment.NewSet(time.Now), file("cart.go", cartOld, cartNew)
	write(t, s, uncommitted, f, "\tdrop()", "\tdrop()", "Two.")
	review := func(prefix, id string) string {
		t.Helper()
		r := Review{Prefix: prefix, Worktree: "/shop", Items: s.List(nil), Now: []comment.Now{{View: uncommitted, Files: []comment.File{f}}}, Send: id}
		got, err := r.Text(t.Context())
		must(t, err)
		return got.String()
	}
	const how = `When you are done with a comment, reply to it with this command, in a few sentences: what you did, or your answer. ` +
		`Run it in the worktree. The user reads the reply below the comment. ` +
		`If it fails for a reason you cannot fix, answer here, and do not run it for the other comments.

rexiew reply <reply ID> <<'EOF'
your reply
EOF

Worktree: /shop

`
	same(t, review("", "K7QM2XRABCDEF"), how+"cart.go:8\nReply ID: K7QM2XRA.1\n```diff\n+\tdrop()\n```\nTwo.")
	write(t, s, uncommitted, f, "\tsum += it.Price", "\tsum += it.Price", "One.")
	same(t, review("Hello.\n", "K7QM2XRABCDEF"), "Hello.\n\n"+how+
		"1. cart.go:4 (removed)\n   Reply ID: K7QM2XRA.1\n   ```diff\n   -\tsum += it.Price\n   ```\n   One.\n\n"+
		"2. cart.go:8\n   Reply ID: K7QM2XRA.2\n   ```diff\n   +\tdrop()\n   ```\n   Two.")
	if got := review("Hello.", ""); strings.Contains(strings.ToLower(got), "reply") {
		t.Errorf("a review that is not sent has %q", got)
	}
}

// TestSendTellsHowToReply gives the agent the IDs that its replies are saved
// by. The text to copy again has none: only this agent can reply.
func TestSendTellsHowToReply(t *testing.T) {
	dir := t.TempDir()
	p := open(dir)
	p.add(t, "says one")
	write(t, p.set, uncommitted, p.now, "\tdrop()", "\tdrop()", "says two")
	d, err := p.send(t.Context())
	must(t, err)
	for _, c := range d.Records {
		_, at, ok := strings.Cut(p.pasted, "Reply ID: "+c.Ref()+"\n")
		at, _, _ = strings.Cut(at, "Reply ID: ")
		if !ok || !strings.Contains(at, c.Text) {
			t.Errorf("%s is not told for %q in\n%s", c.Ref(), c.Text, p.pasted)
		}
		_, err := comment.OpenSent(dir, "/shop", time.Now).Reply(t.Context(), c.Ref(), "b1", "done")
		must(t, err)
	}
	if again := d.Sent.Text.String(); strings.Contains(strings.ToLower(again), "reply") || !strings.Contains(again, "says two") {
		t.Errorf("to copy again there is\n%s", again)
	}
}

// TestEndDuringPaste takes out what was sent also when the program ends while
// it is pasted: else it would be sent once more.
func TestEndDuringPaste(t *testing.T) {
	dir := t.TempDir()
	p := open(dir)
	p.add(t, "says one")
	ctx, end := context.WithCancelCause(t.Context())
	p.atPaste = func() { end(errors.New("quit")) }
	d, err := p.send(ctx)
	must(t, err)
	check(t, "unsent", inFile(t, dir), "")
	check(t, "kept", saysOf(keptIn(t, dir)), "says one")
	if d.Sent == nil || d.Sent.Text == (text.Prose{}) {
		t.Error("there is nothing to copy again")
	}
}
