package comment

import (
	"strings"

	"github.com/babarot/rexiew/internal/diff"
)

// track tells where the lines of one version of a file are in another. How a
// line ends does not count: that of the last line changes when one is added
// after it.
type track struct {
	from, to string

	// Most of two versions is the same. The lines up to head are, and those
	// from tail on, which are shift further down in to.
	head, tail, shift int
	// count is how many lines to has.
	count int
	// mid is what became of the lines between.
	mid []step
	// changed is, for each line between, how many before it are not in to.
	changed []int
}

// Trace is where lines of one version of a file are in another. ok is false when
// one of them is not there as it was, or was never in the first: there is no
// place then that is about the same code. It computes, which can take long for
// large files.
func Trace(from, to string, l Lines) (at Lines, ok bool) {
	if l.Start < 1 || l.End < l.Start || l.End > countLines(from) {
		return Lines{}, false
	}
	at, stale, ok := newTrack(from, to).lines(l)
	if stale || !ok {
		return Lines{}, false
	}
	return at, true
}

// step is what became of a line. to is the line of the other version, from 1:
// the same one, the one that took its place or, when none did, the one after.
type step struct {
	to   int
	fate fate
}

type fate uint8

const (
	kept fate = iota
	replaced
	dropped
)

func newTrack(from, to string) *track {
	t := &track{from: from, to: to}
	a, b := plain(from), plain(to)
	head := common(a, b)
	head = strings.LastIndexByte(a[:head], '\n') + 1
	t.head = strings.Count(a[:head], "\n")
	a, b = a[head:], b[head:]
	tail := len(a) - commonEnd(a, b)
	// The part that is the same can begin within a line of either. The next
	// line is whole in both.
	tail += strings.IndexByte(a[tail:], '\n') + 1
	end := a[tail:]
	a, b = a[:tail], b[:len(b)-len(end)]
	n, m := strings.Count(a, "\n"), strings.Count(b, "\n")
	t.tail, t.shift = t.head+n, m-n
	t.count = t.head + m + strings.Count(end, "\n")
	if n == 0 {
		return t
	}
	t.mid = make([]step, 0, n)
	next := t.head + 1 // the line of to after the rows seen
	rows := diff.Compare(a, b).Rows
	for i := 0; i < len(rows); {
		if rows[i].Kind == diff.Same {
			t.mid = append(t.mid, step{next, kept})
			next++
			i++
			continue
		}
		gone := i
		for i < len(rows) && rows[i].Kind == diff.Deleted {
			i++
		}
		came := i
		for i < len(rows) && rows[i].Kind == diff.Added {
			i++
		}
		for k := range came - gone {
			if i == came {
				t.mid = append(t.mid, step{next, dropped})
			} else {
				t.mid = append(t.mid, step{next + min(k, i-came-1), replaced})
			}
		}
		next += i - came
	}
	t.changed = make([]int, len(t.mid)+1)
	for i, s := range t.mid {
		t.changed[i+1] = t.changed[i]
		if s.fate != kept {
			t.changed[i+1]++
		}
	}
	return t
}

// plain is a text with "\n" at the end of every line.
func plain(s string) string {
	if strings.Contains(s, "\r\n") {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}

// block is how much is compared at once, which is many times faster than byte
// by byte.
const block = 4096

// common is how many bytes a and b begin with that are the same.
func common(a, b string) int {
	n, i := min(len(a), len(b)), 0
	for i+block <= n && a[i:i+block] == b[i:i+block] {
		i += block
	}
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// commonEnd is how many bytes a and b end with that are the same.
func commonEnd(a, b string) int {
	n, i := min(len(a), len(b)), 0
	for i+block <= n && a[len(a)-i-block:len(a)-i] == b[len(b)-i-block:len(b)-i] {
		i += block
	}
	for i < n && a[len(a)-1-i] == b[len(b)-1-i] {
		i++
	}
	return i
}

func (t *track) line(n int) step {
	switch {
	case n <= t.head:
		return step{n, kept}
	case n > t.tail:
		return step{n + t.shift, kept}
	}
	return t.mid[n-t.head-1]
}

// lines is where l went. They are stale when one of them is not in the other
// version. Lines that came in between do not make them so: all that was
// commented on is still there, and the range takes them in. ok is false when
// the other version has no line at all.
func (t *track) lines(l Lines) (to Lines, stale, ok bool) {
	first, last := t.line(l.Start), t.line(l.End)
	if len(t.mid) > 0 {
		within := func(n int) int { return min(max(n-t.head, 0), len(t.mid)) }
		stale = t.changed[within(l.End)] > t.changed[within(l.Start-1)]
	}
	if last.fate == dropped { // up to what is before it, as far as that was in the range
		last.to--
	}
	to = Lines{first.to, last.to}
	if to.End < to.Start { // nothing is left
		to.Start = min(to.Start, t.count)
		to.End = to.Start
	}
	return to, stale, t.count > 0
}
