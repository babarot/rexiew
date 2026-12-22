// Package diff finds what changed between two versions of a text, as the
// rows a screen shows: line by line, and word by word within a line.
//
// The text in the rows is the file's own and is not fit to draw as it is;
// that is for the text package.
package diff

import (
	"strings"

	zdiff "znkr.io/diff"
	"znkr.io/diff/textdiff"
)

// Kind tells a line kept, deleted or added.
type Kind uint8

const (
	Same Kind = iota
	Deleted
	Added
)

// Row is one line of either version, or of both when it is the same.
type Row struct {
	Kind Kind
	// Old and New are the line's numbers, from 1, and 0 on the side it is
	// not on.
	Old, New int
	// Text is the line without its ending.
	Text string
	// End is the ending: "\n", "\r\n", or "" on a last line that has none.
	// Two lines whose Text is the same still differ when their End does.
	End string
}

// Diff is every line of two versions of a text. In a run of changes, the
// lines deleted come before the lines added.
type Diff struct {
	Rows []Row
	// Added and Deleted count the rows of these kinds.
	Added, Deleted int
}

// Compare finds the lines that differ. Only "\n" ends a line, as in Git: a
// "\r" before it is part of the ending, and any other is part of the text.
//
// The counts agree with git diff --numstat for nearly every file. Where they
// do not, Git found fewer lines in common: it takes short cuts unless told
// --minimal, and diff.algorithm changes what it looks for. Added less Deleted
// is always the same as Git's.
//
// It cannot be stopped, and the time it takes grows with the number of lines:
// leave out files of too many lines before calling it.
func Compare(old, new string) *Diff {
	edits := textdiff.Edits(old, new, textdiff.IndentHeuristic())
	d := &Diff{Rows: make([]Row, len(edits))}
	for i, e := range edits {
		r := Row{Old: e.LineNoX + 1, New: e.LineNoY + 1} // -1 on the side it is not on
		switch e.Op {
		case zdiff.Delete:
			r.Kind = Deleted
			d.Deleted++
		case zdiff.Insert:
			r.Kind = Added
			d.Added++
		}
		r.Text, r.End = cutEnd(e.Line)
		d.Rows[i] = r
	}
	return d
}

func cutEnd(line string) (text, end string) {
	text, ok := strings.CutSuffix(line, "\n")
	if ok {
		text = strings.TrimSuffix(text, "\r")
	}
	return text, line[len(text):]
}

// Hunk is a part of the rows to show: one or more runs of changes, with the
// same lines around them. The rows between two hunks are folded.
type Hunk struct {
	// Start and End are the range in Diff.Rows.
	Start, End int
	// Folded is how many rows are hidden between the hunk before, or the
	// top, and this one.
	Folded int
	// The lines it covers in each version, as in the @@ line of a patch:
	// with none on a side, the start is the line before, or 0.
	OldStart, OldLines int
	NewStart, NewLines int
}

// Hunks groups the changes, each with up to context same lines before and
// after it, and none when nothing changed. A single line is not folded,
// since the row that tells of it would take as much room. What is folded
// after the last hunk is the rows from its End on.
func (d *Diff) Hunks(context int) []Hunk {
	context = min(max(context, 0), len(d.Rows))
	var hs []Hunk
	for i := 0; i < len(d.Rows); {
		if d.Rows[i].Kind == Same {
			i++
			continue
		}
		start := max(i-context, 0)
		for i < len(d.Rows) && d.Rows[i].Kind != Same {
			i++
		}
		end := min(i+context, len(d.Rows))
		shown := 0
		if len(hs) > 0 {
			shown = hs[len(hs)-1].End
		}
		if start-shown <= 1 {
			start = shown
		}
		if len(d.Rows)-end == 1 {
			end++
		}
		if len(hs) > 0 && start <= shown {
			hs[len(hs)-1].End = end
			continue
		}
		hs = append(hs, Hunk{Start: start, End: end, Folded: start - shown})
	}

	old, cur, i := 0, 0, 0 // the lines before row i
	count := func(to int) (oldLines, newLines int) {
		for ; i < to; i++ {
			if d.Rows[i].Old != 0 {
				oldLines++
			}
			if d.Rows[i].New != 0 {
				newLines++
			}
		}
		return oldLines, newLines
	}
	for k := range hs {
		h := &hs[k]
		o, n := count(h.Start)
		old, cur = old+o, cur+n
		h.OldLines, h.NewLines = count(h.End)
		h.OldStart, h.NewStart = old+min(h.OldLines, 1), cur+min(h.NewLines, 1)
		old, cur = old+h.OldLines, cur+h.NewLines
	}
	return hs
}

// Pair is one line of the split view: the row on the left and the row on the
// right, as indexes in Diff.Rows, and -1 where there is none.
type Pair struct{ Old, New int }

// Pairs puts the rows from start up to end, a range within Rows such as a
// hunk's, side by side. A same row is on
// both sides. In a run of changes, the first line deleted is beside the
// first added and so on, and the longer side goes on alone. Those are also
// the pairs to give to Inline, in the unified view too.
func (d *Diff) Pairs(start, end int) []Pair {
	ps := make([]Pair, 0, end-start)
	for i := start; i < end; {
		if d.Rows[i].Kind == Same {
			ps = append(ps, Pair{i, i})
			i++
			continue
		}
		del := i
		for i < end && d.Rows[i].Kind == Deleted {
			i++
		}
		add := i
		for i < end && d.Rows[i].Kind == Added {
			i++
		}
		for n := range max(add-del, i-add) {
			p := Pair{del + n, add + n}
			if p.Old >= add {
				p.Old = -1
			}
			if p.New >= i {
				p.New = -1
			}
			ps = append(ps, p)
		}
	}
	return ps
}
