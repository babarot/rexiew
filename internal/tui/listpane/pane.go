// Package listpane is the list of the changed files: folders with their files,
// which of them the cursor is on, which one the diff shows, and how it is all
// drawn.
//
// It is no program of its own. The screen gives it a size and the files, calls
// the method of the movement a key or the mouse asks for, and draws the rows
// that View gives. After a movement, a press or a new list it asks Shown for
// the file whose diff is to be shown. It is not for several goroutines at once.
//
// The list has two forms. Beside the diff it is a tree, where the file the
// cursor stops on is shown at once. On a narrow screen it is a popup over the
// diff, with the whole path of every file and no folders, where a file is
// shown only once it is chosen.
package listpane

import (
	"cmp"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// Kind is what happened to a file.
type Kind uint8

const (
	Modified Kind = iota
	Added
	Deleted
	Renamed
)

// File is a file of the list.
type File struct {
	// Path is as Git has it, and no other file of the list has the same.
	// OldPath is the one from before, for a renamed file.
	Path, OldPath  string
	Kind           Kind
	Added, Deleted int
	// Word stands in place of the two counts when it is not empty, for a file
	// without lines to show, such as "binary".
	Word text.Line
}

// folder is a folder with files of its own. Its path ends with a slash, so it
// is never the same as that of a file.
type folder struct {
	path     string
	from, to int // its files in Pane.files
}

// Pane is the list. Make one with New.
type Pane struct {
	pen     draw.Pen
	theme   *theme.Theme
	width   int // with the scrollbar
	height  int
	flat    bool
	focused bool

	files    []File // in the order of the list
	folders  []folder
	folderOf []int // of each file, or -1 for one at the top
	count    int   // for the title, or -1 when it is not known
	comments map[string]int
	// folded has the paths of the folders that are folded, also of those not
	// in the list now, which may be back with the next one.
	folded map[string]bool

	// rows are the rows in sight or scrolled away: a file by its index, a
	// folder by -1 minus its index.
	rows []int
	// rowOf is the row of each file, or that of its folder when it is folded.
	rowOf     []int
	folderRow []int

	shown  int // the file that is shown
	cursor int // a row; in the tree it is a folder or the file that is shown
	top    int // the first row in sight
	// free is set while the wheel or the scrollbar has moved the rows, so that
	// nothing brings the cursor back in sight until a key does.
	free bool
	// waiting is the path of the file pressed once in the flat form.
	waiting string
	// left is where the list was when it had files last.
	left memory
}

// New makes a list without a size, before its files are known.
func New(t *theme.Theme) *Pane {
	return &Pane{theme: t, count: -1, folded: map[string]bool{}}
}

// SetTheme changes the colors.
func (p *Pane) SetTheme(t *theme.Theme) { p.theme = t }

// SetPen changes how text is measured.
func (p *Pane) SetPen(pen draw.Pen) { p.pen = pen }

// SetSize gives the list its size, inside of its frame. Flat is the form for a
// narrow screen; going from one form to the other puts the cursor on the file
// that is shown.
func (p *Pane) SetSize(width, height int, flat bool) {
	p.width, p.height = max(width, 0), max(height, 0)
	if flat != p.flat {
		p.flat = flat
		p.layout()
		p.ToShown()
		return
	}
	p.follow()
}

// SetFocused tells whether the keys go to the list. With the focus the cursor
// is marked and kept in sight, without it the file that is shown is. On a
// press, call Press first, so that the rows do not move away under the mouse.
func (p *Pane) SetFocused(focused bool) {
	if focused != p.focused {
		p.focused = focused
		p.follow()
	}
}

// SetComments gives how many comments the files have, by their path. The map
// is not to be changed afterwards.
func (p *Pane) SetComments(n map[string]int) { p.comments = n }

// Rows is how many rows the whole list has, for the height of the popup.
func (p *Pane) Rows() int { return len(p.rows) }

// Shown is the file whose diff is to be shown, and false when there is none.
func (p *Pane) Shown() (File, bool) {
	if len(p.files) == 0 {
		return File{}, false
	}
	return p.files[p.shown], true
}

// Paths are the files in the order of the list.
func (p *Pane) Paths() []string {
	out := make([]string, len(p.files))
	for i, f := range p.files {
		out[i] = f.Path
	}
	return out
}

// OnFolder reports whether the cursor is on a folder, which decides what the
// keys do there.
func (p *Pane) OnFolder() bool { return p.cursor < len(p.rows) && p.rows[p.cursor] < 0 }

// SetFiles gives the files, in any order. When the list had some before, the
// cursor and the file that is shown stay what they were, also under a new
// name, and folders stay folded. In place of a file that is gone comes the one
// after it. The first list starts with its first file.
func (p *Pane) SetFiles(files []File) {
	p.replace(files)
	p.count = len(files)
}

// SetUnknown empties the list until its files are given: they are being read. It
// keeps where it was, as SetFiles tells.
func (p *Pane) SetUnknown() {
	p.replace(nil)
	p.count = -1
}

// SetTooMany empties the list because n files changed, more than are shown.
func (p *Pane) SetTooMany(n int) {
	p.replace(nil)
	p.count = n
}

// parts are the folder of a path with its slash, or "" at the top, and the
// name in it.
func parts(path string) (dir, base string) {
	i := strings.LastIndexByte(path, '/') + 1
	return path[:i], path[i:]
}

// key is what the list is sorted by: the folders by name, and the files at the
// top after them. Upper and lower case are told apart only between names that
// are else the same.
type key struct{ dirFold, dir, baseFold, base string }

func keyOf(path string) key {
	dir, base := parts(path)
	return key{strings.ToLower(dir), dir, strings.ToLower(base), base}
}

func (k key) compare(o key) int {
	if (k.dir == "") != (o.dir == "") {
		if k.dir == "" {
			return 1
		}
		return -1
	}
	return cmp.Or(
		strings.Compare(k.dirFold, o.dirFold), strings.Compare(k.dir, o.dir),
		strings.Compare(k.baseFold, o.baseFold), strings.Compare(k.base, o.base))
}

// sorted is files in the order of the list, with their keys.
func sorted(files []File) ([]File, []key) {
	type entry struct {
		key
		at int
	}
	es := make([]entry, len(files))
	for i, f := range files {
		es[i] = entry{keyOf(f.Path), i}
	}
	slices.SortFunc(es, func(a, b entry) int { return a.compare(b.key) })
	out, keys := make([]File, len(es)), make([]key, len(es))
	for i, e := range es {
		out[i], keys[i] = files[e.at], e.key
	}
	return out, keys
}

func (p *Pane) replace(files []File) {
	was := p.memory()
	p.left = was
	old := p.files
	oldFolders := p.folders
	var keys []key
	p.files, keys = sorted(files)
	p.folders, p.folderOf = nil, make([]int, len(p.files))
	for i := range p.files {
		dir := keys[i].dir
		if n := len(p.folders); dir != "" && (n == 0 || p.folders[n-1].path != dir) {
			p.folders = append(p.folders, folder{path: dir, from: i})
		}
		p.folderOf[i] = -1
		if dir != "" {
			p.folderOf[i] = len(p.folders) - 1
			p.folders[p.folderOf[i]].to = i + 1
		}
	}
	if _, ok := p.find(p.waiting); !ok {
		p.waiting = ""
	}
	if len(p.files) == 0 {
		p.layout()
		p.shown, p.cursor, p.top = 0, 0, 0
		return
	}
	to := newFinder(p.files, keys)
	p.foldRenamed(old, oldFolders, to)
	p.layout()
	if !was.known {
		p.shown = 0
		p.ToShown()
		return
	}
	p.recall(was, to)
}

// find is the file with a path.
func (p *Pane) find(path string) (int, bool) {
	k := keyOf(path)
	return slices.BinarySearchFunc(p.files, k, func(f File, k key) int { return keyOf(f.Path).compare(k) })
}

// layout works out the rows from the files and what is folded.
func (p *Pane) layout() {
	p.rows, p.rowOf = make([]int, 0, len(p.files)+len(p.folders)), make([]int, len(p.files))
	p.folderRow = make([]int, len(p.folders))
	for i := range p.files {
		d := p.folderOf[i]
		if p.flat || d < 0 {
			p.rowOf[i] = len(p.rows)
			p.rows = append(p.rows, i)
			continue
		}
		f := p.folders[d]
		if i == f.from {
			p.folderRow[d] = len(p.rows)
			p.rows = append(p.rows, -1-d)
		}
		p.rowOf[i] = p.folderRow[d]
		if !p.folded[f.path] {
			p.rowOf[i] = len(p.rows)
			p.rows = append(p.rows, i)
		}
	}
}

// Title is what stands on the frame: how many files there are, once it is
// known.
func (p *Pane) Title() []draw.Run {
	in := p.theme.Plain
	name := draw.Run{Text: text.Const("Changes"), Style: draw.Style{Ink: in.Heading, Ground: in.Ground, Bold: true}}
	if p.flat { // a popup has its title in the color of its frame
		name = draw.Run{Text: text.Const("files"), Style: draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true}}
	}
	if p.count < 0 {
		return []draw.Run{name}
	}
	n := text.Concat(text.Const(" ("), draw.Grouped(p.count), text.Const(")"))
	return []draw.Run{name, {Text: n, Style: draw.Style{Ink: in.Faint, Ground: in.Ground, Bold: !p.flat}}}
}

// setFolded folds or unfolds folder d and puts the cursor on it.
func (p *Pane) setFolded(d int, folded bool) {
	if folded {
		p.folded[p.folders[d].path] = true
	} else {
		delete(p.folded, p.folders[d].path)
	}
	p.layout()
	p.cursor = p.folderRow[d]
}
