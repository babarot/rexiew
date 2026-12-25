package send

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/text"
)

// Review is what an agent is told, for a send and for a copy.
type Review struct {
	// Prefix is what the user wants to say first of all. It can be empty.
	Prefix string
	// Worktree is the path of its top folder.
	Worktree string
	// Items are the comments in the order to tell them.
	Items []comment.Item
	// Now is what Items were followed to.
	Now []comment.Now
	// Send is the ID of the send that the text is for. With it the agent is
	// told how to reply, which only the one that gets the send can. A text to
	// copy has none.
	Send string
}

// howToReply tells the agent to reply, apart from the prefix, as the user can
// have changed that. The end of the text is quoted, so that the shell leaves what
// is in it alone. A command that fails, as in a sandbox, would do so for each
// comment.
const howToReply = `When you are done with a comment, reply to it with this command, in a few sentences: ` +
	`what you did, or your answer. Run it in the worktree. The user reads the reply below the comment. ` +
	`If it fails for a reason you cannot fix, answer here, and do not run it for the other comments.

rexiew reply <reply ID> <<'EOF'
your reply
EOF`

// LogValue leaves the text out.
func (r Review) LogValue() slog.Value { return slog.IntValue(len(r.Items)) }

// Text is the review as an agent gets it: the prefix, how to reply, the worktree,
// and each comment with its place, the ID to reply to, its code and what it says.
// Without a Send it is:
//
//	Worktree: /Users/you/src/shop
//
//	1. cart/cart.go:31 (removed)
//	   ```diff
//	   -	sum += it.Price
//	   ```
//	   Qty can be 0 here. Skip such items.
//
//	2. cart/cart.go:38-46 (stale)
//	   ```diff
//	   +func (c *Cart) Remove(sku string) bool {
//	   ```
//	   Use slices.DeleteFunc here.
//
// The numbers are for the agent to name a comment by. One alone has none, and
// is not indented: all that follows its place is about it.
//
// Nothing in a file or a comment can end its part early. The fence is longer
// than any in the code. Below a number all is indented, as Markdown has it for
// the items of a list, so a line that begins with a number at the left edge is
// always the next comment, and a fence left open in one comment does not take
// in those after it. An empty line says nothing: a comment keeps those
// it was written with.
//
// What cannot be seen and could tell the agent something else is taken out:
// control characters, those that turn text around, and tags. A long line of
// code is cut where the agent can read it in the file. Any length is given
// otherwise; it is for Run to refuse what is too long to paste. It computes,
// and its error is the cause of the end of ctx.
func (r Review) Text(ctx context.Context) (text.Prose, error) {
	code, err := comment.CodeNow(ctx, r.Items, r.Now...)
	if err != nil {
		return text.Prose{}, err
	}
	var b strings.Builder
	if p := strings.TrimRightFunc(text.CleanAll(r.Prefix).String(), unicode.IsSpace); p != "" {
		b.WriteString(p + "\n\n")
	}
	if r.Send != "" {
		b.WriteString(howToReply + "\n\n")
	}
	b.WriteString("Worktree: " + text.Name(r.Worktree).String())
	for n, i := range r.Items {
		if ctx.Err() != nil {
			return text.Prose{}, context.Cause(ctx)
		}
		number := ""
		if len(r.Items) > 1 {
			number = strconv.Itoa(n+1) + ". "
		}
		indent := strings.Repeat(" ", len(number))
		b.WriteString("\n\n" + number + place(i).String())
		var id []string
		if r.Send != "" {
			id = []string{"Reply ID: " + comment.Ref(r.Send, n+1)}
		}
		for _, l := range slices.Concat(id, fenced(r.lines(i, code[n])), said(i.Comment)) {
			b.WriteString("\n")
			if l != "" {
				b.WriteString(indent + l)
			}
		}
	}
	return text.CleanAll(b.String()), nil
}

var marks = map[diff.Kind]string{diff.Same: " ", diff.Deleted: "-", diff.Added: "+"}

// lines are the lines of code that i is on, marked as in a diff.
func (r Review) lines(i comment.Item, code []comment.CodeLine) []string {
	var out []string
	var there map[string]bool // read only when a line is long
	for _, l := range code {
		s := text.CleanAll(l.Text).String()
		if short, ok := cut(s); ok && l.Kind != diff.Deleted {
			if there == nil {
				there = r.there(i)
			}
			if there[l.Text] {
				s = short
			}
		}
		out = append(out, marks[l.Kind]+s)
	}
	return out
}

// there are the lines that the agent finds in the file at the place of i. There
// are none when the place is not one of the file as it is now, or when the file
// could not be read, so that nobody knows.
func (r Review) there(i comment.Item) map[string]bool {
	out := map[string]bool{}
	if i.Place.Stale || i.Place.Gone || i.Place.New.None() || i.Code.View.Scope == comment.Commits {
		return out
	}
	for _, now := range r.Now {
		if now.View.Scope == comment.Commits {
			continue
		}
		for _, f := range now.Files {
			if f.Path != i.Place.Path || !f.New.There || f.New.Unread {
				continue
			}
			n := 0
			for l := range strings.Lines(f.New.Text) {
				if n++; n > i.Place.New.End {
					break
				}
				if n >= i.Place.New.Start {
					out[strings.TrimSuffix(strings.TrimSuffix(l, "\n"), "\r")] = true
				}
			}
			return out
		}
	}
	return out
}

// maxLine is how many characters of a line of code are told, when the agent can
// read the others itself. Generated files have lines of many thousands.
const maxLine = 200

// cut is the beginning of a long line with a note of how much is left out, and
// false when that would not be shorter. A character is what a reader takes for
// one, of however many runes.
func cut(l string) (string, bool) {
	if len(l) <= maxLine {
		return l, false
	}
	end, n := 0, 0
	for rest := l; rest != ""; n++ {
		c, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		rest = rest[len(c):]
		if n < maxLine {
			end += len(c)
		}
	}
	short := l[:end] + "… (cut here, " + strconv.Itoa(n-maxLine) + " more characters in the file)"
	return short, n > maxLine && len(short) < len(l)
}

// fenced puts code in a fence that no line of it can close.
func fenced(code []string) []string {
	longest := 0
	for _, l := range code {
		n := 0
		for _, c := range []byte(l) {
			if n++; c != '`' {
				n = 0
			}
			longest = max(longest, n)
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return slices.Concat([]string{fence + "diff"}, code, []string{fence})
}

// said is what c says, line by line as it was written, without the empty lines
// around it. A line with nothing to see on it is an empty one.
//
// There is always an empty line below a quote. Without it the next line would
// be a part of the quote by the rules of Markdown, and the words of the user
// those of somebody else. In a block of code of the user a > quotes nobody, and
// nothing is added there.
func said(c comment.Comment) []string {
	var lines []string
	for l := range strings.Lines(text.CleanAll(c.Text).String()) {
		if l = strings.TrimRightFunc(l, unicode.IsSpace); !strings.ContainsFunc(l, visible) {
			l = ""
		}
		if l != "" || len(lines) > 0 {
			lines = append(lines, l)
		}
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	var out []string
	quote := false
	for at := 0; at < len(lines); {
		n := max(1, codeBlock(lines[at:]))
		was := quote
		quote = strings.HasPrefix(strings.TrimLeft(lines[at], " "), ">")
		if was && !quote && lines[at] != "" {
			out = append(out, "")
		}
		out = append(out, lines[at:at+n]...)
		at += n
	}
	return out
}

// codeBlock is how many lines the fenced code takes that lines begin with, and
// 0 when they begin with none. One that is not sure to be closed is none, so
// that a quote after it stays a quote: when there is no end, when another seems
// to begin before it, or when a line is to the left of it, as after an item of
// a list.
func codeBlock(lines []string) int {
	indent, fence, info := fenceOf(lines[0])
	if fence == "" {
		return 0
	}
	if fence[0] == '`' && strings.Contains(info, "`") {
		return 0
	}
	for n, l := range lines[1:] {
		if l == "" {
			continue
		}
		if len(l)-len(strings.TrimLeft(l, " ")) < indent {
			return 0
		}
		if _, f, more := fenceOf(l); strings.HasPrefix(f, fence) {
			if more != "" {
				return 0
			}
			return n + 2
		}
	}
	return 0
}

// fenceOf takes a line apart that can begin or end fenced code. The fence is
// empty when l is no such line.
func fenceOf(l string) (indent int, fence, info string) {
	rest := strings.TrimLeft(l, " ")
	indent = len(l) - len(rest)
	if indent > 3 || rest == "" || rest[0] != '`' && rest[0] != '~' {
		return 0, "", ""
	}
	info = strings.TrimLeft(rest, rest[:1])
	if fence = rest[:len(rest)-len(info)]; len(fence) < 3 {
		return 0, "", ""
	}
	return indent, fence, info
}

// visible reports whether r leaves anything to see. The last one is the empty
// pattern of Braille, which is no space to Unicode.
func visible(r rune) bool {
	return !unicode.IsSpace(r) && r != '\u2800' &&
		!unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// place is where i is, in words: cart/cart.go:38-46, with what there is to know
// of these lines.
func place(i comment.Item) text.Line {
	l := i.Place.New
	var removed text.Line
	if l.None() {
		l, removed = i.Place.Old, text.Const(" (removed)")
	}
	out := text.Concat(text.Name(i.Place.Path), text.Const(":"), text.Int(l.Start))
	if l.End != l.Start {
		out = text.Concat(out, text.Const("-"), text.Int(l.End))
	}
	out = text.Concat(out, removed)
	if v := i.Code.View; v.Scope == comment.Commits {
		// The numbers are those of the file as it was in that commit.
		if v.From == v.To || v.From == "" {
			out = text.Concat(out, text.Const(" (commit "), short(v.To), text.Const(")"))
		} else {
			out = text.Concat(out, text.Const(" (commits "), short(v.From), text.Const(".."), short(v.To), text.Const(")"))
		}
	}
	if i.Place.Stale {
		out = text.Concat(out, text.Const(" (stale)"))
	}
	return out
}

// short is a commit as people write it.
func short(id string) text.Line { return line(id[:min(len(id), 7)]) }
