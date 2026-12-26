// Package diffpane is the pane that shows the diff of one file: where the
// cursor is, what is scrolled and folded away, and how it is all drawn.
//
// It is no program of its own. The screen gives it a size, the settings and a
// file, calls the method of the movement a key or the mouse asks for, and
// draws the rows that View gives. It is not for several goroutines at once.
//
// The comments are given to it from outside, as Comment, and stand in boxes
// below their lines. It does not add, change or delete any: Press and the other
// methods tell what was asked for, and the screen gives it the comments as they
// are then, with SetComments, Show or Done.
//
// A row of the diff can take several rows of the screen, and a file has up to
// a hundred thousand of them, so what is known of the whole file is worked
// out when the file, the width or a fold changes. View and the movements look
// only at what is in sight.
package diffpane

import (
	"slices"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// MinSplitWidth is the narrowest the lines of the diff can be, without the
// scrollbar, to be shown side by side.
const MinSplitWidth = 135

// sideways is how many cells a step to the left or right moves.
const sideways = 8

// Pane is the pane of the diff. Make one with New.
type Pane struct {
	pen      draw.Pen
	theme    *theme.Theme
	settings config.Diff
	width    int // with the scrollbar
	height   int
	narrow   bool

	content Content
	digits  int // of the line numbers
	// opened are the folds that were opened, by their old line numbers,
	// which stay the same while the new version is written to.
	opened []lines
	// left is the place to go back to while there are no lines to be at.
	left Place

	layout

	// cursor is the row of the diff the cursor is on. On a fold it is the
	// first row folded.
	cursor int
	// on is the comment whose box the cursor is on. The row is the last one
	// of the comment then.
	on string
	// within is the row of the screen, counted from the first of the
	// cursor's line, that is kept in sight, for a line taller than the pane.
	within int
	top    int // the first row of the screen in sight
	around Around
	across int // the cells scrolled past at the left, when lines do not wrap

	draft *draft // the comment being written, or nil
	// unfolded are the comments that were sent and are open, by ID.
	unfolded map[string]bool
	choice   choice
	asking   question
	mouse    mouse
	picked   picking
	find     finding
}

// lines is a range of line numbers, the last one included.
type lines struct{ from, to int }

// New makes a pane without a size and without a file.
func New(t *theme.Theme, s config.Diff) *Pane {
	p := &Pane{theme: t, settings: s, unfolded: map[string]bool{}}
	p.Show(Content{}, Place{})
	return p
}

// ShareOpened has the comments that were sent open in both panes, or in none of
// them. A pane that shows one takes it in with the comments it is given next.
func (p *Pane) ShareOpened(with *Pane) { p.unfolded = with.unfolded }

// SetTheme changes the colors.
func (p *Pane) SetTheme(t *theme.Theme) { p.theme = t }

// SetPen changes how text is measured.
func (p *Pane) SetPen(pen draw.Pen) {
	if pen != p.pen {
		p.relayout(func() { p.pen = pen })
	}
}

// SetSettings changes how the diff is shown: from the config file, or by a
// key that wraps lines or puts the versions side by side.
func (p *Pane) SetSettings(s config.Diff) {
	if s != p.settings {
		p.relayout(func() { p.settings = s })
	}
}

// Settings are how the diff is shown now.
func (p *Pane) Settings() config.Diff { return p.settings }

// SetSize gives the pane its size, inside of its frame. Narrow is the form for
// a screen, not a pane, that has little room: one line number, tabs of two
// cells, never side by side.
func (p *Pane) SetSize(width, height int, narrow bool) {
	width, height = max(width, 0), max(height, 0)
	switch {
	case width != p.width || narrow != p.narrow:
		p.relayout(func() { p.width, p.height, p.narrow = width, height, narrow })
	case height != p.height: // no line is broken elsewhere
		p.keepPlace(func() {
			p.height = height
			if p.writing() != nil {
				p.sizeField()
				p.place()
			}
		})
	}
}

// SetColors gives the parts of the code of the file that is shown, when they
// are found later than the text. Nothing moves.
func (p *Pane) SetColors(colors func(diff.Row) []highlight.Span) {
	p.content.Colors = colors
	for _, s := range p.long {
		s.spans = nil
	}
}

// Split reports whether the two versions are side by side, which they are not
// where the pane is too narrow for it.
func (p *Pane) Split() bool { return p.split }

// hasLines reports whether there are lines to be on, and not a note.
func (p *Pane) hasLines() bool {
	return p.content.Diff != nil && len(p.content.Diff.Rows) > 0 && p.content.Note.Head.String() == ""
}

// Place is where the pane is in a file. The zero value is the first change of
// a file not seen yet.
//
// It holds on to the Diff it was made with, to tell later where the lines went:
// about 60 bytes for each row, and the two texts, which cost nothing more for as
// long as the file is what it was. So keep one for each file, the last one, and
// drop those of files that are not shown any more.
type Place struct {
	diff           *diff.Diff
	cursor, within int
	on             string
	anchor         anchor
	across         int
	opened         []lines
	rendered       bool
}

// Place is where the pane is, to come back to it: to the same file later, or
// to what the file has become when it was read again.
func (p *Pane) Place() Place {
	if !p.hasLines() {
		return p.left
	}
	return Place{diff: p.content.Diff, cursor: p.cursor, within: p.within, on: p.on, across: p.across,
		anchor: p.anchor(), opened: slices.Clone(p.opened), rendered: p.Rendered()}
}

// Show shows a file. For one read again, at is the Place from before: the
// cursor stays on the same line of code at the same height, wherever that line
// went, and what was opened stays open. When the line is gone, the cursor is
// on what took its place.
//
// The lines being chosen go along in the same way, and end when another file is
// shown. A comment being written goes along too, and waits while another file
// or a note is shown.
func (p *Pane) Show(c Content, at Place) {
	if p.content.Diff != at.diff || at.diff == nil { // another file
		p.picked = picking{}
	}
	p.content = c
	p.opened, p.left = slices.Clone(at.opened), at
	p.cursor, p.within, p.on, p.top, p.across = 0, 0, "", 0, at.across
	p.asking, p.mouse = question{}, mouse{}
	same := p.find.diff != nil && p.find.diff == at.diff
	defer func() {
		p.look()
		if !same { // of another file
			p.find.from = p.cursor
		}
	}()
	if !p.hasLines() {
		p.build()
		return
	}
	p.digits = digitsOf(c.Diff)
	rows := []*int{&at.cursor, &at.anchor.row}
	if same {
		rows = append(rows, &p.find.from)
	}
	if ch := &p.choice; ch.how != ByCursor {
		if ch.diff != at.diff {
			*ch = choice{}
		} else {
			ch.diff = c.Diff
			rows = append(rows, &ch.from, &ch.to, &ch.start)
		}
	}
	if d := p.draft; d != nil && d.diff != nil && d.diff == at.diff {
		d.diff = c.Diff
		rows = append(rows, &d.From, &d.To)
	}
	if p.picked.Held() {
		rows = append(rows, p.picked.Lines()...)
	}
	if at.diff == nil {
		p.build()
		p.cursor = p.firstChange()
		p.follow(p.settings.ScrollOff)
		return
	}
	if at.diff != c.Diff {
		was := make([]int, len(rows))
		for i, r := range rows {
			was[i] = *r
		}
		for i, r := range carry(at.diff, c.Diff, was) {
			*rows[i] = r
		}
	}
	p.cursor, p.within, p.on = at.cursor, at.within, at.on
	if d := p.writing(); d != nil {
		// A deleted line and a new one can have passed each other.
		d.From, d.To = min(d.From, d.To), max(d.From, d.To)
		p.cursor, p.within, p.on = d.To, 0, ""
	}
	p.checkComments()
	p.build()
	if at.rendered { // where every line is in sight
		p.unfold(p.cursor)
	}
	p.restore(at.anchor)
}

func (p *Pane) firstChange() int {
	if len(p.content.Hunks) == 0 {
		return 0
	}
	if p.blocks != nil {
		return max(p.changeFrom(0, 1), 0)
	}
	return max(p.nextChange(-1), 0)
}

// Cursor is what the cursor is on.
type Cursor struct {
	// Row is the row in Diff.Rows, and the first of them on a fold and on a
	// block. Side by side it is the one of the pair that was pressed, else the new one.
	Row int
	// Old and New are its line numbers, and 0 on the side it is not on.
	Old, New int
	// Folded is how many lines the fold it is on hides, or 0.
	Folded int
	// Comment is the ID of the comment whose box it is on, or empty. Row is
	// the last row of that comment then.
	Comment string
}

// Cursor is what the cursor is on, and false when there are no lines.
func (p *Pane) Cursor() (Cursor, bool) {
	if !p.hasLines() {
		return Cursor{}, false
	}
	row, _ := p.reach(p.cursor)
	r := p.content.Diff.Rows[row]
	c := Cursor{Row: row, Old: r.Old, New: r.New, Comment: p.on}
	if it := p.items[p.itemOf[p.cursor]]; it.kind == foldItem {
		c.Folded = int(it.b - it.a)
	}
	return c, true
}
