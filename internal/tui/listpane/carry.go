package listpane

import "slices"

// spot is a row of the list by what is on it. For a folder, file is the first
// one in it.
type spot struct {
	folder string
	file   File
}

// memory is where the list was, to be there again when it is another list.
type memory struct {
	known         bool
	shown         File
	cursor, first spot
	// below is how far under the first row in sight the row is that is kept in
	// place: the marked one, or the first itself when that is not in sight.
	below int
}

func (p *Pane) spot(row int) spot {
	if at := p.rows[row]; at < 0 {
		f := p.folders[-1-at]
		return spot{f.path, p.files[f.from]}
	}
	return spot{file: p.files[p.rows[row]]}
}

func (p *Pane) memory() memory {
	if len(p.files) == 0 {
		return p.left
	}
	m := memory{known: true, shown: p.files[p.shown], cursor: p.spot(p.cursor), first: p.spot(p.top)}
	if at := p.marked(); at >= p.top && at < p.top+p.inSight() {
		m.first, m.below = p.spot(at), at-p.top
	}
	return m
}

// recall puts the list back to where it was.
func (p *Pane) recall(m memory, to finder) {
	p.shown = to.file(m.shown)
	p.cursor = p.rowOfSpot(m.cursor, to)
	if !p.flat && !p.OnFolder() {
		// The folder the cursor was on is gone, or it was on a file, which
		// was the one shown.
		p.cursor = p.rowOf[p.shown]
	}
	p.top = p.rowOfSpot(m.first, to) - m.below
	p.follow()
}

func (p *Pane) rowOfSpot(s spot, to finder) int {
	if s.folder != "" && !p.flat {
		if d := slices.IndexFunc(p.folders, func(f folder) bool { return f.path == s.folder }); d >= 0 {
			return p.folderRow[d]
		}
		// It may have been renamed.
		if d := p.folderOf[to.file(s.file)]; d >= 0 {
			return p.folderRow[d]
		}
	}
	return p.rowOf[to.file(s.file)]
}

// foldRenamed folds a folder that is new in the list when the files of a
// folded one that is gone went there.
func (p *Pane) foldRenamed(files []File, folders []folder, to finder) {
	was, is := map[string]bool{}, map[string]bool{}
	for _, f := range folders {
		was[f.path] = true
	}
	for _, f := range p.folders {
		is[f.path] = true
	}
	for _, f := range folders {
		if !p.folded[f.path] || is[f.path] {
			continue
		}
		went := false
		for _, file := range files[f.from:f.to] {
			i, ok := to.same(file)
			if !ok || p.folderOf[i] < 0 {
				continue
			}
			if d := p.folders[p.folderOf[i]].path; !was[d] {
				p.folded[d], went = true, true
			}
		}
		if went { // it is the other folder that is folded from now on
			delete(p.folded, f.path)
		}
	}
}

// finder finds what became of the files of the list before.
type finder struct {
	keys          []key
	byPath, byOld map[string]int
}

func newFinder(files []File, keys []key) finder {
	to := finder{keys: keys, byPath: make(map[string]int, len(files)), byOld: map[string]int{}}
	for i, f := range files {
		to.byPath[f.Path] = i
		if f.OldPath != "" {
			to.byOld[f.OldPath] = i
		}
	}
	return to
}

// same is the same file, by its path or after it was renamed: for the first
// time, once more, or back.
func (to finder) same(f File) (int, bool) {
	if i, ok := to.byPath[f.Path]; ok {
		return i, true
	}
	if i, ok := to.byOld[f.Path]; ok {
		return i, true
	}
	if f.OldPath == "" {
		return 0, false
	}
	if i, ok := to.byOld[f.OldPath]; ok {
		return i, true
	}
	i, ok := to.byPath[f.OldPath]
	return i, ok
}

// file is the same file, or the one that is where it was: the next, but the
// one before when only that is in the same folder.
func (to finder) file(f File) int {
	if i, ok := to.same(f); ok {
		return i
	}
	k := keyOf(f.Path)
	i, _ := slices.BinarySearchFunc(to.keys, k, key.compare)
	if i == len(to.keys) || i > 0 && to.keys[i].dir != k.dir && to.keys[i-1].dir == k.dir {
		i--
	}
	return i
}
