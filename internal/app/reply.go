package app

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/term"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

// readWait is how long the text may take to arrive. An agent that forgot it can
// have an input that never ends.
const readWait = 10 * time.Second

// Whoever reads these is an agent: each tells what to do next.
const (
	sayHere = "Answer in this conversation instead."
	tooLong = "the reply is longer than %d bytes. Make it shorter"
)

// runReply is rexiew reply, in the folder dir and with the text in in.
func runReply(args []string, env xdg.Env, dir string, in io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rexiew reply", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("file", "", "the file with the text")
	fs.Usage = func() { fmt.Fprint(stderr, replyUsage) }
	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "rexiew: nothing was saved: "+format+"\n", a...)
		return code
	}
	err := fs.Parse(args)
	ref := fs.Arg(0)
	if err == nil && fs.NArg() > 1 { // --file can come after the ID as well
		err = fs.Parse(fs.Args()[1:])
	} else if err == nil {
		err = fs.Parse(nil)
	}
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return fail(exitUsage, "%s", text.Clean(err.Error()).Line())
	}
	switch {
	case ref == "":
		return fail(exitUsage, "reply needs the ID of the comment. %s", howReply)
	case !comment.IsRef(ref):
		return fail(exitUsage, "%s is not the ID of a comment. It is in the review, and looks like K7QM2XRA.2", text.Name(ref))
	case fs.NArg() > 0:
		return fail(exitUsage, "reply takes only the ID. %s", howReply)
	}
	if *file != "" {
		b, err := readReplyFile(*file, dir)
		if errors.Is(err, comment.ErrLongReply) {
			return fail(exitUsage, tooLong, comment.MaxReplyBytes)
		} else if err != nil {
			return fail(exitUsage, "%s", text.Clean(err.Error()).Line())
		}
		in = bytes.NewReader(b)
	} else if f, ok := in.(*os.File); ok && term.IsTerminal(f.Fd()) {
		return fail(exitUsage, "there is no text. %s", howReply)
	}
	says, err := readReply(in, readWait)
	switch {
	case errors.Is(err, comment.ErrLongReply):
		return fail(exitUsage, tooLong, comment.MaxReplyBytes)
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

// readReplyFile is what is in the file at path, which is relative to dir. What is
// not UTF-8 is an error and not a reply that nobody can read: PowerShell writes
// another encoding unless it is told.
func readReplyFile(path, dir string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	name := text.Name(path)
	fi, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", name, reasonOf(err))
	}
	if !fi.Mode().IsRegular() { // reading a pipe could wait for ever
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	if fi.Size() > mostRead {
		return nil, comment.ErrLongReply
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", name, reasonOf(err))
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, fmt.Errorf("%s is not UTF-8. Write it again as UTF-8", name)
	}
	return b, nil
}

// reasonOf is err without the path, which is told already.
func reasonOf(err error) error {
	if p, ok := errors.AsType[*iofs.PathError](err); ok {
		return p.Err
	}
	return err
}

// mostRead is how much of a text is read. What is taken out of it does not count,
// but there is an end to it.
const mostRead = 8 * comment.MaxReplyBytes

// readReply is the text in in, made fit to be kept, without the empty lines
// around it. It gives up after wait.
func readReply(in io.Reader, wait time.Duration) (string, error) {
	type read struct {
		b   []byte
		err error
	}
	done := make(chan read, 1)
	go func() {
		b, err := io.ReadAll(io.LimitReader(in, mostRead+1))
		done <- read{b, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			return "", fmt.Errorf("the text cannot be read: %w", r.err)
		}
		if len(r.b) > mostRead {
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
