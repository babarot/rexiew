package diffpane

import (
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/text"
)

// TestWhole draws a file that is not compared: one number for a line, no marks,
// and one column also when two are asked for.
func TestWhole(t *testing.T) {
	src := "a\nb\nc\n"
	d := diff.Compare(src, src)
	c := Content{Name: text.Name("a.txt"), Diff: d, Hunks: []diff.Hunk{{End: len(d.Rows)}}, Whole: true}
	p := show(t, c, splitView(), 200, 10)
	if p.split {
		t.Error("it is side by side")
	}
	var got []string
	for _, l := range p.View().Lines {
		got = append(got, strings.TrimRight(l.Plain(), " "))
	}
	if want := "▎   1  a|    2  b|    3  c"; strings.TrimRight(strings.Join(got, "|"), "|") != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// TestToLine goes to a line by its number now, also in a fold, and to the last
// line when the file ends before it.
func TestToLine(t *testing.T) {
	c := long(t)
	p := show(t, c, settings(), 80, 12)
	last := 0
	for _, r := range c.Diff.Rows {
		last = max(last, r.New)
	}
	for ask, want := range map[int]int{1: 1, 20: 20, last: last, last + 100: last} {
		p.ToLine(ask)
		at, ok := p.Cursor()
		if !ok || c.Diff.Rows[at.Row].New != want {
			t.Errorf("asked for %d the cursor is on %+v, want %d", ask, c.Diff.Rows[at.Row], want)
		}
		if p.Folded(at.Row) {
			t.Errorf("line %d is still folded", want)
		}
	}
}
