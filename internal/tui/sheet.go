package tui

import (
	"time"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// sheet is one file as it is shown: its lines, the pane they are in, what is
// written on them, and what is asked for of it. All of it is reached through one
// pointer, so that a comment cannot get the file of one and the lines of another.
//
// Each tab has its own, for as long as the program runs. It is never set back to
// its zero value: the numbers of what was asked for would begin again, and an
// answer for the file before be taken for one of this.
type sheet struct {
	// chosen is the file to show, and shown the one the pane has. They differ
	// while the lines of the chosen one are being prepared: until then the
	// pane keeps what it has, so that nothing flickers.
	chosen, shown changes.File
	// lines is what the pane has of the file shown, or nil.
	lines *changes.Text
	diff  *diffpane.Pane

	// page is the comments of the file, as the pane has them, and sentPage those
	// that were sent.
	page, sentPage *comment.Page
	// draft is what the pane writes in, while it does.
	draft comment.Draft

	pressed time.Time // when the pane was pressed last

	asked latest // the text of a file, and then its colors
	slow  timer  // for that text

	asMarkdown
}

// asMarkdown is a file shown as Markdown.
type asMarkdown struct {
	// md is the file, or why it cannot be shown so, and nil while it is shown as
	// its source for another reason.
	md *changes.Markdown
	// splitting tells that the file shown is being split, and came is what
	// that gave.
	splitting bool
	came      markdownMsg
	splits    latest // the blocks, and then the colors of their code
	// toldSource is the file that the user was told of why it is not rendered.
	toldSource string
}

// newSheets makes the sheets of the two tabs.
func newSheets(t *theme.Theme, s config.Diff) (*sheet, *sheet) {
	a, b := &sheet{diff: diffpane.New(t, s)}, &sheet{diff: diffpane.New(t, s)}
	b.diff.ShareOpened(a.diff)
	return a, b
}

// sheets are all there are, the one on the screen first. How a file is drawn is
// the same in all of them, so whatever changes that goes to each.
func (m *model) sheets() []*sheet { return append(m.desk.sheets(), m.away.sheets()...) }

// setDiff changes how the diffs are shown.
func (m *model) setDiff(d config.Diff) {
	for _, s := range m.sheets() {
		s.diff.SetSettings(d)
	}
}

// writer is the sheet a comment is being written on, or nil.
func (m *model) writer() *sheet {
	for _, s := range m.sheets() {
		if _, ok := s.diff.Writing(); ok {
			return s
		}
	}
	return nil
}

func (m *model) writing() bool { return m.writer() != nil }

// endAsked drops what is asked for of the file.
func (s *sheet) endAsked() {
	s.asked.end()
	s.slow.stop()
}

func (s *sheet) endRender() {
	s.splits.end()
	s.splitting, s.came = false, markdownMsg{}
}

// unrender forgets the file shown as Markdown.
func (s *sheet) unrender() {
	s.endRender()
	s.md = nil
}

// asSource is why the file shown is not rendered though it is to be.
func (s *sheet) asSource() text.Line {
	if s.md == nil || s.md.Why == nil {
		return text.Line{}
	}
	return text.Clean(s.md.Why.Error()).Line()
}
