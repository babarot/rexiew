// Package keyhelp is the popup with every key, in sections by where the keys
// work. The section of the pane it was opened from comes first and is
// unfolded, and the others can be unfolded.
//
// It is no program of its own. The screen makes one when it is opened, gives it
// a size, calls the method of what a key or the mouse asks for, and draws the
// rows that View gives in a frame. It is not for several goroutines at once.
package keyhelp

import (
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// Width is how wide the popup is with its frame, where the screen has the
// room.
const Width = 76

// What only the mouse does, for Keys.Exists, beside the actions that keys do
// too.
const (
	DragCopy   keymap.Action = "drag-copy"   // dragging over text copies it
	DragBorder keymap.Action = "drag-border" // dragging the border of the list resizes it
)

// Keys is what the popup tells of.
type Keys struct {
	Map keymap.Map
	// Exists tells the actions there are. What is said of any other is left
	// out.
	Exists func(keymap.Action) bool
	// Problems are the mistakes in the config file. Each is shown under the key
	// it is about.
	Problems config.Problems
	// From is the pane the popup was opened from, keymap.InDiff or
	// keymap.InList. Narrow is set for a screen without the list beside the
	// diff.
	From   keymap.Place
	Narrow bool
	// Pull is set in the PR tab, where one pane takes keys, and beside it is the
	// information in place of the list.
	Pull bool
	// Version is that of rexiew, as v1.2.3.
	Version string
	// News tells of a newer version, and How the way to it, in a few words. Both
	// are empty when there is none.
	News, How text.Line
}

// Popup is the list of keys. Make one with New.
type Popup struct {
	pen    draw.Pen
	theme  *theme.Theme
	keys   Keys
	width  int // with the scrollbar
	height int

	open  map[sectionID]bool
	lines []line
	top   int // the first line in sight
}

// line is a row of the popup, and the section it is the heading of, or none.
// notes is where the way to the release notes is in it, if it is there.
type line struct {
	draw.Line
	heading sectionID
	notes   draw.Place
}

// New makes a popup without a size, as it is when it is opened.
func New(t *theme.Theme, k Keys) *Popup {
	p := &Popup{theme: t, keys: k, open: map[sectionID]bool{here(k): true}}
	p.build()
	return p
}

// SetTheme changes the colors.
func (p *Popup) SetTheme(t *theme.Theme) {
	p.theme = t
	p.build()
}

// SetPen changes how text is measured.
func (p *Popup) SetPen(pen draw.Pen) {
	p.pen = pen
	p.build()
}

// SetKeys changes what the popup tells while it is open, such as when the
// config file was read again. What is folded stays so.
func (p *Popup) SetKeys(k Keys) {
	p.keys = k
	p.build()
}

// SetSize gives the popup its size, inside of its frame.
func (p *Popup) SetSize(width, height int) {
	width, height = max(width, 0), max(height, 0)
	if width == p.width {
		p.height = height
		p.scrollTo(p.top)
		return
	}
	p.width, p.height = width, height
	p.build()
}

// Title is what stands on the frame.
func (p *Popup) Title() []draw.Run {
	in := p.theme.Plain
	return []draw.Run{{Text: text.Const("keys"), Style: draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true}}}
}

func (p *Popup) build() {
	p.lines = p.layout(max(p.width-3, 0))
	p.scrollTo(p.top)
}

func (p *Popup) scrollTo(top int) { p.top = p.bar().To(top) }

// Scroll moves the rows n down, or up when n is below 0.
func (p *Popup) Scroll(n int) { p.scrollTo(p.top + n) }

// PageRows is how far a page goes: the same in every size, so that one keeps
// count of where one is.
const PageRows = 10

// Page scrolls n pages of ten rows down, or up when n is below 0.
func (p *Popup) Page(n int) { p.Scroll(n * PageRows) }

// HalfPage scrolls by half of what Page does.
func (p *Popup) HalfPage(n int) { p.Scroll(n * PageRows / 2) }

// Fold folds or unfolds the section of the first heading in sight. With none in
// sight it is the section that the rows in sight are of, whose heading comes to
// the top.
func (p *Popup) Fold() {
	for i := p.top; i < min(p.top+p.height, len(p.lines)); i++ {
		if id := p.lines[i].heading; id != none {
			p.toggle(id)
			return
		}
	}
	for i := min(p.top, len(p.lines)-1); i >= 0; i-- {
		if id := p.lines[i].heading; id != none {
			p.top = i
			p.toggle(id)
			return
		}
	}
}

func (p *Popup) toggle(id sectionID) {
	p.open[id] = !p.open[id]
	p.build()
}

// What the places of the popup are. Only the popup makes them.
type (
	headingTarget struct{ id sectionID }
	barTarget     struct{}
	notesTarget   struct{}
)

// Did is what a press did.
type Did uint8

const (
	Nothing  Did = iota
	Toggled      // a section is folded now, or no longer
	Scrolled     // the scrollbar moved the rows
	Asked        // the release notes are asked for
)

// Press does what a press at a place of the last View asks for: the heading of
// a section folds or unfolds it. The scrollbar follows the mouse when each row
// it is dragged to is pressed.
func (p *Popup) Press(h draw.Hit) Did {
	switch t := h.Target.(type) {
	case headingTarget:
		p.toggle(t.id)
		return Toggled
	case barTarget:
		p.scrollTo(p.bar().Press(h))
		return Scrolled
	case notesTarget:
		return Asked
	}
	return Nothing
}

func (p *Popup) bar() draw.Bar { return draw.Bar{Top: p.top, Room: p.height, Total: len(p.lines)} }

// View draws the popup. It changes nothing of what it shows.
func (p *Popup) View() draw.View {
	v := p.pen.Rows(p.bar(), p.width, p.theme, barTarget{}, func(n, _ int) (draw.Line, any) {
		l := p.lines[n]
		var target any
		if l.heading != none {
			target = headingTarget{l.heading}
		}
		return draw.Join(draw.Blank(1, p.theme.Plain.Ground), l.Line), target
	})
	for n := p.top; n < min(p.top+p.height, len(p.lines)); n++ {
		if at := p.lines[n].notes; at.W > 0 && at.X+1+at.W < p.width {
			v.Places = append(v.Places, draw.Places{at}.Move(1, n-p.top)...)
		}
	}
	return v
}
