package diffpane

import (
	"cmp"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/field"
)

// Comment is a comment on lines of the file, as its box shows it.
type Comment struct {
	// ID tells it from the others. It is empty for one that is written for the
	// first time.
	ID string
	// From and To are the first and the last row it is on, in Diff.Rows. Its
	// box is below To.
	From, To int
	// Where are the lines in words, as in cart.go:38-46.
	Where text.Line
	// Text is what it says, whatever is in it.
	Text string
	// Stale tells that its lines were rewritten since.
	Stale bool
	// Sent is set for a comment that was sent already.
	Sent *Sent
}

// MaxComment is the most bytes a comment can be written with. It is far more
// than one reads, and little enough to break into rows at every key.
const MaxComment = 64 << 10

// box is a comment between the lines.
type box struct {
	Comment
	draft bool // it is being written: its text is in the field
	// folded is for one that was sent and takes a single row.
	folded bool
	rows   []field.Row
	// replies are below those, each under a line of its own.
	replies []reply
	// above and below are the first and the last line it is on, in lines, and
	// first and last the same in items. item is its own.
	above, below      int
	first, last, item int
}

// draft is a comment that is being written.
type draft struct {
	Comment
	was   string // the text it began with
	field *field.Field
	// diff is what From and To are rows of. The box is seen only in that.
	diff *diff.Diff
}

// SetComments gives the comments of the file that is shown, when they changed
// and the file did not. They are drawn in the order of the lines, and those on
// the same line in the order given. A cursor on one that is gone is on its
// line then.
func (p *Pane) SetComments(cs []Comment) {
	p.keepPlace(func() { p.setComments(cs) })
}

func (p *Pane) setComments(cs []Comment) {
	p.content.Comments = cs
	p.checkComments()
	if !p.hasLines() {
		return
	}
	// A comment can be on lines that are folded away.
	if slices.ContainsFunc(p.folds, func(f fold) bool { return !f.open && p.endsIn(f.start, f.end) }) {
		p.build()
		return
	}
	p.makeBoxes()
	p.place()
}

// checkComments lets go of a comment that is not there any more.
func (p *Pane) checkComments() {
	there := func(id string) bool {
		return slices.ContainsFunc(p.content.Comments, func(c Comment) bool { return c.ID == id && p.canShow(c) })
	}
	if p.on != "" && !there(p.on) {
		p.on, p.within = "", 0
	}
	if p.asking.what == deleteButton && !there(p.asking.id) {
		p.asking = question{}
	}
}

func (p *Pane) canShow(c Comment) bool {
	return p.hasLines() && c.From >= 0 && c.From <= c.To && c.To < len(p.content.Diff.Rows)
}

// writing is the comment being written when its box is on the screen, else
// nil.
func (p *Pane) writing() *draft {
	if d := p.draft; d != nil && p.hasLines() && d.diff == p.content.Diff {
		return d
	}
	return nil
}

// endsIn reports whether a comment starts or ends in the rows from start up to
// end. One that goes on over all of them can do so while they are folded.
func (p *Pane) endsIn(start, end int) bool {
	in := func(c Comment) bool {
		return p.canShow(c) && (c.From >= start && c.From < end || c.To >= start && c.To < end)
	}
	d := p.writing()
	return d != nil && in(d.Comment) || slices.ContainsFunc(p.content.Comments, in)
}

// touches reports whether a comment is on any of the rows from start up to end.
func (p *Pane) touches(start, end int) bool {
	in := func(c Comment) bool { return c.From < end && c.To >= start }
	d := p.writing()
	return d != nil && in(d.Comment) || slices.ContainsFunc(p.content.Comments, in)
}

// makeBoxes breaks the comments to the width there is.
func (p *Pane) makeBoxes() {
	d := p.writing()
	if d != nil && !p.canShow(d.Comment) {
		d = nil
	}
	p.boxes = nil
	// add puts the box where its comment is drawn.
	add := func(b box) {
		b.above, b.below = p.drawnOn(b.From, b.To)
		p.boxes = append(p.boxes, b)
	}
	for _, c := range p.content.Comments {
		switch {
		case !p.canShow(c):
		case d != nil && d.ID != "" && c.ID == d.ID:
			// What is written stands in its place.
			add(box{Comment: d.Comment, draft: true})
			d = nil
		case c.Sent != nil && !p.unfolded[c.ID]:
			add(box{Comment: c, folded: true})
		default:
			says := c.Text
			if c.Sent != nil {
				says = c.Sent.Was + says
			}
			cells := max(p.boxInside()-1, 1)
			b := box{Comment: c, rows: field.Wrap(p.pen, says, cells)}
			if c.Sent != nil {
				for _, r := range c.Sent.Replies {
					b.replies = append(b.replies, reply{r.At, field.Wrap(p.pen, r.Text, cells)})
				}
			}
			add(b)
		}
	}
	if d != nil {
		add(box{Comment: d.Comment, draft: true})
	}
	slices.SortStableFunc(p.boxes, func(a, b box) int { return cmp.Compare(a.below, b.below) })
	p.sizeField()
}

// sizeField gives the field the room in its box. The box does not get higher
// than the pane, with the last row of its line, so that its buttons stay in
// sight.
func (p *Pane) sizeField() {
	if d := p.writing(); d != nil {
		d.field.SetPen(p.pen)
		frame := 2
		if p.narrow {
			frame = 1 + len(p.buttonRows(&box{Comment: d.Comment, draft: true}))
		}
		d.field.SetSize(p.boxInside(), max(p.sight()-frame-1, 1))
	}
}

// box is the box of a comment, or nil.
func (p *Pane) box(id string) *box {
	return p.boxThat(func(b *box) bool { return !b.draft && b.ID == id })
}

func (p *Pane) draftBox() *box { return p.boxThat(func(b *box) bool { return b.draft }) }

func (p *Pane) boxThat(is func(*box) bool) *box {
	for i := range p.boxes {
		if is(&p.boxes[i]) {
			return &p.boxes[i]
		}
	}
	return nil
}

// at is the item the cursor is on: a box, or a line.
func (p *Pane) at() int {
	if p.on != "" {
		if b := p.box(p.on); b != nil {
			return b.item
		}
	}
	return int(p.itemOf[p.cursor])
}

// free reports whether the cursor can go to other lines. It cannot while a
// comment is being written.
func (p *Pane) free() bool { return p.hasLines() && p.writing() == nil }

// ready is free for what a key does, which ends what a press left there.
func (p *Pane) ready() bool {
	if !p.free() {
		return false
	}
	p.Dismiss()
	return true
}

// Write opens a box to write in: a new comment when c has no ID, and else that
// comment, with the cursor after its text. The choice of lines ends with it.
// Until Done, the keys that move the cursor do nothing.
//
// It does nothing and reports false while another is being written, which can
// be out of sight: see Writing.
func (p *Pane) Write(c Comment) bool {
	if p.draft != nil {
		return false
	}
	p.keepPlace(func() {
		p.settle()
		p.choice, p.mouse, p.picked = choice{}, mouse{}, picking{}
		f := field.New(MaxComment)
		f.SetText(c.Text)
		p.draft = &draft{Comment: c, was: f.Text(), field: f, diff: p.content.Diff}
		p.on, p.within = "", 0
		if !p.canShow(c) {
			p.draft.diff = nil
			return
		}
		p.cursor = c.To
		p.build()
	})
	p.follow(p.settings.ScrollOff)
	return true
}

// Writing is the comment being written, with its text as it is now, and false
// when none is. It is there until Done, whatever is shown meanwhile.
func (p *Pane) Writing() (Comment, bool) {
	if p.draft == nil {
		return Comment{}, false
	}
	c := p.draft.Comment
	c.Text = p.draft.field.Text()
	return c, true
}

// Changed reports whether anything would be lost if what is written was dropped.
func (p *Pane) Changed() bool {
	if p.draft == nil {
		return false
	}
	s := p.draft.field.Text()
	if p.draft.ID == "" {
		return strings.TrimSpace(s) != ""
	}
	return s != p.draft.was
}

// Insert writes what was typed or pasted, also when the box is out of sight. It reports false when it was more
// than a comment can hold, and only its start went in.
func (p *Pane) Insert(s string) bool {
	if p.draft == nil {
		return true
	}
	whole := false
	p.edit(func(f *field.Field) { whole = f.Insert(s) })
	return whole
}

// Key does what a key does in the text being written, by the name Bubble Tea
// gives the key. It reports false for a key that does nothing there.
func (p *Pane) Key(name string) bool {
	if p.draft == nil {
		return false
	}
	known := false
	p.edit(func(f *field.Field) { known = f.Key(name) })
	return known
}

// edit makes a change to the text being written.
func (p *Pane) edit(change func(*field.Field)) {
	d := p.draft
	p.Dismiss()
	if p.writing() == nil {
		change(d.field)
		return
	}
	rows := d.field.Height()
	change(d.field)
	if d.field.Height() != rows { // what is above stays, and the lines below make room
		p.place()
	}
	p.follow(p.settings.ScrollOff)
}

// Done closes the box that was written in, with the comments as they are after
// that: with it in them when it was saved. The cursor is on the line. Both go
// together so that the lines do not move when a box takes the place of the
// other.
func (p *Pane) Done(cs []Comment) {
	p.keepPlace(func() {
		p.draft, p.asking = nil, question{}
		p.setComments(cs)
	})
}

// NextComment puts the cursor on the first comment below it, and reports
// whether there is one.
func (p *Pane) NextComment() bool {
	if !p.ready() {
		return false
	}
	i := p.at()
	return p.toBox(slices.IndexFunc(p.boxes, func(b box) bool { return b.item > i }))
}

// PrevComment puts the cursor on the last comment above it, and reports
// whether there is one.
func (p *Pane) PrevComment() bool {
	if !p.ready() {
		return false
	}
	i, n := p.at(), len(p.boxes)-1
	for n >= 0 && p.boxes[n].item >= i {
		n--
	}
	return p.toBox(n)
}

// FirstComment puts the cursor on the first comment of all, and reports whether
// there is any.
func (p *Pane) FirstComment() bool { return p.ready() && len(p.boxes) > 0 && p.toBox(0) }

// LastComment is FirstComment for the last one.
func (p *Pane) LastComment() bool { return p.ready() && p.toBox(len(p.boxes)-1) }

// ToComment puts the cursor on a comment, and reports whether it is here.
func (p *Pane) ToComment(id string) bool {
	if !p.ready() {
		return false
	}
	return p.toBox(slices.IndexFunc(p.boxes, func(b box) bool { return b.ID == id }))
}

func (p *Pane) toBox(n int) bool {
	if n < 0 {
		return false
	}
	p.choice = choice{}
	p.on, p.cursor, p.within = p.boxes[n].ID, p.boxes[n].To, 0
	p.follow(p.settings.ScrollOff)
	return true
}

// Here is the comment that rewriting and deleting are for: the one whose box
// the cursor is on, else the first on the cursor's line. It is false where
// there is none, and while lines are chosen. One that was sent is never here:
// see OnSent.
func (p *Pane) Here() (id string, ok bool) {
	if !p.free() || p.choice.how != ByCursor {
		return "", false
	}
	if p.on != "" {
		_, sent := p.OnSent()
		return p.on, !sent
	}
	it := p.items[p.itemOf[p.cursor]]
	if it.kind == foldItem {
		return "", false
	}
	if it.kind == blockItem {
		at := int(p.itemOf[p.cursor])
		i := slices.IndexFunc(p.boxes, func(b box) bool { return b.Sent == nil && b.first <= at && at <= b.last })
		if i < 0 {
			return "", false
		}
		return p.boxes[i].ID, true
	}
	for _, b := range p.boxes {
		if b.Sent != nil {
			continue
		}
		if b.has(int(it.a)) || it.b >= 0 && b.has(int(it.b)) {
			return b.ID, true
		}
	}
	return "", false
}

func (b *box) has(row int) bool { return b.From <= row && row <= b.To }

// button is one of the box of a comment.
type button uint8

const (
	noButton button = iota
	editButton
	deleteButton
	saveButton
	cancelButton
	dismissButton
	// These are below a line.
	commentButton
	selectButton
	clearButton
)

// question is a button that waits to be pressed once more, since what it does
// cannot be taken back.
type question struct {
	what button
	id   string    // of the comment, for delete
	key  text.Line // the key that asked, or empty for a press
}

// AskDelete is for the key that deletes: the first time it puts the cursor on
// the comment that is Here, whose button then asks for the key again by its
// name, and the second time sure is true and the comment is to be deleted.
// Dismiss ends the wait. The id is empty when there is no comment here.
func (p *Pane) AskDelete(key text.Line) (id string, sure bool) {
	was := p.asking
	p.Dismiss()
	id, ok := p.Here()
	if !ok {
		return "", false
	}
	if was.what == deleteButton && was.id == id && was.key.String() != "" {
		return id, true
	}
	if id != p.on {
		p.on, p.cursor, p.within = id, p.box(id).To, 0
	}
	p.ask(question{deleteButton, id, key})
	p.follow(p.settings.ScrollOff)
	return id, false
}

// AsksDelete reports whether the button that deletes waits for a second press or
// key.
func (p *Pane) AsksDelete() bool { return p.asking.what == deleteButton }

// ask changes what a button waits for. Its words can take another row of the
// box.
func (p *Pane) ask(q question) {
	if q == p.asking {
		return
	}
	if !p.narrow || !p.hasLines() {
		p.asking = q
		return
	}
	p.keepPlace(func() {
		p.asking = q
		p.sizeField()
		p.place()
	})
}

// EndWait ends the wait for a second press or key, as when it took too long.
func (p *Pane) EndWait() { p.ask(question{}) }

// Dismiss ends what only stands for a moment: the button below a line that was
// pressed, and the wait for a second press. The movements do it by themselves:
// call it for every other key but the one AskDelete is for.
func (p *Pane) Dismiss() {
	p.EndWait()
	p.mouse.clicked = false
	if p.mouse.offered {
		p.keepPlace(func() {
			p.mouse.offered = false
			p.place()
		})
	}
}

// settle is Dismiss before the file is laid out anyway.
func (p *Pane) settle() { p.asking, p.mouse.offered = question{}, false }
