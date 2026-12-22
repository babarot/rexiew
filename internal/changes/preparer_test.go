package changes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
)

func newPreparer() *Preparer { return NewPreparer(highlight.New(), quiet) }

// changed is the file called path with two versions, whose IDs follow from
// the texts. An empty text is for no file.
func changed(path, old, new string) File {
	version := func(s string) git.Version {
		if s == "" {
			return git.Version{}
		}
		return git.Version{ID: fmt.Sprintf("%x", s), Content: git.Content{Text: s}}
	}
	d := diff.Compare(old, new)
	return File{File: git.File{Path: path, Status: git.Modified, Old: version(old), New: version(new)}, Added: d.Added, Deleted: d.Deleted}
}

func textOf(t *testing.T, p *Preparer, f File) *Text {
	t.Helper()
	text, err := p.Text(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func colorsOf(t *testing.T, p *Preparer, f File) *Colors {
	t.Helper()
	c, err := p.Colors(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestText(t *testing.T) {
	var same strings.Builder
	for i := range 20 {
		fmt.Fprintf(&same, "line %d\n", i)
	}
	text := textOf(t, newPreparer(), changed("a.txt",
		"the first line\n"+same.String()+"end\n",
		"the 1st line\n"+same.String()+"end\nmore\n"))
	if len(text.Rows) != 24 || len(text.Hunks) != 2 {
		t.Fatalf("%d rows in %d hunks, want 24 in 2", len(text.Rows), len(text.Hunks))
	}
	if h := text.Hunks[0]; h.End != 2+contextLines || h.Folded != 0 {
		t.Errorf("the first hunk is %+v", h)
	}
	if h := text.Hunks[1]; h.Folded != 20+1-2*contextLines {
		t.Errorf("the second hunk is %+v", h)
	}
	for row, want := range map[int]string{0: "first", 1: "1st", 2: "", 23: ""} {
		var got string
		for _, s := range text.Words(row) {
			got += text.Rows[row].Text[s.Start:s.End]
		}
		if got != want {
			t.Errorf("the words of row %d are %q, want %q", row, got, want)
		}
	}
}

func TestWordsOfNewFile(t *testing.T) {
	text := textOf(t, newPreparer(), changed("a.txt", "", "one\ntwo\n"))
	if got := text.Words(1); got != nil {
		t.Errorf("Words = %v", got)
	}
}

func TestColors(t *testing.T) {
	p := newPreparer()
	f := changed("a.go", "package a\n\nvar x = 1\n", "package a\n\n// more\nfunc x() {}\n")
	text, colors := textOf(t, p, f), colorsOf(t, p, f)
	var got []string
	for _, r := range text.Rows {
		for _, s := range colors.Row(r) {
			got = append(got, fmt.Sprintf("%s:%d", r.Text[s.Start:s.End], s.Kind))
		}
	}
	want := []string{
		fmt.Sprintf("package:%d", highlight.Keyword),
		fmt.Sprintf("var:%d", highlight.Keyword), fmt.Sprintf("1:%d", highlight.Constant),
		fmt.Sprintf("// more:%d", highlight.Comment),
		fmt.Sprintf("func:%d", highlight.Keyword), fmt.Sprintf("x:%d", highlight.Function),
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("the colors are\n%q\nwant\n%q", got, want)
	}
	if c := (&Colors{}).Row(text.Rows[0]); c != nil {
		t.Errorf("no Colors have %v", c)
	}
}

// TestRenamedLanguage checks that each version is read in the language of its
// own name.
func TestRenamedLanguage(t *testing.T) {
	f := changed("a.txt", "var x = 1\nkeep\n", "var y = 1\nkeep\n")
	f.OldPath = "a.go"
	c := colorsOf(t, newPreparer(), f)
	if c.Row(diff.Row{Old: 1}) == nil || c.Row(diff.Row{New: 1}) != nil {
		t.Errorf("Colors = %+v", c)
	}
}

func TestLeftOut(t *testing.T) {
	p := newPreparer()
	f := changed("a.go", "package a\n", "package b\n")
	textOf(t, p, f)
	left := f
	left.Skip = git.NoRoom
	left.Old.Text, left.New.Text = "", ""
	if text := textOf(t, p, left); len(text.Rows) != 0 {
		t.Error("a file left out has rows")
	}
	if text, colors := p.Ready(left); text == nil || colors == nil || len(text.Rows) != 0 {
		t.Errorf("Ready = %v, %v", text, colors)
	}
	colorsOf(t, p, left)
	if textOf(t, p, f).Rows == nil || colorsOf(t, p, f).Row(diff.Row{New: 1}) == nil {
		t.Error("the file stays without its text once there is room")
	}
}

func TestReady(t *testing.T) {
	p := newPreparer()
	f := changed("a.go", "package a\n", "package b\n")
	if text, colors := p.Ready(f); text != nil || colors != nil {
		t.Errorf("before anything: %v, %v", text, colors)
	}
	text := textOf(t, p, f)
	if got, colors := p.Ready(f); got != text || colors != nil {
		t.Errorf("with the text only: %v, %v", got, colors)
	}
	colorsOf(t, p, f)
	got, colors := p.Ready(f)
	if got != text || colors == nil || colors.Row(diff.Row{Old: 1}) == nil {
		t.Errorf("with both: %v, %v", got, colors)
	}
	if textOf(t, p, f) != text {
		t.Error("the text was made again")
	}
	// A new edit leaves the colors of the old version as they were.
	edited := changed("a.go", "package a\n", "package c\n")
	if _, known := p.knownLines(first(colored(edited))); !known {
		t.Error("the old version is read again after an edit of the new one")
	}
	if text, colors := p.Ready(edited); text != nil || colors != nil {
		t.Errorf("after an edit: %v, %v", text, colors)
	}
}

func first(a, _ version) version { return a }

func TestPrepareStopped(t *testing.T) {
	p := newPreparer()
	f := changed("a.go", "package a\n", "package b\n")
	cause := errors.New("another file is shown")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	if _, err := p.Text(ctx, f); !errors.Is(err, cause) {
		t.Errorf("Text: %v", err)
	}
	if _, err := p.Colors(ctx, f); !errors.Is(err, cause) {
		t.Errorf("Colors: %v", err)
	}
	if text, colors := p.Ready(f); text != nil || colors != nil {
		t.Errorf("what was stopped is kept: %v, %v", text, colors)
	}
}

func TestKept(t *testing.T) {
	k := kept{limit: 100}
	k.put("a", 1, 40)
	k.put("b", 2, 40)
	k.get("a")
	k.put("c", 3, 40) // b was not asked for the longest
	if k.get("a") != 1 || k.get("b") != nil || k.get("c") != 3 || k.size != 80 {
		t.Errorf("a %v, b %v, c %v, size %d", k.get("a"), k.get("b"), k.get("c"), k.size)
	}
	k.put("c", 4, 10)
	if k.get("c") != 4 || k.size != 50 {
		t.Errorf("c %v, size %d", k.get("c"), k.size)
	}
	k.put("big", 5, 1000)
	if k.get("big") != 5 || k.get("a") != nil || k.size != 1000 {
		t.Errorf("the one on the screen: %v, size %d", k.get("big"), k.size)
	}
	k.put("a", 1, 40)
	if k.get("big") != nil || k.size != 40 {
		t.Errorf("after it, size %d", k.size)
	}
}

func TestPair(t *testing.T) {
	text := textOf(t, newPreparer(), changed("a.txt", "same\none\ntwo\n", "same\n1\n"))
	for row, want := range []int{-1, 3, -1, 1} {
		if got := text.Pair(row); got != want {
			t.Errorf("Pair(%d) = %d, want %d", row, got, want)
		}
	}
	if got := textOf(t, newPreparer(), changed("a.txt", "", "one\n")).Pair(0); got != -1 {
		t.Errorf("in a new file, Pair = %d", got)
	}
}

func TestNoColors(t *testing.T) {
	var c *Colors
	if got := c.Row(diff.Row{New: 1}); got != nil {
		t.Errorf("Row = %v", got)
	}
}
