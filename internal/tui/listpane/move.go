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

// hasMore reports whether the last row in sight is taken to tell how many
// files are below it. Only the flat form does, which has no scrollbar.
func (p *Pane) hasMore() bool { return p.flat && p.height >= 3 && p.top+p.height < len(p.rows) }

// inSight is how many rows of the list there is room for.
func (p *Pane) inSight() int {
	if p.hasMore() {
		return p.height - 1
	}
	return p.height
}

func (p *Pane) bar() draw.Bar { return draw.Bar{Top: p.top, Room: p.height, Total: len(p.rows)} }

func (p *Pane) scrollTo(top int) { p.top = p.bar().To(top) }

// follow scrolls just enough to have the marked row in sight, unless the rows
// were scrolled by hand.
func (p *Pane) follow() {
	p.scrollTo(p.top)
	if p.free || p.height == 0 {
		return
	}
	at := p.marked()
	if at < p.top {
		p.scrollTo(at)
	}
	for at >= p.top+p.inSight() { // twice, when a row is taken at the end
		p.scrollTo(at - p.inSight() + 1)
	}
}

// moved is after a key: a file the cursor is on is shown, but in the flat
// form, where it is to be chosen first.
func (p *Pane) moved() {
	p.free, p.waiting = false, ""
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
	p.free, p.waiting = false, ""
	if len(p.files) > 0 {
		p.cursor = p.rowOf[p.shown]
	}
	p.follow()
}

// Fold folds the folder the cursor is on or in, with the cursor on it, and
// reports whether it did.
func (p *Pane) Fold() bool {
	p.waiting = ""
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
	p.waiting = ""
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
	Waits        // a file of the popup waits for the second press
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
// The next key brings the cursor back in sight.
func (p *Pane) Scroll(n int) {
	p.free = true
	p.scrollTo(p.top + n)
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
// folded or unfolded and a file is shown, in the popup of a narrow screen only
// by the second press on it. The scrollbar follows the mouse when each row it
// is dragged to is pressed.
func (p *Pane) Press(h draw.Hit) Did {
	row := -1
	switch t := h.Target.(type) {
	case barTarget:
		p.free = true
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
	first := p.waiting
	p.waiting = ""
	if row < 0 {
		return Nothing
	}
	p.cursor, p.free = row, false
	if path := p.pathOf(row); p.flat && first != path {
		p.waiting = path
		return Waits
	}
	did := p.enter()
	p.scrollTo(p.top)
	return did
}

func (p *Pane) pathOf(row int) string {
	if at := p.rows[row]; at < 0 {
		return p.folders[-1-at].path
	}
	return p.files[p.rows[row]].Path
}

// StopWaiting forgets the first of two presses, when the second did not come
// in time.
func (p *Pane) StopWaiting() { p.waiting = "" }
