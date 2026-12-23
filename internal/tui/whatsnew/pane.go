// Package whatsnew is what the popup with the keys shows in their place when
// the release notes are asked for: what changed in each version, the newest
// first, and which of them runs here.
//
// It is no program of its own. The screen gives it a size and what is known,
// calls the method of what a key or the mouse asks for, and draws the rows that
// View gives in a frame. It is not for several goroutines at once.
package whatsnew

import (
	"github.com/babarot/rexiew/internal/release"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// News is what there is to tell.
type News struct {
	// Notes are nil while there are none, and Err is why the last read of them
	// failed. Without either they are still being read.
	Notes *Ready
	Err   error
	// Status tells which version is on this computer, and How the way to get a
	// newer one.
	Status release.Status
	How    text.Line
	// Updated has the settings that came with the version that runs.
	Updated release.Updated
}

// Pane is the release notes. Make one with New.
type Pane struct {
	pen    draw.Pen
	theme  *theme.Theme
	news   News
	width  int // with the scrollbar
	height int

	lines []line
	top   int // the first line in sight
}

// New makes a pane without a size.
func New(t *theme.Theme, pen draw.Pen, n News) *Pane {
	p := &Pane{theme: t, pen: pen, news: n}
	p.build()
	return p
}

// SetTheme changes the colors.
func (p *Pane) SetTheme(t *theme.Theme) {
	p.theme = t
	p.build()
}

// SetPen changes how text is measured.
func (p *Pane) SetPen(pen draw.Pen) {
	p.pen = pen
	p.build()
}

// SetNews changes what is told.
func (p *Pane) SetNews(n News) {
	p.news = n
	p.build()
}

// SetSize gives the pane its size, inside of its frame.
func (p *Pane) SetSize(width, height int) {
	width, height = max(width, 0), max(height, 0)
	if width == p.width {
		p.height = height
		p.scrollTo(p.top)
		return
	}
	p.width, p.height = width, height
	p.build()
}

func (p *Pane) build() {
	p.lines = p.layout(max(p.width-3, 1))
	p.scrollTo(p.top)
}

// Title is what stands on the frame.
func (p *Pane) Title() []draw.Run {
	in := p.theme.Plain
	return []draw.Run{{Text: text.Const("What's new"), Style: draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true}}}
}

func (p *Pane) bar() draw.Bar { return draw.Bar{Top: p.top, Room: p.height, Total: len(p.lines)} }

func (p *Pane) scrollTo(top int) { p.top = p.bar().To(top) }

// Scroll moves the rows n down, or up when n is below 0.
func (p *Pane) Scroll(n int) { p.scrollTo(p.top + n) }

// What the places of the pane are. Only the pane makes them.
type (
	linkTarget struct{ url string }
	barTarget  struct{}
)

// Press does what a press at a place of the last View asks for: the scrollbar
// moves the rows. link is where the link goes that was pressed, which is left to
// the caller, and empty when it was none.
func (p *Pane) Press(h draw.Hit) (link string, scrolled bool) {
	switch t := h.Target.(type) {
	case linkTarget:
		return t.url, false
	case barTarget:
		p.scrollTo(p.bar().Press(h))
		return "", true
	}
	return "", false
}

// View draws the pane.
func (p *Pane) View() draw.View {
	v := p.pen.Rows(p.bar(), p.width, p.theme, barTarget{}, func(n, _ int) (draw.Line, any) {
		return draw.Join(draw.Blank(1, p.theme.Plain.Ground), p.lines[n].Line), nil
	})
	for n := p.top; n < min(p.top+p.height, len(p.lines)); n++ {
		at := p.lines[n].link
		at.X++
		if at.W = min(at.W, p.width-1-at.X); at.W > 0 {
			at.Y = n - p.top
			v.Places = append(v.Places, at)
		}
	}
	return v
}
