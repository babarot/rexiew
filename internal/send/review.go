package send

import (
	"context"
	"log/slog"
	"strings"
	"unicode"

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
}

// LogValue leaves the text out.
func (r Review) LogValue() slog.Value { return slog.IntValue(len(r.Items)) }

// Text is the review as an agent gets it: the prefix, the worktree, and each
// comment with its place, its code and what it says:
//
//	Worktree: /Users/you/src/shop
//
//	cart/cart.go:31 (removed)
//	-	sum += it.Price
//	Qty can be 0 here. Skip such items.
//
//	cart/cart.go:38-46 (stale)
//	+func (c *Cart) Remove(sku string) bool {
//	Use slices.DeleteFunc here.
//
// An empty line only ever comes between two of these parts. What cannot be
// seen and could tell the agent something else is taken out: control
// characters, those that turn text around, and tags. Any length is given; it is
// for Run to refuse what is too long to paste. It computes, and its error is
// the cause of the end of ctx.
func (r Review) Text(ctx context.Context) (text.Prose, error) {
	code, err := comment.CodeNow(ctx, r.Items, r.Now...)
	if err != nil {
		return text.Prose{}, err
	}
	var b strings.Builder
	if p := strings.TrimRightFunc(clean(r.Prefix).String(), unicode.IsSpace); p != "" {
		b.WriteString(p + "\n\n")
	}
	b.WriteString("Worktree: " + text.Name(r.Worktree).String())
	for n, i := range r.Items {
		b.WriteString("\n\n" + place(i).String())
		for _, l := range code[n] {
			b.WriteString("\n" + marks[l.Kind] + clean(l.Text).String())
		}
		for _, l := range said(i.Comment) {
			b.WriteString("\n" + l)
		}
	}
	return clean(b.String()), nil
}

var marks = map[diff.Kind]string{diff.Same: " ", diff.Deleted: "-", diff.Added: "+"}

// said is what c says, without its empty lines: one would look like the end of
// the comment. There is one below a quote alone. Without it the next line would
// be a part of the quote by the rules of Markdown, and the words of the user
// those of somebody else.
func said(c comment.Comment) []string {
	var out []string
	quote := false
	for l := range strings.Lines(clean(c.Text).String()) {
		if l = strings.TrimRightFunc(l, unicode.IsSpace); strings.ContainsFunc(l, visible) {
			was := quote
			quote = strings.HasPrefix(strings.TrimLeft(l, " "), ">")
			if was && !quote {
				out = append(out, "")
			}
			out = append(out, l)
		}
	}
	return out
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

// clean takes out what an agent would read and the user cannot see. Tags are
// characters that spell out text but show nothing. The flags of a few regions
// have some too, and become a black flag.
func clean(s string) text.Prose {
	return text.Clean(strings.Map(func(r rune) rune {
		if r >= 0xe0000 && r <= 0xe007f {
			return -1
		}
		return r
	}, s))
}
