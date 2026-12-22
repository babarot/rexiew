package diffpane

import (
	"sort"
	"strings"

	"github.com/babarot/rexiew/internal/diff"
)

// carry finds rows of one diff in another of the same file, read again. A
// line is followed as Git follows one, by what changed around it, and not by
// looking for the same text: a "}" is in a file many times. A line that is
// gone is where what took its place is.
func carry(from, to *diff.Diff, rows []int) []int {
	out := make([]int, len(rows))
	var sides [2]*follower // by the old version and by the new
	for i, row := range rows {
		// The new version first: it is the one that is being written to. A
		// line that was deleted, or whose file was, is only in the old.
		lines := [2]int{from.Rows[row].Old, from.Rows[row].New}
		for side := 1; side >= 0; side-- {
			if lines[side] == 0 {
				continue
			}
			if sides[side] == nil {
				sides[side] = newFollower(from, to, side)
			}
			if len(sides[side].to) > 0 {
				out[i] = sides[side].row(lines[side] - 1)
				break
			}
		}
	}
	return out
}

// follower tells where the lines of one version went in another.
type follower struct {
	from, to   []string
	rows       []int // of the diff, for each line of to
	head, tail int   // lines at the start and the end that are the same
	// marks are the lines between that show the way when those are many. They
	// are nil until asked for.
	marks []mark
}

// mark is a line that is at from in one version and at to in the other.
type mark struct{ from, to int }

// maxCompared is the most lines, of both versions together, that are compared
// to find where one of them went. The time that takes can grow with the square
// of it, and a frame waits.
const maxCompared = 4_000

func newFollower(from, to *diff.Diff, side int) *follower {
	f := &follower{}
	f.from, _ = version(from, side)
	f.to, f.rows = version(to, side)
	n := min(len(f.from), len(f.to))
	for f.head < n && f.from[f.head] == f.to[f.head] {
		f.head++
	}
	for f.tail < n-f.head && f.from[len(f.from)-1-f.tail] == f.to[len(f.to)-1-f.tail] {
		f.tail++
	}
	return f
}

// version is the lines of the old version, side 0, or the new, and the row of
// each.
func version(d *diff.Diff, side int) (text []string, rows []int) {
	text, rows = make([]string, 0, len(d.Rows)), make([]int, 0, len(d.Rows))
	for i, r := range d.Rows {
		if side == 0 && r.Old != 0 || side == 1 && r.New != 0 {
			// The ending tells nothing about where a line is, and a line
			// added after the last changes it.
			text, rows = append(text, r.Text), append(rows, i)
		}
	}
	return text, rows
}

// row is the row of the new diff for a line, counted from 0. There must be
// lines in the new version.
func (f *follower) row(line int) int {
	switch {
	case line < f.head:
	case line >= len(f.from)-f.tail:
		line += len(f.to) - len(f.from)
	default:
		line = f.between(line)
	}
	return f.rows[min(line, len(f.rows)-1)]
}

// between is where a line went that is neither in the head nor in the tail.
func (f *follower) between(line int) int {
	start := mark{f.head, f.head}
	end := mark{len(f.from) - f.tail, len(f.to) - f.tail}
	if f.marks == nil && end.from+end.to-start.from-start.to > maxCompared {
		f.marks = marks(f.from[:end.from], f.to[:end.to], f.head)
	}
	i := sort.Search(len(f.marks), func(i int) bool { return f.marks[i].from > line })
	if i < len(f.marks) {
		end = f.marks[i]
	}
	if i > 0 {
		start = f.marks[i-1]
	}
	from, to := f.from[start.from:end.from], f.to[start.to:end.to]
	line -= start.from
	if len(from)+len(to) > maxCompared {
		// Few lines here are unlike the others, so it does not tell much
		// which of them it is.
		return start.to + min(line, max(len(to)-1, 0))
	}
	return start.to + follow(from, to)[line]
}

// marks are lines from head on that are in both versions once, as many as are
// in the same order in both.
func marks(from, to []string, head int) []mark {
	type count struct{ from, to, at int }
	seen := make(map[string]count, len(from)-head)
	for _, s := range from[head:] {
		c := seen[s]
		c.from++
		seen[s] = c
	}
	for i, s := range to[head:] {
		if c, ok := seen[s]; ok {
			c.to, c.at = c.to+1, head+i
			seen[s] = c
		}
	}
	// The longest run in order: ends[n] is the mark that ends one of n+1
	// marks at the earliest line of to, and before is the mark before each.
	var all []mark
	var ends, before []int
	for i, s := range from[head:] {
		c := seen[s]
		if c.from != 1 || c.to != 1 {
			continue
		}
		n := sort.Search(len(ends), func(n int) bool { return all[ends[n]].to > c.at })
		last := -1
		if n > 0 {
			last = ends[n-1]
		}
		if n == len(ends) {
			ends = append(ends, 0)
		}
		ends[n] = len(all)
		all, before = append(all, mark{head + i, c.at}), append(before, last)
	}
	out := make([]mark, len(ends))
	if len(ends) > 0 {
		for n, i := len(ends)-1, ends[len(ends)-1]; n >= 0; n, i = n-1, before[i] {
			out[n] = all[i]
		}
	}
	return out
}

// follow is the line of to that each line of from is at, or is replaced by.
// It can be the one after the last.
func follow(from, to []string) []int {
	out := make([]int, 0, len(from))
	if len(to) == 0 {
		return append(out, make([]int, len(from))...)
	}
	d := diff.Compare(whole(from), whole(to))
	next := 0 // the line of to after the rows seen
	for i := 0; i < len(d.Rows); {
		if d.Rows[i].Kind == diff.Same {
			out = append(out, next)
			next++
			i++
			continue
		}
		gone := i
		for i < len(d.Rows) && d.Rows[i].Kind == diff.Deleted {
			i++
		}
		came := i
		for i < len(d.Rows) && d.Rows[i].Kind == diff.Added {
			i++
		}
		for n := range came - gone {
			out = append(out, next+max(min(n, i-came-1), 0))
		}
		next += i - came
	}
	return out
}

func whole(lines []string) string { return strings.Join(lines, "\n") + "\n" }
