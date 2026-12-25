package diffpane

import (
	"image/color"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/field"
)

// Sent is what the pane shows of a comment that was sent. It is folded to one
// row until Toggle, cannot be rewritten, and is dismissed instead of deleted.
// The lines it is on look like any other: the color of a comment is for those
// that are still to be sent.
type Sent struct {
	// At is when that was, in words.
	At text.Line
	// Change tells what became of its lines since, and is empty when nothing is
	// known of that. Weight is how much it stands out.
	Change text.Line
	Weight Weight
	// First is the first line of the text.
	First text.Line
	// Was is what is shown above the text, such as the lines as they were. It
	// is empty or ends with a line break.
	Was string
	// Replies are what the agent said to it, from the oldest on.
	Replies []Reply
}

// Reply is what the agent said to a comment.
type Reply struct {
	// At is when that was, in words.
	At text.Line
	// Text is what it says, whatever is in it.
	Text string
}

// reply is a Reply broken to the width of its box.
type reply struct {
	at   text.Line
	rows []field.Row
}

// Replied is the word for a comment with a reply. It does not tell that the
// comment is dealt with, which is for the user to see.
var Replied = text.Const("replied")

// Weight is how much a word stands out.
type Weight uint8

const (
	Faint Weight = iota
	Noted
	Strong
)

func (s *Sent) words() text.Line { return text.Concat(text.Const("sent "), s.At) }

func (p *Pane) changeStyle(s *Sent) draw.Style {
	in := p.theme.Plain
	if s.Weight == Faint {
		return draw.Style{Ink: in.Faint, Ground: in.Ground}
	}
	return draw.Style{Ink: in.Modified, Ground: in.Ground, Bold: s.Weight == Strong}
}

// sentEdge is the color of the frame of a comment that was sent.
func (p *Pane) sentEdge(on bool) color.Color {
	if on {
		return p.theme.Arrow
	}
	return p.theme.Border
}

// OnSent is the comment that was sent and that the cursor is on. It is false
// also while lines are chosen, and while a comment is written.
func (p *Pane) OnSent() (id string, ok bool) {
	if !p.free() || p.on == "" {
		return "", false
	}
	b := p.box(p.on)
	return p.on, b != nil && b.Sent != nil
}

// Folds reports whether the comment that is OnSent is folded to one row.
func (p *Pane) Folds() bool {
	b := p.box(p.on)
	return b != nil && b.folded
}

// Toggle opens the comment that is OnSent, or folds it again.
func (p *Pane) Toggle() {
	if _, ok := p.OnSent(); !ok {
		return
	}
	p.Dismiss()
	p.keepPlace(p.toggle)
	p.follow(p.settings.ScrollOff)
}

// toggle is Toggle without a place kept.
func (p *Pane) toggle() {
	if p.unfolded[p.on] {
		delete(p.unfolded, p.on)
	} else {
		if p.unfolded == nil {
			p.unfolded = map[string]bool{}
		}
		p.unfolded[p.on] = true
	}
	p.within = 0
	p.makeBoxes()
	p.place()
}

// sentRow is a comment that was sent and is folded.
func (p *Pane) sentRow(b *box) (draw.Line, draw.Places) {
	x, w := p.boxRoom()
	in, on := p.theme.Plain, p.on == b.ID
	run := func(t text.Line, ink color.Color) draw.Run {
		return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: in.Ground}}
	}
	arrow, says := run(text.Const("→ "), in.Faint), in.Faint
	arrow.Bold = true
	if on {
		arrow.Ink, says = p.theme.Arrow, in.Text
	}
	parts := []draw.Run{run(b.Sent.words(), in.Faint)}
	if b.Sent.Change.String() != "" {
		parts = append(parts, draw.Run{Text: b.Sent.Change, Style: p.changeStyle(b.Sent)})
	}
	if len(b.Sent.Replies) > 0 {
		word := run(Replied, in.Text)
		word.Bold = true
		if p.narrow { // there is no room for the time as well
			parts[0] = word
		} else {
			parts = append(parts, word)
		}
	}
	runs := []draw.Run{arrow}
	for i, part := range parts {
		if i > 0 {
			runs = append(runs, run(text.Const(dot), in.Faint))
		}
		runs = append(runs, part)
	}
	apart := text.Const("  ")
	if p.narrow {
		apart = text.Const(dot)
	}
	runs = append(runs, run(apart, in.Faint), run(b.Sent.First, says))

	places := draw.Places{{W: p.width - 1, H: 1, Target: boxTarget{id: b.ID}}}
	var end draw.Line
	if on && !p.narrow {
		l, at := p.drawButtons(b, true, p.buttons(b))
		if full := draw.Join(draw.Blank(2, in.Ground), l, draw.Blank(1, in.Ground)); full.Width()+20 <= w {
			end = full
			places = append(places, at.Move(x+w-full.Width()+2, 0)...)
		}
	}
	pad := draw.Blank(x, in.Ground)
	if on && x > 0 {
		pad = draw.Join(p.cursorMark(), draw.Blank(x-1, in.Ground))
	}
	return draw.Join(pad, p.pen.Fit(p.pen.Line(runs...), max(w-end.Width(), 0), in.Ground), end), places
}

// OpenReply is the comment that is OnSent when the start of its last reply is in
// sight, and else empty.
func (p *Pane) OpenReply() string {
	id, ok := p.OnSent()
	if !ok {
		return ""
	}
	b := p.box(id)
	if b.folded || len(b.replies) == 0 {
		return ""
	}
	last := b.replies[len(b.replies)-1]
	head := p.tops[b.item] + 1 + p.bodyHeight(b) - len(last.rows) - 1
	if head < p.top || head+1 >= p.top+p.height {
		return ""
	}
	return id
}
