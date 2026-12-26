package listpane

import "github.com/babarot/rexiew/internal/tui/draw"

// marked is the row that stands out and is kept in sight: the one the cursor
// is on, or without the focus the one of the file that is shown.
func (p *Pane) marked() int {
	if p.focused || p.flat || len(p.files) == 0 {
		return p.cursor
	}
	return p.rowOf[p.shown]
}

// tall is how many rows of the screen a row of the flat form takes: the name,
// and the folder below it. A finger is higher than one.
const tall = 2

// room is how many rows of the list the pane has the height for.
func (p *Pane) room() int {
	if p.flat {
		return max(p.height/tall, min(p.height, 1))
	}
	return p.height
}

// hasMore reports whether the last row of the screen is taken to tell how many
// files are below it. Only the flat form does, which has no scrollbar.
func (p *Pane) hasMore() bool { return p.flat && p.height > tall && p.sight.Top+p.room() < len(p.rows) }

// inSight is how many rows of the list there is room for.
func (p *Pane) inSight() int {
	if p.hasMore() {
		return (p.height - 1) / tall
	}
	return p.room()
}

func (p *Pane) bar() draw.Bar { return p.sight.Bar(len(p.rows), p.room()) }

// scrollTo is for the hand that moves the rows.
func (p *Pane) scrollTo(top int) { p.sight.Move(len(p.rows), p.room(), top) }

// follow scrolls just enough to have the marked row in sight, unless the rows
// were scrolled by hand.
func (p *Pane) follow() {
	n, at := len(p.rows), p.marked()
	if p.sight.Keep(n, p.room(), at) && p.hasMore() && at == p.sight.Top+p.inSight() { // what tells of more is on it
		p.sight.Top++
	}
}

// moved is after a key: a file the cursor is on is shown, but in the flat
// form, where it is to be chosen first.
func (p *Pane) moved() {
	p.sight.Choose()
	if !p.flat && !p.OnFolder() {
		p.shown = p.rows[p.cursor]
	}
	p.follow()
}

// Down moves the cursor n rows down, or up when n is below 0, over folders
// and files.
func (p *Pane) Down(n int) {
	if len(p.rows) == 0 {
		return
	}
	p.cursor = min(max(p.cursor+n, 0), len(p.rows)-1)
	p.moved()
}

// Wheel is Down for the wheel, which does not take the focus. Without that only
// the file that is shown stands out, and on a folder nothing would seem to happen.
// So it goes from there to the next file.
func (p *Pane) Wheel(n int) {
	if p.focused || p.flat || len(p.files) == 0 {
		p.Down(n)
		return
	}
	by := 1
	if n < 0 {
		by, n = -1, -n
	}
	for i := p.marked() + by; n > 0 && i >= 0 && i < len(p.rows); i += by {
		if p.rows[i] >= 0 {
			p.cursor = i
			p.moved()
			n--
		}
	}
	p.sight.Choose() // it can have been scrolled away, with no file to go to
	p.follow()
}

// Page moves the cursor n times the height of the list down, or up when n is
// below 0.
func (p *Pane) Page(n int) { p.Down(n * max(p.inSight(), 1)) }

// HalfPage moves the cursor by half of what Page does.
func (p *Pane) HalfPage(n int) { p.Down(n * max((p.inSight()+1)/2, 1)) }

// NextFile shows the file after the one that is shown, in the order of the
// list and also in a folder that is folded, and after the last the first. The
// cursor goes to it, or to its folder. It reports whether there is another.
func (p *Pane) NextFile() bool { return p.stepFile(1) }

// PrevFile is NextFile the other way.
func (p *Pane) PrevFile() bool { return p.stepFile(-1) }

// Beside is the files that PrevFile and NextFile go to.
func (p *Pane) Beside() (prev, next File) {
	n := len(p.files)
	if n == 0 {
		return File{}, File{}
	}
	return p.files[(p.shown-1+n)%n], p.files[(p.shown+1)%n]
}

// At is which of the n files of the list is shown, from 1 on.
func (p *Pane) At() (at, n int) { return min(p.shown+1, len(p.files)), len(p.files) }

// ShowFile shows the file with a path, with the cursor as after NextFile, and
// reports whether it is in the list.
func (p *Pane) ShowFile(path string) bool {
	i, ok := p.find(path)
	if ok {
		p.shown = i
		p.ToShown()
	}
	return ok
}

func (p *Pane) stepFile(d int) bool {
	n := len(p.files)
	if n == 0 {
		return false
	}
	p.shown = (p.shown + d + n) % n
	p.ToShown()
	return n > 1
}

// ToShown puts the cursor on the file that is shown, and that in sight. It is
// for opening the popup of a narrow screen, too.
func (p *Pane) ToShown() {
	p.sight.Choose()
	if len(p.files) > 0 {
		p.cursor = p.rowOf[p.shown]
	}
	p.follow()
}

// Fold folds the folder the cursor is on or in, with the cursor on it, and
// reports whether it did.
func (p *Pane) Fold() bool {
	d := p.folderAt(p.cursor)
	if d < 0 || p.isFolded(p.folders[d]) {
		return false
	}
	p.setFolded(d, true)
	p.moved()
	return true
}

// Unfold unfolds the folder the cursor is on, and reports whether it did.
func (p *Pane) Unfold() bool {
	d := p.folderAt(p.cursor)
	if d < 0 || !p.isFolded(p.folders[d]) {
		return false
	}
	p.setFolded(d, false)
	p.moved()
	return true
}

// folderAt is the folder that a row is, or that its file is in, and -1 for
// none.
func (p *Pane) folderAt(row int) int {
	if p.flat || row >= len(p.rows) {
		return -1
	}
	if at := p.rows[row]; at >= 0 {
		return p.folderOf[at]
	}
	return -1 - p.rows[row]
}

// Did is what enter or a press did.
type Did uint8

const (
	Nothing  Did = iota
	Toggled      // a folder is folded now, or no longer, or Asked tells of it
	Showed       // a file is shown now, or was already
	Scrolled     // the scrollbar moved the rows
)

// Enter does what enter is for where the cursor is: a folder is folded or
// unfolded, and a file is shown. For a file the focus is to go to the diff,
// or the popup to be closed.
func (p *Pane) Enter() Did {
	if len(p.rows) == 0 {
		return Nothing
	}
	did := p.enter()
	p.moved()
	return did
}

func (p *Pane) enter() Did {
	at := p.rows[p.cursor]
	if at < 0 {
		p.setFolded(-1-at, !p.isFolded(p.folders[-1-at]))
		return Toggled
	}
	p.shown = at
	return Showed
}

// Scroll moves the rows n down, or up when n is below 0, and nothing else.
// What is chosen next brings the cursor back in sight.
func (p *Pane) Scroll(n int) {
	p.scrollTo(p.sight.Top + n)
}

// What the places of the list are. Only the list makes them. A row is known by
// its path, so that a press does not reach another when the list changed after
// it was drawn.
type (
	fileTarget   struct{ path string }
	folderTarget struct{ path string }
	barTarget    struct{}
)

// OnBar reports whether a place of the View is that of the scrollbar.
func OnBar(target any) bool { _, ok := target.(barTarget); return ok }

// Press does what a press at a place of the last View asks for. A folder is
// folded or unfolded and a file is shown. The scrollbar follows the mouse when
// each row it is dragged to is pressed.
func (p *Pane) Press(h draw.Hit) Did {
	row := -1
	switch t := h.Target.(type) {
	case barTarget:
		p.scrollTo(p.bar().Press(h))
		return Scrolled
	case fileTarget:
		if i, ok := p.find(t.path); ok && p.rows[p.rowOf[i]] == i {
			row = p.rowOf[i]
		}
	case folderTarget:
		for d, f := range p.folders {
			if f.path == t.path && (!p.flat || f.ignored) {
				row = p.folderRow[d]
			}
		}
	}
	if row < 0 {
		return Nothing
	}
	p.cursor = row
	p.sight.Choose()
	did := p.enter()
	p.sight.Top = p.bar().To(p.sight.Top)
	return did
}
