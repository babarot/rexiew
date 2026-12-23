// Package listpane is the list of the files, of those that changed or of all of
// them: folders with their files, which of them the cursor is on, which one the
// diff shows, and how it is all drawn.
//
// It is no program of its own. The screen gives it a size and the files, calls
// the method of the movement a key or the mouse asks for, and draws the rows
// that View gives. After a movement, a press or a new list it asks Shown for
// the file whose diff is to be shown. It is not for several goroutines at once.
//
// The list has two forms. Beside the diff it is a tree, where the file the
// cursor stops on is shown at once. On a narrow screen it is a popup over the
// diff, with the whole path of every file and no folders but the ignored ones,
// where a file is shown only once it is chosen.
//
// A folder that git ignores can have a hundred thousand files in it, so the list
// has only its row until the user opens it.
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
	// Ignored is one that git ignores. It is drawn faintly, and is not counted.
	Ignored bool
}

// Folder is an ignored folder. It is a row also when none of its files is in the
// list, as they are not before someone wants to see them: Asked tells of that.
type Folder struct {
	Path string // which ends with a slash
	Open bool   // what is in it is in the list
}

// folder is a folder with files of its own, or an ignored one. Its path ends
// with a slash, so it is never the same as that of a file.
type folder struct {
	path     string
	from, to int // its files in Pane.files
	ignored  bool
	open     bool // of an ignored one, in place of Pane.folded
}

// Pane is the list. Make one with New.
type Pane struct {
	pen     draw.Pen
	theme   *theme.Theme
	width   int // with the scrollbar
	height  int
	flat    bool
	focused bool
	plain   bool // every file is listed, changed or not

	files    []File // in the order of the list
	folders  []folder
	folderOf []int // of each file, or -1 for one at the top
	count    int   // for the title, or -1 when it is not known
	cut      int   // how many of those are not in the list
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
	asked   Folder // for Asked
	// left is where the list was when it had files last.
	left memory
}

// New makes a list without a size, before its files are known.
func New(t *theme.Theme) *Pane {
	return &Pane{theme: t, count: -1, folded: map[string]bool{}}
}

// NewPlain makes a list of files that are not told to have changed: it has no
// letters and no counts of lines. Give it its files with Set.
func NewPlain(t *theme.Theme) *Pane {
	p := New(t)
	p.plain = true
	return p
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

// Has reports whether a file is in the list.
func (p *Pane) Has(path string) bool {
	_, ok := p.find(path)
	return ok
}

// Paths are the files in the order of the list.
func (p *Pane) Paths() []string {
	out := make([]string, len(p.files))
	for i, f := range p.files {
		out[i] = f.Path
	}
	return out
}

// Closed is the ignored folder of the list that a path is in while what is in it
// is not in the list, and false when there is none.
func (p *Pane) Closed(path string) (folder string, ok bool) {
	for _, f := range p.folders {
		if f.ignored && !f.open && strings.HasPrefix(path, f.path) {
			return f.path, true
		}
	}
	return "", false
}

// OnFolder reports whether the cursor is on a folder, which decides what the
// keys do there.
func (p *Pane) OnFolder() bool { return p.cursor < len(p.rows) && p.rows[p.cursor] < 0 }

// SetFiles gives the files, in any order. When the list had some before, the
// cursor and the file that is shown stay what they were, also under a new
// name, and folders stay folded. In place of a file that is gone comes the one
// after it. The first list starts with its first file that is not ignored.
func (p *Pane) SetFiles(files []File) { p.Set(Prepare(files), 0) }

// Set is SetFiles for files that were prepared, which takes little time however
// many they are. cut is how many more there are that are not among them.
func (p *Pane) Set(files *Prepared, cut int) {
	p.replace(files)
	p.count, p.cut = files.count+cut, cut
}

// SetUnknown empties the list until its files are given: they are being read. It
// keeps where it was, as SetFiles tells.
func (p *Pane) SetUnknown() {
	p.replace(Prepare(nil))
	p.count, p.cut = -1, 0
}

// SetTooMany empties the list because n files changed, more than are shown.
func (p *Pane) SetTooMany(n int) {
	p.replace(Prepare(nil))
	p.count, p.cut = n, 0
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

// Prepared is files in the order of the list, with their folders. It is never
// changed. Making one of a hundred thousand files takes too long for a frame,
// and can be done by any goroutine.
type Prepared struct {
	files    []File
	folders  []folder
	folderOf []int
	count    int // without the ignored ones
	finder
}

// Prepare puts files in order, with these ignored folders among theirs.
func Prepare(files []File, ignored ...Folder) *Prepared {
	r := &Prepared{folderOf: make([]int, len(files))}
	var keys []key
	r.files, keys = sorted(files)
	// The folders come in the order of their paths, and before the files at the
	// top.
	ignored = slices.SortedFunc(slices.Values(ignored), func(a, b Folder) int { return keyOf(a.Path).compare(keyOf(b.Path)) })
	upTo := func(k key, at int) {
		for len(ignored) > 0 && (k.dir == "" || keyOf(ignored[0].Path).compare(key{dirFold: k.dirFold, dir: k.dir}) <= 0) {
			f := ignored[0]
			ignored = ignored[1:]
			r.folders = append(r.folders, folder{path: f.Path, from: at, to: at, ignored: true, open: f.Open})
		}
	}
	for i := range r.files {
		dir := keys[i].dir
		if !r.files[i].Ignored {
			r.count++
		}
		if len(ignored) > 0 {
			upTo(keys[i], i)
		}
		if n := len(r.folders); dir != "" && (n == 0 || r.folders[n-1].path != dir) {
			r.folders = append(r.folders, folder{path: dir, from: i})
		}
		r.folderOf[i] = -1
		if dir != "" {
			r.folderOf[i] = len(r.folders) - 1
			r.folders[r.folderOf[i]].to = i + 1
		}
	}
	upTo(key{}, len(r.files))
	r.finder = newFinder(r.files, keys, r.folders)
	return r
}

func (p *Pane) replace(r *Prepared) {
	was := p.memory()
	p.left = was
	old, oldFolders := p.files, p.folders
	p.files, p.folders, p.folderOf = r.files, r.folders, r.folderOf
	if _, ok := p.find(p.waiting); !ok {
		p.waiting = ""
	}
	if len(p.files) == 0 {
		p.layout()
		p.shown, p.cursor, p.top = 0, 0, 0
		return
	}
	p.foldRenamed(old, oldFolders, r.finder)
	p.layout()
	if !was.known {
		p.shown = max(slices.IndexFunc(p.files, func(f File) bool { return !f.Ignored }), 0)
		p.ToShown()
		return
	}
	p.recall(was, r.finder)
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
	add := func(i int) {
		p.rowOf[i] = len(p.rows)
		p.rows = append(p.rows, i)
	}
	top := 0 // the first file that is in no folder
	for d, f := range p.folders {
		p.folderRow[d] = len(p.rows)
		if !p.flat || f.ignored {
			p.rows = append(p.rows, -1-d)
		}
		for i := f.from; i < f.to; i++ {
			if p.flat || !p.isFolded(f) {
				add(i)
			} else {
				p.rowOf[i] = p.folderRow[d]
			}
		}
		top = f.to
	}
	for i := top; i < len(p.files); i++ {
		add(i)
	}
}

func (p *Pane) isFolded(f folder) bool {
	if f.ignored {
		return !f.open
	}
	return p.folded[f.path]
}

// Asked is the ignored folder that the last key or press was to open or close,
// once, and false when there was none. The list stays as it is until it is given
// another one with that done.
func (p *Pane) Asked() (Folder, bool) {
	f := p.asked
	p.asked = Folder{}
	return f, f.Path != ""
}

// Title is what stands on the frame: how many files there are, once it is
// known.
func (p *Pane) Title() []draw.Run {
	in := p.theme.Plain
	word := text.Const("Changes")
	if p.plain {
		word = text.Const("Files")
	}
	name := draw.Run{Text: word, Style: draw.Style{Ink: in.Heading, Ground: in.Ground, Bold: true}}
	if p.flat { // a popup has its title in the color of its frame
		name = draw.Run{Text: text.Const("files"), Style: draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true}}
	}
	if p.count < 0 {
		return []draw.Run{name}
	}
	n := draw.Grouped(p.count)
	if p.cut > 0 {
		n = text.Concat(draw.Grouped(p.count-p.cut), text.Const(" of "), n)
	}
	n = text.Concat(text.Const(" ("), n, text.Const(")"))
	return []draw.Run{name, {Text: n, Style: draw.Style{Ink: in.Faint, Ground: in.Ground, Bold: !p.flat}}}
}

// setFolded folds or unfolds folder d and puts the cursor on it.
func (p *Pane) setFolded(d int, folded bool) {
	switch f := p.folders[d]; {
	case f.ignored:
		p.asked = Folder{f.path, !folded}
	case folded:
		p.folded[f.path] = true
	default:
		delete(p.folded, f.path)
	}
	p.layout()
	p.cursor = p.folderRow[d]
}
