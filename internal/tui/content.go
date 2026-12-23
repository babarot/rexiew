package tui

import (
	"errors"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// named is a file for the pane, with nothing in it yet.
func named(f changes.File) diffpane.Content {
	c := diffpane.Content{Name: text.Name(f.Path), Deleted: f.Status == git.Deleted}
	if f.OldPath != "" {
		c.From = text.Name(f.OldPath)
	}
	return c
}

// reason is why a file has no lines to show.
type reason uint8

const (
	hasLines reason = iota
	binary
	large
	noRoom // the files before it took all there is
	moved
	mode
	nothing // there is no version of it, as of what is no file
)

func why(f changes.File) reason {
	same := f.Old.ID == f.New.ID
	switch {
	case f.Skip == git.Binary:
		return binary
	case f.Skip == git.NoRoom:
		return noRoom
	case f.Skip != git.NotSkipped:
		return large
	case same && f.Status == git.Renamed:
		return moved
	case same && f.Old.Mode != f.New.Mode:
		return mode
	case f.Old == (git.Version{}) && f.New == (git.Version{}):
		return nothing
	}
	return hasLines
}

// content is a file for the pane, with its lines or why it has none.
func content(f changes.File, t *changes.Text, colors *changes.Colors) diffpane.Content {
	c := named(f)
	switch why(f) {
	case binary:
		c.Note = diffpane.Binary(size(f.Old), size(f.New))
	case noRoom:
		c.Note = diffpane.Note{Head: text.Const("Too large to show"),
			Why: []text.Line{text.Const("The changes of the files before it are as much as rexiew keeps.")}}
	case large:
		c.Note = diffpane.TooLarge(max(f.Old.Size, f.New.Size), max(f.Old.Lines, f.New.Lines), git.MaxFileBytes, git.MaxFileLines)
	case moved:
		c.Note = diffpane.Moved(c.From, c.Name)
	case mode:
		c.Note = diffpane.ModeChanged(text.Clean(f.Old.Mode).Line(), text.Clean(f.New.Mode).Line())
	default:
		c.Diff, c.Hunks, c.Pair, c.Words = &t.Diff, t.Hunks, t.Pair, t.Words
		c.Colors = colors.Row
	}
	return c
}

// size is how large a version of a file is, and -1 for one there is not.
func size(v git.Version) int64 {
	if v == (git.Version{}) {
		return -1
	}
	return v.Size
}

// nothingChanged is for a scope with no file in it.
func (m *model) nothingChanged() diffpane.Note {
	switch m.view.Scope {
	case comment.Branch:
		return diffpane.Note{Head: text.Concat(text.Const("No changes since "), text.Name(m.view.Base))}
	case comment.LastTurn:
		return diffpane.Note{Head: text.Const("The last turn changed no files")}
	case comment.Commits:
		if m.view.From == m.view.To {
			return diffpane.Note{Head: text.Const("This commit changes no files")}
		}
		return diffpane.Note{Head: text.Const("These commits change no files")}
	}
	n := diffpane.Note{Head: text.Const("No uncommitted changes")}
	if h := m.state.Head; h.ID != "" {
		n.Why = []text.Line{text.Const("The files are as in the last commit:"),
			text.Clean(h.Short + " " + h.Subject).Line()}
	}
	return n
}

// note is why there is no file to show, and false when there is one.
func (m *model) note() (diffpane.Note, bool) {
	const spinner = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
	switch {
	case m.loading() && m.spin == 0:
		return diffpane.Note{}, true
	case m.loading():
		steps, what := []rune(spinner), text.Const(" Loading changes…")
		if m.tab == filesTab {
			what = text.Const(" Loading files…")
		}
		mark := text.Code(string(steps[(m.spin-1)%len(steps)]))
		return diffpane.Note{Head: text.Concat(mark, what), Tone: diffpane.Quiet}, true
	case m.tab == filesTab:
		return m.filesNote()
	case m.noTurn():
		return m.turnNote(), true
	case m.state == nil && errors.Is(m.err, git.ErrTreeGone):
		return diffpane.Note{Head: text.Const("How the files were before this turn is lost"),
			Why: []text.Line{text.Const("Git has removed the snapshot of it, as it does after some weeks."),
				text.Const("What the agent changes in its next turn shows here.")}}, true
	case m.state == nil && errors.Is(m.err, git.ErrNoCommits):
		return diffpane.Note{Head: text.Const("No commits yet"), Why: []text.Line{text.Const("What is compared here starts at a commit.")}}, true
	case m.state == nil:
		return diffpane.Note{Head: text.Const("Could not read the changes"), Tone: diffpane.Bad,
			Why: []text.Line{text.Clean(m.err.Error()).Line(), text.Const("rexiew keeps trying by itself.")}}, true
	case m.state.TooMany > 0:
		return diffpane.Note{Head: text.Concat(draw.Grouped(m.state.TooMany), text.Const(" files changed: too many to show")),
			Why: []text.Line{
				text.Concat(text.Const("rexiew shows up to "), draw.Grouped(git.MaxFiles), text.Const(".")),
				text.Const("Generated files missing from .gitignore?"),
			}}, true
	case len(m.byPath) == 0:
		return m.nothingChanged(), true
	}
	return diffpane.Note{}, false
}

// filesNote is note for the Files tab, once its files were listed.
func (m *model) filesNote() (diffpane.Note, bool) {
	if err := m.failed(); err != nil {
		return diffpane.Note{Head: text.Const("Could not list the files"), Tone: diffpane.Bad,
			Why: []text.Line{text.Clean(err.Error()).Line(), text.Const("rexiew keeps trying by itself.")}}, true
	}
	if len(m.all.known.Paths) == 0 {
		return diffpane.Note{Head: text.Const("No files")}, true
	}
	return diffpane.Note{}, false
}
