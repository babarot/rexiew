package diffpane

import (
	"fmt"
	"strconv"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// Content is what the pane shows: one file.
type Content struct {
	// Name is the file, and From its name before, when it was renamed.
	Name, From text.Line
	// Deleted tells that the file is gone.
	Deleted bool
	// Diff is every line of both versions. The pane keeps it and does not
	// change it, and takes another pointer for another diff.
	Diff *diff.Diff
	// Hunks are the parts of Diff to show, with every row that changed. The
	// rows between them are folded.
	Hunks []diff.Hunk
	// Pair is the row that took the place of a row, or that it took the place
	// of, and -1 when there is none. Words are the parts of a row that differ
	// from that one. Both are asked only for what is needed, and can be nil
	// when there are none.
	Pair  func(row int) int
	Words func(row int) []diff.Span
	// Colors are the parts of the code of a row, and nil when they are not
	// known. When they come later than the text, give them to SetColors.
	Colors func(diff.Row) []highlight.Span
	// Rendered is the file as Markdown, to be shown in place of the lines, and
	// nil for one that is shown as it is.
	Rendered *Rendered
	// AsSource tells in words why the lines are shown of a file that was to be
	// rendered.
	AsSource text.Line
	// Comments are the comments on the file, by the rows of Diff.
	Comments []Comment
	// Whole tells that Diff is a file as it is and no comparison: a line has one
	// number and no mark of a change, and stands in one column.
	Whole bool
	// Note is shown in place of the lines when its Head is not empty.
	Note Note
}

// Note is what the pane says when it has no lines to show: what is going on,
// and why. What can be done about it is told where the keys are.
type Note struct {
	Head text.Line
	Why  []text.Line
	Tone Tone
	// Button is below them when it is not empty. A press on it is on a NoteButton.
	Button text.Line
	// Doing stands in place of the button while what it does goes on.
	Doing text.Line
}

// NoteButton is the target of the button of a note.
type NoteButton struct{}

// Tone is how a note is said.
type Tone uint8

const (
	Plain Tone = iota
	Bad        // something failed
	Quiet      // something is still going on
)

// Empty is the note for a file with nothing in it. The pane says it by itself
// for a diff without lines.
func Empty() Note { return Note{Head: text.Const("Empty file")} }

// Binary is the note for a file that is not text, with its sizes in bytes
// before and after. One that is below 0 is of a version there is not.
func Binary(before, after int64) Note {
	n := Note{Head: text.Const("Binary file")}
	switch {
	case before < 0 && after < 0:
	case before < 0:
		n.Why = append(n.Why, size(after))
	case after < 0:
		n.Why = append(n.Why, size(before))
	default:
		n.Why = append(n.Why, text.Concat(size(before), text.Const(" → "), size(after)))
	}
	n.Why = append(n.Why, text.Const("It has no lines to comment on."))
	return n
}

// TooLarge is the note for a file over the limits, which are told with it.
// lines is 0 when they were not counted.
func TooLarge(bytes int64, lines int, maxBytes int64, maxLines int) Note {
	is := size(bytes)
	if lines > maxLines {
		is = text.Concat(is, text.Const(", "), draw.Grouped(lines), text.Const(" lines"))
	}
	return Note{Head: text.Const("Too large to show"), Why: []text.Line{text.Concat(is,
		text.Const(". rexiew shows files up to "), size(maxBytes),
		text.Const(" and "), draw.Grouped(maxLines), text.Const(" lines."))}}
}

// ModeChanged is the note for a file of which only the mode differs.
func ModeChanged(before, after text.Line) Note {
	return Note{Head: text.Const("Only the file mode changed"),
		Why: []text.Line{text.Concat(before, text.Const(" → "), after)}}
}

// Moved is the note for a file of which only the name differs.
func Moved(from, to text.Line) Note {
	return Note{Head: text.Const("Moved, with no change inside"),
		Why: []text.Line{from, text.Concat(text.Const("→ "), to)}}
}

// Failed is the note for a file that could not be read.
func Failed(why ...text.Line) Note {
	return Note{Head: text.Const("Could not read the file"), Why: why, Tone: Bad}
}

// size is a number of bytes in the units a file manager has.
func size(n int64) text.Line {
	switch {
	case n == 1:
		return text.Const("1 byte")
	case n < 1000:
		return text.Concat(text.Int(int(n)), text.Const(" bytes"))
	}
	f, units := float64(n)/1000, "KMGTPE"
	// As it is rounded below, 999.96 KB is 1000 KB.
	for f >= 999.95 && len(units) > 1 {
		f, units = f/1000, units[1:]
	}
	s := strconv.FormatFloat(f, 'f', 1, 64)
	if len(s) > 2 && s[len(s)-2:] == ".0" {
		s = s[:len(s)-2]
	}
	return text.Code(s + " " + units[:1] + "B")
}

// Title is what stands on the frame of the pane: the file, and how much of it
// changed.
func (p *Pane) Title() []draw.Run {
	c, ink := p.content, p.theme.Plain
	run := func(t text.Line, s draw.Style) draw.Run {
		s.Ground, s.Bold = ink.Ground, true
		return draw.Run{Text: t, Style: s}
	}
	var out []draw.Run
	if c.From.String() != "" {
		out = append(out, run(text.Concat(c.From, text.Const(" → ")), draw.Style{Ink: ink.Faint}))
	}
	out = append(out, run(c.Name, draw.Style{Ink: ink.Name}))
	if !p.hasLines() {
		return out
	}
	aside := c.AsSource
	if p.Rendered() {
		aside = text.Const("rendered")
	}
	if aside.String() != "" {
		about := run(text.Concat(text.Const("  "), aside), draw.Style{Ink: ink.Faint})
		about.Bold = false
		out = append(out, about)
	}
	if c.Whole {
		return out
	}
	added := run(text.Concat(text.Const("  +"), text.Int(c.Diff.Added)), draw.Style{Ink: ink.Added})
	deleted := run(text.Concat(text.Const(" -"), text.Int(c.Diff.Deleted)), draw.Style{Ink: ink.Deleted})
	if c.Deleted {
		return append(out, run(text.Const("  deleted"), draw.Style{Ink: ink.Deleted}), deleted)
	}
	return append(out, added, deleted)
}

// foldLabel is the row that stands for the rows of f. The hunk after it is
// told as in a patch.
func foldLabel(f fold, narrow bool) text.Line {
	what := " unmodified lines"
	if narrow {
		what = " lines"
	}
	s := fmt.Sprintf("⋯ %d%s", f.end-f.start, what)
	if h := f.next; h != nil {
		s += fmt.Sprintf("  @@ -%d,%d +%d,%d @@", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
	}
	return text.Code(s)
}
