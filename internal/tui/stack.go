package tui

import (
	"slices"
	"sort"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// covered is how many rows the heading that stays at the top is drawn over.
const covered = 1

// stack is all files of the changes, one below another, each below a heading that
// folds it. The sheet of the desk is the one of the file with the cursor.
//
// Where it is scrolled to is known in one place only, which is the pane with the
// cursor. So what gets higher or lower around the cursor moves nothing under the
// eyes of the reader.
type stack struct {
	files []*stacked // in the order of the list, and none while there is a note
	at    int        // the file with the cursor
	// onHead tells that the cursor is on the heading of that file, and enters that
	// it goes on to the lines as soon as they are there.
	onHead, enters bool
	// seek is where in its lines.
	seek   seek
	folded map[string]bool // that of the tabs

	height int  // of what is in sight
	framed bool // each file has a frame, and else a band as its heading
	// starts is the row each file starts at, its heading, and at the end how many
	// rows there are.
	starts []int
	// recent are the files whose place was kept when they went out of sight, the
	// last one at the end.
	recent []string
}

// seek is where the cursor goes in a file that is gone on to: to where it was, or
// to what was looked for.
type seek uint8

const (
	seekPlace seek = iota
	seekFirstChange
	seekLastChange
	seekFirstComment
	seekLastComment
)

// stacked is a file in the stack.
type stacked struct {
	file changes.File
	on   *sheet // nil unless its lines are in sight or not far from it
	// rows is how many rows its lines took when they were last there, or 0: what is
	// above does not get another height by going out of sight. been tells that the
	// cursor was in it since.
	rows int
	been bool
}

// inStack reports whether files are on the screen one below another.
func (m *model) inStack() bool { return m.stack != nil && len(m.stack.files) > 0 && !m.pr.open }

// onHeading reports whether the cursor is on a heading, where there is no line.
func (m *model) onHeading() bool { return m.inStack() && m.stack.onHead }

func (f *stacked) read() bool { return f.on != nil && f.on.shown.Path != "" }

// enterable reports whether the cursor can go to the lines of a file.
func (s *stack) enterable(i int) bool {
	f := s.files[i]
	if s.folded[f.file.Path] || !f.read() {
		return false
	}
	_, lines := f.on.diff.CursorRow()
	return lines
}

// body is how many rows are between the heading of a file and its end. Of a file
// that was not read yet it is a guess.
func (s *stack) body(i int) int {
	f := s.files[i]
	switch {
	case s.folded[f.file.Path]:
		return 0
	case f.read():
		return f.on.diff.Rows()
	case f.rows > 0:
		return f.rows
	case why(f.file) != hasLines:
		return 3
	}
	const around = 8 // the lines and the folds around the changes
	return f.file.Added + f.file.Deleted + around
}

// foot is how many rows are below the lines of a file: its frame, or a blank row.
func (s *stack) foot(i int) int {
	if s.framed || !s.folded[s.files[i].file.Path] && i < len(s.files)-1 {
		return 1
	}
	return 0
}

// measure works out where every file starts, and tells the panes what is around
// them.
func (s *stack) measure() {
	s.starts = append(s.starts[:0], 0)
	for i := range s.files {
		s.starts = append(s.starts, s.starts[i]+1+s.body(i)+s.foot(i))
	}
	for i, f := range s.files {
		if f.on != nil {
			first := s.starts[i] + 1
			f.on.diff.SetAround(diffpane.Around{Above: first, Below: max(s.total()-first-f.on.diff.Rows(), 0),
				Covered: covered, Idle: i != s.at || s.onHead})
		}
	}
}

func (s *stack) total() int { return s.starts[len(s.starts)-1] }

// fileAt is the file that a row is of.
func (s *stack) fileAt(row int) int {
	i := sort.Search(len(s.files), func(i int) bool { return s.starts[i+1] > row })
	return min(i, len(s.files)-1)
}

func (s *stack) cursorPane() *diffpane.Pane { return s.files[s.at].on.diff }

// top is the first row in sight.
func (s *stack) top() int { return s.starts[s.at] + 1 + s.cursorPane().Top() }

func (s *stack) scrollTo(top int) {
	top = min(max(top, 0), max(s.total()-s.height, 0))
	s.cursorPane().SetTop(top - s.starts[s.at] - 1)
}

// sticks reports whether the heading of the file at the top stays there: until the
// end of the file comes there.
func (s *stack) sticks(top int) bool {
	i := s.fileAt(top)
	return top < s.starts[i]+1+s.body(i)
}

// cursor is the row of the cursor. That of a heading that stays at the top is the
// first one.
func (s *stack) cursor() int {
	if !s.onHead {
		row, _ := s.cursorPane().CursorRow()
		return s.starts[s.at] + 1 + row
	}
	row, top := s.starts[s.at], s.top()
	if row < top && s.fileAt(top) == s.at && s.sticks(top) {
		return top
	}
	return row
}

func (s *stack) inSight(row int) bool {
	top := s.top()
	if !s.onHead {
		top += covered
	}
	return row >= top && row < s.top()+s.height
}

// newSheet is a sheet that shows files as the one on the screen does.
func (m *model) newSheet(f changes.File) *sheet {
	s := &sheet{chosen: f, diff: diffpane.New(m.theme, m.diff.Settings())}
	s.diff.SetPen(m.pen)
	s.diff.SetSourceKey(m.sourceKey())
	s.diff.ShareOpened(m.diff)
	return s
}

// sheets are those of a tab.
func (d *desk) sheets() []*sheet {
	if d.stack == nil || len(d.stack.files) == 0 {
		return []*sheet{d.sheet}
	}
	var out []*sheet
	for _, f := range d.stack.files {
		if f.on != nil {
			out = append(out, f.on)
		}
	}
	return out
}

// release is the one way a sheet goes. What is written on it is saved.
func (m *model) release(s *sheet) tea.Cmd {
	var cmd tea.Cmd
	if m.writer() == s {
		cmd = m.leaveDraft()
	}
	s.endAsked()
	s.unrender()
	return cmd
}

// emptyStack takes all files out of the stack.
func (m *model) emptyStack() tea.Cmd {
	if m.stack == nil {
		return nil
	}
	var cmds []tea.Cmd
	for _, s := range m.desk.sheets() {
		cmds = append(cmds, m.release(s))
	}
	m.stack.files, m.stack.at, m.stack.onHead, m.stack.enters = nil, 0, false, false
	m.setSheet(m.newSheet(changes.File{}))
	return tea.Batch(cmds...)
}

// stackFiles has the stack be of the changes as they are now, in the order of the
// list. A file keeps its sheet for as long as it is there.
func (m *model) stackFiles() tea.Cmd {
	s := m.stack
	if s == nil {
		return nil
	}
	if len(m.byPath) == 0 {
		return m.emptyStack()
	}
	was := map[string]*stacked{}
	for _, f := range s.files {
		was[f.file.Path] = f
	}
	first := len(s.files) == 0
	files := make([]*stacked, 0, len(m.byPath))
	at := -1
	for _, p := range m.list.Paths() {
		f := was[p]
		if f == nil {
			f = &stacked{}
		}
		delete(was, p)
		if now := m.byPath[p]; now != f.file {
			f.file, f.rows = now, 0
		}
		if f.on != nil && f.on == m.sheet {
			at = len(files)
		}
		files = append(files, f)
	}
	s.files = files
	if at >= 0 {
		s.at = at
	} else { // what the list shows in its place, from the top
		shown, _ := m.list.Shown()
		s.at = max(slices.IndexFunc(files, func(f *stacked) bool { return f.file.Path == shown.Path }), 0)
		m.setSheet(m.sheetOf(s.at))
		// Who was in the lines of a file that is gone goes on in those of this one:
		// enter is for a comment there, and not for the heading.
		lines := first || !s.onHead || s.enters
		s.onHead, s.enters, s.seek = true, lines && !s.folded[files[s.at].file.Path], seekPlace
		s.measure()
		s.scrollTo(s.starts[s.at])
	}
	s.measure()
	var cmds []tea.Cmd
	for _, f := range was {
		if f.on != nil {
			cmds = append(cmds, m.release(f.on))
		}
	}
	return tea.Batch(cmds...)
}

func (m *model) sheetOf(i int) *sheet {
	f := m.stack.files[i]
	if f.on == nil {
		f.on = m.newSheet(f.file)
		f.on.diff.SetSize(m.stackWidth(), m.stack.height, m.narrow())
	}
	return f.on
}

// setSheet has another sheet be the one with the cursor. What is typed to be found
// goes on there: the bar is not to close under the hands of who types, as the next
// letter would be a key then.
func (m *model) setSheet(s *sheet) {
	if m.bar != nil && !m.bar.line && m.tab == changesTab {
		m.diff.EndFind()
		s.diff.StartFind()
		s.diff.Mark(m.bar.text())
	}
	m.sheet = s
}

// turnTo has the cursor be in another file, and nothing on the screen move. What
// was going on in the file before is over.
func (m *model) turnTo(i int) tea.Cmd {
	s := m.stack
	if i == s.at {
		return nil
	}
	cmd := tea.Batch(m.leaveDraft(), m.lostRelease())
	m.unask()
	m.diff.ClearChoice()
	s.measure() // the box that was written in is gone
	top := s.top()
	s.files[s.at].been = true
	s.at, s.enters, s.seek = i, false, seekPlace
	m.setSheet(m.sheetOf(i))
	m.pressed = time.Time{}
	s.measure()
	s.scrollTo(top)
	m.list.ShowFile(s.files[i].file.Path)
	m.strayFrom(s.files[i].file.Path)
	return cmd
}

// strayFrom ends the way to a line of another file than the one the cursor went to.
func (m *model) strayFrom(path string) {
	if t := m.trip; (t.stage == landing || t.stage == arriving) && t.path != path {
		m.cancel()
	}
}

// toHeading puts the cursor on the heading of a file.
func (m *model) toHeading(i int) tea.Cmd {
	cmd := m.turnTo(i)
	m.stack.onHead = true
	m.stack.measure()
	return cmd
}

// toLines puts the cursor in the lines of a file: in a row, or near it in the
// direction of by.
func (m *model) toLines(i, row, by int) tea.Cmd {
	cmd := m.turnTo(i)
	m.stack.onHead, m.stack.enters = false, false
	m.stack.measure()
	m.diff.Enter(row, by)
	return cmd
}

// reveal scrolls as little as it takes to have the cursor in sight.
func (m *model) reveal() {
	s := m.stack
	if !s.onHead {
		m.diff.Follow()
		return
	}
	row, top := s.starts[s.at], s.top()
	margin := min(m.diff.Settings().ScrollOff, max(s.height-1, 0)/2)
	top = max(top, row+margin-s.height+1)
	s.scrollTo(min(top, max(row-margin, 0)))
}

// toRow puts the cursor in a row, or near it in the direction of by.
func (m *model) toRow(row, by int) tea.Cmd {
	s := m.stack
	row = min(max(row, 0), s.total()-1)
	i := s.fileAt(row)
	switch r := row - s.starts[i] - 1; {
	case r < 0 || !s.enterable(i):
		return m.toHeading(i)
	case r < s.body(i):
		return m.toLines(i, r, by)
	case by > 0 && i < len(s.files)-1:
		return m.toHeading(i + 1)
	default:
		return m.toLines(i, s.body(i)-1, -1)
	}
}

// keepCursor has the cursor come along when it was scrolled out of sight: a comment
// is never to be written on a line that nobody sees. While something is going on in
// its file it stays.
func (m *model) keepCursor() (cmd tea.Cmd) {
	s := m.stack
	if m.staysPut() || m.diff.Choosing() {
		return nil
	}
	top := s.top()
	switch row := s.cursor(); {
	case s.inSight(row):
		return nil
	case row < top+covered:
		cmd = m.toRow(min(top+covered, top+s.height-1), 1)
	default:
		cmd = m.toRow(top+s.height-1, -1)
	}
	if !s.inSight(s.cursor()) { // there is nothing for it in the few rows in sight
		m.reveal()
	}
	return cmd
}

func (m *model) scrollStack(rows int) tea.Cmd {
	s := m.stack
	s.scrollTo(s.top() + rows)
	return m.keepCursor()
}

// stepStack moves the cursor by lines, over the headings and the ends of files.
func (m *model) stepStack(n int) tea.Cmd {
	s := m.stack
	var cmds []tea.Cmd
	do := func(cmd tea.Cmd) { cmds = append(cmds, cmd) }
	by := 1
	if n < 0 {
		by, n = -1, -n
	}
	for n > 0 {
		if !s.onHead {
			left := m.diff.Steps(by * n)
			if left == 0 || m.diff.Choosing() { // a comment is on lines of one file
				break
			}
			if n = left - 1; by < 0 {
				do(m.toHeading(s.at))
			} else if s.at < len(s.files)-1 {
				do(m.toHeading(s.at + 1))
			} else {
				break
			}
			continue
		}
		n--
		switch {
		case by > 0 && s.enterable(s.at):
			do(m.toLines(s.at, 0, 1))
		case by > 0 && s.at < len(s.files)-1:
			do(m.toHeading(s.at + 1))
		case by < 0 && s.at > 0 && s.enterable(s.at-1):
			do(m.toLines(s.at-1, s.body(s.at-1)-1, -1))
		case by < 0 && s.at > 0:
			do(m.toHeading(s.at - 1))
		default:
			n = 0
		}
	}
	m.reveal()
	return tea.Batch(cmds...)
}

// pageStack moves the cursor and what is in sight by rows.
func (m *model) pageStack(rows int) tea.Cmd {
	if m.diff.Choosing() {
		return nil
	}
	s := m.stack
	by := 1
	if rows < 0 {
		by = -1
	}
	to := s.cursor() + rows
	s.scrollTo(s.top() + rows)
	cmd := m.toRow(to, by)
	if !s.onHead || !s.inSight(s.cursor()) {
		m.reveal()
	}
	return cmd
}

// toFile goes to a file, which is opened for that: its heading is at the top, and
// the cursor goes to where one was in it, or else to its first change.
func (m *model) toFile(path string) tea.Cmd {
	s := m.stack
	i := slices.IndexFunc(s.files, func(f *stacked) bool { return f.file.Path == path })
	if i < 0 {
		return nil
	}
	cmd := m.toHeading(i)
	delete(s.folded, path)
	s.measure()
	s.scrollTo(s.starts[i])
	s.enters, s.seek = true, seekPlace
	return cmd
}

// jump goes to the next change or comment, or to the one before, in whichever file
// it is. For a change what is folded is passed over, and for a comment it is opened.
func (m *model) jump(a keymap.Action) tea.Cmd {
	s := m.stack
	var none text.Line
	var in seek
	by, here := 1, false
	switch a {
	case keymap.NextChange:
		in, none = seekFirstChange, text.Const("no change below")
		here = !s.onHead && m.diff.NextChange()
	case keymap.PrevChange:
		by, in, none = -1, seekLastChange, text.Const("no change above")
		here = !s.onHead && m.diff.PrevChange()
	case keymap.NextComment:
		in, none = seekFirstComment, text.Const("no comment below")
		here = !s.onHead && m.diff.NextComment()
	default:
		by, in, none = -1, seekLastComment, text.Const("no comment above")
		here = !s.onHead && m.diff.PrevComment()
	}
	if here {
		return nil
	}
	if m.diff.Choosing() { // a comment is on lines of one file
		return m.say(none)
	}
	has := func(i int) bool {
		f := s.files[i].file
		return !s.folded[f.Path] && why(f) == hasLines && f.Added+f.Deleted > 0
	}
	if in == seekFirstComment || in == seekLastComment {
		with := m.withComments()
		has = func(i int) bool { return with[s.files[i].file.Path] }
	}
	i := s.at
	if !s.onHead || by < 0 {
		i += by
	}
	for i >= 0 && i < len(s.files) && !has(i) {
		i += by
	}
	if i < 0 || i >= len(s.files) {
		return m.say(none)
	}
	cmd := m.toHeading(i)
	delete(s.folded, s.files[i].file.Path)
	s.measure()
	if !s.inSight(s.cursor()) {
		s.scrollTo(s.starts[i])
	}
	s.enters, s.seek = true, in
	return cmd
}

// withComments are the changed files with a comment that is shown in them.
func (m *model) withComments() map[string]bool {
	items := m.set.List(nil)
	if m.settings.Diff.SentComments {
		items = append(items, m.sentItems()...)
	}
	out := map[string]bool{}
	for _, i := range items {
		if !m.lost[i.ID] && i.ShownIn(m.seen()) {
			out[i.Place.Path] = true
		}
	}
	return out
}

// restack has the changes be one below another, or one at a time. The file one is
// in stays, with what is being written in it. It runs with the desk of the changes
// at hand.
func (m *model) restack(all bool) tea.Cmd {
	if all == (m.stack != nil) {
		return nil
	}
	var cmds []tea.Cmd
	if all {
		m.stack = &stack{folded: m.folded}
		m.slow.stop()
		if p := m.chosen.Path; p != "" && p == m.shown.Path && m.lines != nil {
			delete(m.folded, p)
			m.stack.files = []*stacked{{file: m.chosen, on: m.sheet}}
		} else {
			// One is on the way into that file, and a folded one is not read.
			if l, ok := m.list.Shown(); ok {
				delete(m.folded, l.Path)
			}
			cmds = append(cmds, m.release(m.sheet))
		}
		return tea.Batch(append(cmds, m.stackFiles())...)
	}
	s := m.stack
	for i, f := range s.files {
		if i == s.at || f.on == nil {
			continue
		}
		if f.read() && f.been {
			m.places[f.file.Path] = f.on.diff.Place()
		}
		cmds = append(cmds, m.release(f.on))
	}
	m.stack = nil
	m.diff.SetAround(diffpane.Around{})
	m.diff.Follow()
	if len(s.files) > 0 && m.tab == changesTab && !m.current(m.sheet) {
		cmds = append(cmds, m.open(m.sheet, s.files[s.at].file))
	}
	return tea.Batch(cmds...)
}

// fold folds a file or opens it, with the cursor on its heading. That stays where
// it is, or at the top.
func (m *model) fold(i int, folded bool) tea.Cmd {
	s := m.stack
	m.unask()
	m.diff.ClearChoice()
	cmd := m.toHeading(i)
	s.enters = false
	m.strayFrom("")
	y := max(s.starts[i]-s.top(), 0)
	if folded {
		s.folded[s.files[i].file.Path] = true
	} else {
		delete(s.folded, s.files[i].file.Path)
	}
	s.measure()
	s.scrollTo(s.starts[i] - y)
	if !s.inSight(s.cursor()) {
		m.reveal()
	}
	return cmd
}

func (m *model) toggleFile(i int) tea.Cmd {
	return m.fold(i, !m.stack.folded[m.stack.files[i].file.Path])
}

// toggleFiles folds all files, or opens them when none is open.
func (m *model) toggleFiles() tea.Cmd {
	s := m.stack
	open := !slices.ContainsFunc(s.files, func(f *stacked) bool { return !s.folded[f.file.Path] })
	cmd := m.fold(s.at, !open)
	for _, f := range s.files {
		if open {
			delete(s.folded, f.file.Path)
		} else {
			s.folded[f.file.Path] = true
		}
	}
	s.measure()
	if s.scrollTo(0); open {
		s.scrollTo(s.starts[s.at])
	}
	m.reveal()
	return cmd
}

// readStack asks for the files in sight and those a screen before and after, and
// goes on into the lines of one that they were waited for of. Update calls it after
// every message.
func (m *model) readStack() tea.Cmd {
	if !m.inStack() || m.tab != changesTab {
		return nil
	}
	s := m.stack
	var cmds []tea.Cmd
	for more := true; more; { // one that is known already can be lower than it was thought
		more = false
		s.measure()
		top := s.top()
		for i, f := range s.files {
			near := s.starts[i+1] > top-s.height && s.starts[i] < top+2*s.height
			if !near && i != s.at || s.folded[f.file.Path] { // that one can be waited for on any screen
				continue
			}
			on := m.sheetOf(i)
			if on.chosen == f.file && (on.shown == f.file || on.asked.goes()) {
				continue
			}
			cmds = append(cmds, m.open(on, f.file))
			more = more || on.shown == f.file
		}
	}
	cmds = append(cmds, m.releaseFar())
	if s.enters && s.onHead && m.current(m.sheet) {
		s.enters = false
		if s.enterable(s.at) {
			s.onHead = false
			s.measure()
			switch s.seek {
			case seekPlace:
			case seekFirstChange:
				m.diff.FirstChange()
			case seekLastChange:
				m.diff.LastChange()
			case seekFirstComment:
				m.diff.FirstComment()
			case seekLastComment:
				m.diff.LastComment()
			}
			if !s.inSight(s.cursor()) {
				m.reveal()
			}
		}
		s.seek = seekPlace
	}
	if !s.onHead && m.current(m.sheet) && !s.enterable(s.at) { // its lines are gone
		s.onHead = true
	}
	// One can be on the way to a line there. It is looked for in the file as it is
	// once what was read meanwhile is shown.
	if (m.trip.stage == landing || m.trip.stage == arriving) && m.pending == nil && m.trip.path == m.shown.Path && m.current(m.sheet) {
		cmds = append(cmds, m.arrive())
	}
	return tea.Batch(cmds...)
}

// releaseFar lets go of the sheets far from what is in sight. Every one costs time
// with each message, and holds its lines. It is further than where files are read,
// so that going back and forth a little does neither again and again.
func (m *model) releaseFar() tea.Cmd {
	s := m.stack
	top, far := s.top(), 2*s.height
	var cmds []tea.Cmd
	for i, f := range s.files {
		if f.on == nil || i == s.at || s.starts[i+1] > top-far && s.starts[i] < top+s.height+far {
			continue
		}
		if f.read() && m.current(f.on) {
			f.rows = f.on.diff.Rows()
		}
		if f.read() && f.been {
			m.keepPlace(f)
		}
		cmds = append(cmds, m.release(f.on))
		f.on, f.been = nil, false
	}
	s.measure() // of one that was not read again since it changed the height is a guess now
	return tea.Batch(cmds...)
}

// keepPlace keeps where one was in a file that goes out of sight. A place holds the
// lines of its file, so that of the one left the longest ago goes.
func (m *model) keepPlace(f *stacked) {
	s, path := m.stack, f.file.Path
	m.places[path] = f.on.diff.Place()
	s.recent = append(slices.DeleteFunc(s.recent, func(p string) bool { return p == path }), path)
	if n := len(s.recent) - maxPlaces; n > 0 {
		for _, p := range s.recent[:n] {
			delete(m.places, p)
		}
		s.recent = slices.Delete(s.recent, 0, n)
	}
}

// entering reports that one is on the way into the lines of a file that is still as
// it was before. Its heading is not where the next key is for.
func (m *model) entering() bool {
	if !m.inStack() || m.current(m.sheet) {
		return false
	}
	return m.stack.enters || m.trip.path == m.chosen.Path && (m.trip.stage == landing || m.trip.stage == arriving)
}

// intoLines is for what goes to a line of the file with the cursor.
func (m *model) intoLines() {
	if m.inStack() {
		delete(m.stack.folded, m.shown.Path)
		m.stack.onHead, m.stack.enters = false, false
		m.stack.measure()
	}
}

// toFound goes on from the heading of a file to what was found in it.
func (m *model) toFound() {
	if !m.onHeading() || !m.current(m.sheet) {
		return
	}
	if _, n := m.diff.Found(); n > 0 {
		m.intoLines()
		m.diff.Follow()
	}
}

func (m *model) stackWidth() int { return m.inDiff(m.layout()).w }

// arrangeStack is arrange for the stack, once its panes have their size.
func (m *model) arrangeStack(height int) tea.Cmd {
	s := m.stack
	s.height, s.framed = height, m.framed() && !m.narrow()
	s.measure()
	s.scrollTo(s.top())
	read := m.readStack() // more can be in sight than there was before
	s.scrollTo(s.top())
	return tea.Batch(read, m.keepCursor())
}

// doInStack does what a key does to the files one below another, and reports
// whether that was all of it.
func (m *model) doInStack(a keymap.Action) (tea.Cmd, bool) {
	s := m.stack
	page := max(s.height-covered-2, 1)
	switch a {
	case keymap.Down:
		return m.stepStack(1), true
	case keymap.Up:
		return m.stepStack(-1), true
	case keymap.PageDown:
		return m.pageStack(page), true
	case keymap.PageUp:
		return m.pageStack(-page), true
	case keymap.HalfDown:
		return m.pageStack((page + 1) / 2), true
	case keymap.HalfUp:
		return m.pageStack(-(page + 1) / 2), true
	}
	switch a {
	case keymap.NextChange, keymap.PrevChange, keymap.NextComment, keymap.PrevComment:
		return m.jump(a), true
	case keymap.FoldFile:
		return m.toggleFile(s.at), true
	case keymap.FoldFiles:
		return m.toggleFiles(), true
	}
	if !s.onHead {
		return nil, false
	}
	switch a {
	case keymap.Enter:
		// Elsewhere it begins a comment: what is typed next is not to be keys.
		if !s.folded[m.chosen.Path] && m.current(m.sheet) && !s.enterable(s.at) {
			return m.comment(), true
		}
		return m.toggleFile(s.at), true
	case keymap.ScrollLeft:
		return m.fold(s.at, true), true
	case keymap.ScrollRight:
		return m.fold(s.at, false), true
	case keymap.Select, keymap.SelectDown, keymap.Delete, keymap.Escape:
		return nil, true
	case keymap.Edit:
		return m.openEditor(), true
	}
	return nil, false
}

// What can be pressed in the stack besides the lines.
type (
	headPlace     struct{ path string }
	stackBarPlace struct{}
)

func (headPlace) wheel(m *model) wheeled     { return diffPlace{}.wheel(m) }
func (stackBarPlace) wheel(m *model) wheeled { return diffPlace{}.wheel(m) }

func (m *model) stackIndex(is func(*stacked) bool) (int, bool) {
	if !m.inStack() {
		return 0, false
	}
	i := slices.IndexFunc(m.stack.files, is)
	return i, i >= 0
}

// bar is the scrollbar, from below the heading at the top on.
func (s *stack) bar() draw.Bar {
	return draw.Bar{Top: s.top(), Room: s.height - covered, Total: s.total() - covered}
}

func (m *model) pressStackBar(h draw.Hit) {
	if m.inStack() { // the files can go while the thumb is held
		m.stack.scrollTo(m.stack.bar().Press(h))
	}
}

// stackRows draws what is in sight, w cells wide.
func (m *model) stackRows(w int) picture {
	s := m.stack
	var p picture
	if s.height <= 0 || w <= 0 {
		return p
	}
	ground, top, bar := m.theme.Plain.Ground, s.top(), s.bar()
	x := 0
	if s.framed {
		x = 1
	}
	if bar.Shown() {
		p.places = append(p.places, draw.Place{X: w - 1 - x, Y: covered, W: 1, H: bar.Room, Target: stackBarPlace{}})
	}
	counts := m.set.Count(m.seen())
	last := top + s.height
	for i := s.fileAt(top); i < len(s.files) && s.starts[i] < last; i++ {
		f := s.files[i]
		body := s.starts[i] + 1
		foot := body + s.body(i)
		edge := draw.Style{Ink: m.theme.Border, Ground: ground}
		if i == s.at && !m.listFocused() {
			edge.Ink = m.theme.Plain.Frame
		}
		row := max(s.starts[i], top)
		if row < foot { // the heading, in its place or at the top
			p.places = append(p.places, draw.Place{Y: len(p.lines), W: w, H: 1, Target: headPlace{f.file.Path}})
			p.lines = append(p.lines, m.heading(i, counts[f.file.Path], edge, w))
			row++
		}
		inner := func(l draw.Line) {
			l = draw.Join(m.pen.Fit(l, max(w-2*x-1, 0), ground), bar.Cell(len(p.lines)-covered, m.theme))
			if s.framed {
				side := m.pen.Line(draw.Run{Text: text.Const("│"), Style: edge})
				l = draw.Join(side, l, side)
			}
			p.lines = append(p.lines, m.pen.Fit(l, w, ground))
		}
		if n := min(foot, last) - row; n > 0 {
			var v diffpane.View
			if f.read() {
				v = f.on.diff.Part(row-body, n)
			}
			p.add(v.Places, x, len(p.lines), func(t any) any { return diffPlace{t, f.on} })
			if v.Cursor != nil {
				p.cursor = &draw.Point{X: x + v.Cursor.X, Y: len(p.lines) + v.Cursor.Y}
			}
			for y := range n {
				var l draw.Line
				if y < len(v.Lines) {
					l = v.Lines[y]
				}
				inner(l)
			}
			row = foot
		}
		if s.foot(i) > 0 && row >= foot && foot < last {
			if s.framed {
				p.lines = append(p.lines, m.edge(edge, w))
			} else {
				inner(draw.Line{})
			}
		}
	}
	for len(p.lines) < s.height {
		p.lines = append(p.lines, draw.Blank(w, ground))
	}
	return p
}

// edge is the bottom of a frame.
func (m *model) edge(style draw.Style, w int) draw.Line {
	rows, _ := m.pen.Frame(draw.Frame{Shape: m.shape(), Edge: style}, w, 2, nil)
	return rows[1]
}

// heading is the first row of a file: the top of its frame, or a band.
func (m *model) heading(i, comments int, edge draw.Style, w int) draw.Line {
	s := m.stack
	f := s.files[i].file
	on, folded, cursor := m.theme.Plain, s.folded[f.Path], i == s.at && s.onHead
	if cursor || !s.framed && !folded {
		on = m.theme.Selected
	}
	run := func(t text.Line, st draw.Style) draw.Run {
		st.Ground = on.Ground
		return draw.Run{Text: t, Style: st}
	}
	mark, lead := text.Const("▾ "), text.Const(" ")
	if folded {
		mark = text.Const("▸ ")
	}
	if cursor {
		lead = text.Const("▎")
	}
	var tail []draw.Run
	if comments > 0 {
		tail = append(tail, run(text.Concat(text.Const("●"), text.Int(comments), text.Const(" ")), draw.Style{Ink: on.Comment, Bold: true}))
	}
	tail = append(tail, run(text.Concat(text.Const("+"), text.Int(f.Added)), draw.Style{Ink: on.Added, Bold: s.framed}),
		run(text.Concat(text.Const(" -"), text.Int(f.Deleted)), draw.Style{Ink: on.Deleted, Bold: s.framed}),
		run(text.Const(" "), draw.Style{}))
	counts := m.pen.Line(tail...)
	name := func(room int) draw.Line {
		return m.pen.Line(run(lead, draw.Style{Ink: m.theme.Plain.Frame, Bold: true}), run(mark, draw.Style{Ink: on.Frame, Bold: true}),
			run(m.pen.CutStart(text.Name(f.Path), max(room, 0)), draw.Style{Ink: on.Name, Bold: true}))
	}
	if !s.framed {
		left := m.pen.Fit(name(w-4-counts.Width()), max(w-counts.Width(), 0), on.Ground)
		return m.pen.Fit(draw.Join(left, counts), w, on.Ground)
	}
	blank := draw.Blank(1, on.Ground)
	left, right := draw.Join(name(w-10-counts.Width()), blank), draw.Join(blank, counts)
	rule := w - 2 - left.Width() - right.Width()
	if rule < 1 { // there is hardly any room
		rows, _ := m.pen.Frame(draw.Frame{Shape: m.shape(), Edge: edge}, w, 2, nil)
		return rows[0]
	}
	tl, tr := text.Const("╭"), text.Const("╮")
	if m.shape() == draw.Square {
		tl, tr = text.Const("┌"), text.Const("┐")
	}
	line := func(t text.Line) draw.Line { return m.pen.Line(draw.Run{Text: t, Style: edge}) }
	return draw.Join(line(tl), left, line(text.Const("─").Repeat(rule)), right, line(tr))
}
