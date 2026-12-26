package tui

import (
	"maps"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/listpane"
)

// review is what is being looked at: the changes as they were last read, and what
// reads them.
type review struct {
	reader Reader
	files  Preparer

	state  *changes.State // nil until the changes were read once
	err    error          // why the last read failed
	byPath map[string]changes.File

	spin spinner

	// listening tells that the reader is asked for the next Update.
	listening bool
}

type (
	updateMsg struct{ changes.Update }
	// textMsg and colorsMsg are for the sheet that asked, while it is still for
	// that file.
	textMsg struct {
		sheet   *sheet
		request int
		file    changes.File
		prepared
	}
	colorsMsg struct {
		sheet   *sheet
		request int
		file    changes.File
		colors  *changes.Colors
	}
)

// loading reports that what the tab shows is not known yet.
func (m *model) loading() bool {
	if m.tab == filesTab {
		return m.all.known == nil && m.all.err == nil
	}
	return m.state == nil && m.err == nil && !m.noTurn()
}

// failed is why there is nothing to show in the tab, when that is a failure.
func (m *model) failed() error {
	switch {
	case m.tab == filesTab && m.all.known == nil:
		return m.all.err
	case m.tab == changesTab && m.state == nil:
		return m.err
	}
	return nil
}

// behind reports that what is shown may not be what it is now.
func (m *model) behind() bool {
	if m.tab == filesTab {
		return m.all.known != nil && m.all.err != nil
	}
	return m.state != nil && m.err != nil
}

// waiting reports that keys have nothing to act on yet, but soon will.
func (m *model) waiting() bool {
	switch {
	case m.trip.visit != nil || m.trip.typed: // what is typed can be for the comment there
		return true
	case m.pr.open: // it can be read whatever the tab below waits for
		return false
	}
	if m.onHeading() && !m.stack.enters && !m.entering() && m.trip.stage != landing { // there is nothing to wait for
		return m.trip.looksFor()
	}
	return m.loading() || m.chosen.Path != m.shown.Path || m.trip.looksFor() || m.entering()
}

// nextUpdate waits for what the reader tells next. It is called once at the start,
// and again when the last answer was taken in.
func (m *model) nextUpdate() tea.Cmd {
	if m.listening {
		return nil
	}
	m.listening = true
	return m.jobs.run(func() tea.Msg {
		u, err := m.reader.Next(m.jobs.ctx)
		if err != nil { // the program has ended
			return nil
		}
		return updateMsg{u}
	})
}

// onRead takes what the reader told. What is of another scope than the one asked
// for was on its way when that changed, and is for nobody.
func (m *model) onRead(u changes.Update) tea.Cmd {
	m.listening = false
	switch want := scopeOf(m.view); {
	case want == nil: // there is nothing to compare; look goes on from here
		return nil
	case u.Scope != want:
		return m.nextUpdate()
	}
	if m.tab == filesTab {
		// It waits there until the changes are looked at, and the latest is what
		// counts then.
		if p := m.pending; p != nil {
			u.Changed, u.Asked = u.Changed || p.Changed, u.Asked || p.Asked
		}
		m.pending = &u
		return m.nextUpdate()
	}
	m.pending = &u
	return nil
}

func (m *model) onUpdate(u changes.Update) tea.Cmd {
	was := m.err
	m.err = u.Err
	var cmds []tea.Cmd
	switch {
	case u.Err != nil && u.State != nil && (was == nil || u.Asked):
		cmds = append(cmds, m.say(text.Concat(text.Const("refresh failed: "), text.Clean(u.Err.Error()).Line())))
	case u.Err == nil && u.Asked && !u.Changed:
		cmds = append(cmds, m.say(text.Const("read the changes again: nothing new")))
	}
	if u.State == nil && m.trip.stage == reading {
		m.cancel()
	}
	m.looking.due = m.looking.due || u.Changed || u.Asked
	if u.State != nil && u.State != m.state {
		m.state = u.State
		cmds = append(cmds, m.setFiles(u.State))
	}
	m.showNote()
	return tea.Batch(cmds...)
}

// setFiles takes the changes as they are now. The list tells which file is
// shown then: the same one, or what comes in its place.
func (m *model) setFiles(s *changes.State) tea.Cmd {
	m.byPath = make(map[string]changes.File, len(s.Files))
	list := make([]listpane.File, len(s.Files))
	for i, f := range s.Files {
		m.byPath[f.Path] = f
		list[i] = listed(f)
	}
	if s.TooMany > 0 {
		m.list.SetTooMany(s.TooMany)
	} else {
		m.list.SetFiles(list)
	}
	maps.DeleteFunc(m.places, func(p string, _ diffpane.Place) bool { return !m.has(p) })
	var said tea.Cmd
	if len(s.Files) == 0 && m.trip.stage == landing { // the note tells that there are no changes
		said = m.goneBefore()
	}
	return tea.Batch(said, m.stackFiles(), m.land(), m.follow())
}

// forget drops what is asked for of the file on the screen.
func (m *model) forget() {
	m.endAsked()
	m.all.reading = false
}

// open shows a file, at once when it is known and else as soon as it is.
func (m *model) open(s *sheet, f changes.File) tea.Cmd {
	s.endAsked()
	m.all.reading = false
	s.chosen = f
	if p, c := m.readyOf(f); m.enough(f, p) {
		return m.show(s, f, p, c)
	}
	if m.ready.file == f && m.enough(f, m.ready.prepared) {
		return m.show(s, f, m.ready.prepared, nil)
	}
	ctx, n := s.asked.begin(m.jobs.ctx)
	prepare := m.prepare(f)
	run := m.jobs.run(func() tea.Msg {
		p, err := prepare(ctx)
		if err != nil { // another file was asked for
			return nil
		}
		return textMsg{s, n, f, p}
	})
	if f.Path == s.shown.Path || m.inStack() {
		return run
	}
	return tea.Batch(run, m.slowly(s))
}

func (m *model) onText(msg textMsg) tea.Cmd {
	s := msg.sheet
	if msg.request != s.asked.n || msg.file != s.chosen {
		return nil
	}
	if !m.enough(s.chosen, msg.prepared) { // it is to be rendered since it was asked for
		return m.open(s, s.chosen)
	}
	return m.show(s, s.chosen, msg.prepared, nil)
}

func (m *model) onColors(msg colorsMsg) {
	if s := msg.sheet; msg.request == s.asked.n && msg.file == s.shown {
		s.diff.SetColors(msg.colors.Row)
	}
}

// onSlow tells that the file takes its time, in place of the one before.
func (m *model) onSlow(s *sheet) {
	if s.shown.Path != s.chosen.Path {
		at := m.leave(s, s.chosen)
		s.shown = changes.File{File: s.chosen.File}
		s.shown.Old.ID, s.shown.New.ID = "", "" // it is there by its name only
		s.lines = nil
		s.unrender()
		c := named(s.chosen)
		c.Note = diffpane.Note{Head: text.Const("Loading the file…"), Tone: diffpane.Quiet}
		s.diff.Show(c, at)
	}
}

// leave keeps where one is in the file of a sheet, for as long as that file
// is there. It gives the place to be at in f, which can be the same file under
// a new name.
func (m *model) leave(s *sheet, f changes.File) diffpane.Place {
	was, at := s.shown.Path, s.diff.Place()
	if m.has(was) {
		m.places[was] = at
	}
	if p, ok := m.places[f.Path]; ok || was == "" || was != f.OldPath {
		return p
	}
	return at
}

// show puts a file on a sheet of the tab on the screen, and asks for its colors
// when they are not known: the text is what one waits for.
func (m *model) show(s *sheet, f changes.File, p prepared, c *changes.Colors) tea.Cmd {
	return m.put(s, f, p, c, m.leave(s, f))
}

func (m *model) put(s *sheet, f changes.File, p prepared, c *changes.Colors, at diffpane.Place) tea.Cmd {
	if f.Path != s.shown.Path {
		s.toldSource = ""
	}
	top, first := s.diff.Top(), m.inStack() && s.shown.Path == ""
	s.shown, s.lines = f, p.text
	put := content(f, p.text, c)
	if m.tab == filesTab {
		put = whole(f, p.text, c)
	}
	s.endRender()
	if !m.renders(f) {
		p.md = nil
	}
	blocks, code := m.blocks(s, p.md)
	put.Rendered, put.AsSource = blocks, s.asSource()
	put.Comments = m.boxes(s)
	s.diff.Show(put, at)
	if first { // it is where it was, whatever is in it
		s.diff.SetTop(top)
	}
	if m.inStack() {
		m.stack.measure()
	}
	var arrived tea.Cmd
	if s == m.sheet && (!m.inStack() || m.pending == nil) {
		arrived = m.arrive()
	}
	arrived = tea.Batch(arrived, code, m.tellSource(s, f, false))
	if c != nil {
		return arrived
	}
	ctx, n := s.asked.begin(m.jobs.ctx)
	return tea.Batch(arrived, m.jobs.run(func() tea.Msg {
		c, err := m.files.Colors(ctx, f)
		if err != nil {
			return nil
		}
		return colorsMsg{s, n, f, c}
	}))
}

// waitForSpinner starts the spinner when the first read of a scope takes long.
func (m *model) waitForSpinner() tea.Cmd {
	return m.spin.turn(patience, m.loading, m.showNote)
}

// showNote says in place of a file why there is none.
func (m *model) showNote() {
	if n, ok := m.note(); ok {
		m.diff.Show(diffpane.Content{Note: n}, diffpane.Place{})
	}
}
