package prpane

import (
	"strings"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
)

// maxQuote is how much of a thread is quoted, in bytes. It leaves room in a
// comment for what the user has to say.
const maxQuote = 32 << 10

// Quote is the chosen thread as the start of a comment to an agent. Each line of
// it begins with "> ". A message begins with the name of who wrote it, and its
// other lines are indented: at the first column are only those names and the
// notes of rexiew, so that nobody takes the words of someone for those of another
// or of the user. It has only what the user can have read: neither what is folded
// nor what is not drawn. Of a message that is only cut because it is long it has
// all: that there is more is plain to see, and it is read in the comment, which is
// open to be written in.
func (p *Pane) Quote() string {
	i, ok := p.Chosen()
	if !ok || i.Kind != Thread {
		return ""
	}
	open := p.body.open[i.ID]
	var b strings.Builder
	line := func(l string) { b.WriteString(strings.TrimRight("> "+l, " ") + "\n") }
	for n, c := range i.Thread.Comments {
		said, cut := p.seen(c, open)
		said = name(c.Author) + ": " + strings.ReplaceAll(said, "\n", "\n  ")
		long := b.Len()+len(said)+2*strings.Count(said, "\n") > maxQuote
		if long && n == 0 {
			said = strings.ToValidUTF8(said[:min(len(said), maxQuote/2)], "") // half, as each line gets longer
		}
		if !long || n == 0 {
			for l := range strings.SplitSeq(said, "\n") {
				line(l)
			}
		}
		if long {
			line("(the rest is left out: it is too long)")
			break
		}
		if cut {
			line("(the rest of this message is left out)")
		}
		if n == 0 && i.Thread.More > 0 {
			line("(" + strings.TrimPrefix(moreAnswers(i.Thread.More).String(), "… ") + ")")
		}
	}
	return b.String()
}

// seen is the text of c as far as it is shown.
func (p *Pane) seen(c forge.Comment, open bool) (said string, cut bool) {
	if c.Hidden && !open {
		return "(hidden on the forge, and not read)", false
	}
	out, cut := c.Body.Text, c.Body.Cut
	if t := p.ready.texts[out]; t != nil && t.doc != nil {
		out, cut = t.doc.Source(open), cut || t.doc.Cut
	}
	return strings.Trim(oneKind(out.String()), "\n"), cut
}

// oneKind has every line end the same way. Something that draws U+2028 as a new
// line would show what comes after it without the mark of a quote.
func oneKind(s string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n", "\u0085", "\n", "\v", "\n", "\f", "\n").Replace(s)
}

func name(author text.Line) string {
	if s := strings.TrimSpace(oneKind(author.String())); s != "" {
		return strings.ReplaceAll(s, "\n", " ")
	}
	return "someone"
}
