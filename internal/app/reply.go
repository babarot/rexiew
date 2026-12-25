package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/term"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

const replyUsage = `Usage:
  rexiew reply <ID> <<'EOF'
  what you have to say
  EOF

reply is for a coding agent. It saves the answer to a review comment that rexiew
sent, for the user to read beside the comment. ID is what the review names the
comment by, such as K7QM2XRA.2. The text comes from standard input: in an
argument, the shell would take out what is between backquotes.

It works in the pane that the review was sent to, and in the worktree that the
review names.
`

// readWait is how long the text may take to arrive. An agent that forgot it can
// have an input that never ends.
const readWait = 10 * time.Second

// Whoever reads these is an agent: each tells what to do next.
const (
	sayHere  = "Answer in this conversation instead."
	howReply = "Give the text on standard input, as in: rexiew reply K7QM2XRA.2 <<'EOF'"
)

// runReply is rexiew reply, in the folder dir and with the text in in.
func runReply(args []string, env xdg.Env, dir string, in io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rexiew reply", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, replyUsage) }
	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "rexiew: nothing was saved: "+format+"\n", a...)
		return code
	}
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return fail(exitUsage, "%s", text.Clean(err.Error()).Line())
	}
	ref := fs.Arg(0)
	switch {
	case ref == "":
		return fail(exitUsage, "reply needs the ID of the comment. %s", howReply)
	case !comment.IsRef(ref):
		return fail(exitUsage, "%s is not the ID of a comment. It is in the review, and looks like K7QM2XRA.2", text.Name(ref))
	case fs.NArg() > 1:
		return fail(exitUsage, "reply takes only the ID. %s", howReply)
	}
	if f, ok := in.(*os.File); ok && term.IsTerminal(f.Fd()) {
		return fail(exitUsage, "there is no text. %s", howReply)
	}
	says, err := readReply(in, readWait)
	switch {
	case errors.Is(err, comment.ErrLongReply):
		return fail(exitUsage, "the reply is longer than %d bytes. Make it shorter", comment.MaxReplyBytes)
	case err != nil:
		return fail(exitUsage, "%s. %s", text.Clean(err.Error()).Line(), howReply)
	case says == "":
		return fail(exitUsage, "the reply is empty. %s", howReply)
	}

	block := env.Get("REX_BLOCK")
	if block == "" {
		return fail(exitError, "REX_BLOCK is not set, so this is not known to be the pane that the review was sent to. %s", sayHere)
	}
	stateDir, err := xdg.StateDir(env)
	if err != nil {
		return fail(exitError, "%s", text.Clean(err.Error()).Line())
	}
	var lent lease
	ctx, stop := untilSignal(&lent)
	defer stop()
	root, err := git.WorktreeRoot(ctx, env, dir)
	if err != nil {
		return fail(exitError, "%s", text.Clean(err.Error()).Line())
	}
	if root == "" {
		return fail(exitError, "this folder is in no Git worktree. Run it in the one after \"Worktree:\" in the review")
	}
	c, err := comment.OpenSent(stateDir, root, time.Now).Reply(ctx, ref, block, says)
	if err != nil {
		return fail(exitError, "%s", replyError(ctx, err, ref, root))
	}
	fmt.Fprintf(stdout, "saved the reply to %s, which is on %s\n", ref, whereOf(c))
	return exitOK
}

// readReply is the text in in, made fit to be kept, without the empty lines
// around it. It gives up after wait.
func readReply(in io.Reader, wait time.Duration) (string, error) {
	// What is taken out below does not count, but there is an end to it.
	const most = 8 * comment.MaxReplyBytes
	type read struct {
		b   []byte
		err error
	}
	done := make(chan read, 1)
	go func() {
		b, err := io.ReadAll(io.LimitReader(in, most+1))
		done <- read{b, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			return "", fmt.Errorf("the text cannot be read: %w", r.err)
		}
		if len(r.b) > most {
			return "", comment.ErrLongReply
		}
		says := strings.TrimRightFunc(text.CleanAll(string(r.b)).String(), unicode.IsSpace)
		for {
			first, rest, ok := strings.Cut(says, "\n")
			if !ok || strings.TrimSpace(first) != "" {
				break
			}
			says = rest
		}
		if len(says) > comment.MaxReplyBytes {
			return "", comment.ErrLongReply
		}
		return says, nil
	case <-time.After(wait):
		return "", fmt.Errorf("the text did not end within %v", wait)
	}
}

// replyError is err in words for the agent.
func replyError(ctx context.Context, err error, ref, root string) string {
	switch {
	case ctx.Err() != nil:
		return "it was interrupted"
	case errors.Is(err, comment.ErrNoRecord):
		return fmt.Sprintf("no comment %s is kept for the worktree %s. If the review names another one after \"Worktree:\", run it there. "+
			"If the review came just now, try once more in 30 seconds. Else the user dismissed the comment, or it is too old. %s", ref, text.Name(root), sayHere)
	case errors.Is(err, comment.ErrOtherAgent):
		return "the review was sent to another pane than this one, and only the agent there can reply. " + sayHere
	case errors.Is(err, comment.ErrManyReplies):
		return fmt.Sprintf("the comment has %d replies, and takes no more. %s", comment.MaxReplies, sayHere)
	case errors.Is(err, comment.ErrNoRoom):
		return "the file with the sent comments is full. The user can dismiss old ones in rexiew. " + sayHere
	case errors.Is(err, comment.ErrNewer):
		return "a newer rexiew keeps the comments of this worktree, and this one is too old to add to them. " + sayHere
	}
	return text.Clean(err.Error()).Line().String() + ". " + sayHere
}

// whereOf is the place c was sent with, for the agent to see that it named the
// right one.
func whereOf(c comment.Comment) text.Line {
	r := c.Code.Range()
	l := r.New
	if l.None() {
		l = r.Old
	}
	out := text.Concat(text.Name(c.Code.Path), text.Const(":"), text.Int(l.Start))
	if l.End != l.Start {
		out = text.Concat(out, text.Const("-"), text.Int(l.End))
	}
	return out
}
