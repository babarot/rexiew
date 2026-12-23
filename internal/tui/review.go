package tui

import (
	"context"
	"maps"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/listpane"
)

// review is what is being looked at: the changes as they were last read, and
// what is asked for of the file on the screen, whichever tab it is of.
type review struct {
	reader Reader
	files  Preparer

	state  *changes.State // nil until the changes were read once
	err    error          // why the last read failed
	byPath map[string]changes.File

	// asked is the number of the last file asked for. An answer to an
	// earlier one is dropped.
	asked int
	drop  context.CancelFunc // ends what is asked for

	spin  int // steps of the spinner, 0 while it is not shown yet
	spins int // the number of the last wait it is for
	// listening tells that the reader is asked for the next Update.
	listening bool
}

type (
	updateMsg struct{ changes.Update }
	textMsg   struct {
		request int
		prepared
	}
	colorsMsg struct {
		request int
		colors  *changes.Colors
	}
	slowMsg struct{ request int }
	spinMsg struct{ wait int }
)

const (
	// patience is how long nothing is said about something that takes time.
	// Most of it is over sooner, and would only flicker.
	patience   = 200 * time.Millisecond
	spinnerGap = 100 * time.Millisecond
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
	case m.pr.visit != nil || m.pr.reopens: // what is typed can be for the comment there
		return true
	case m.pr.open: // it can be read whatever the tab below waits for
		return false
	}
	return m.loading() || m.chosen.Path != m.shown.Path || m.all.sought.path != ""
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
	if u.State == nil && m.heading {
		m.heading, m.target = false, target{}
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
	if len(s.Files) == 0 { // the note tells that there are no changes
		m.landing = spot{}
	}
	return tea.Batch(m.land(), m.follow())
}

// forget drops what is asked for.
func (r *review) forget() {
	r.asked++
	if r.drop != nil {
		r.drop()
		r.drop = nil
	}
}

// open shows a file, at once when it is known and else as soon as it is.
func (m *model) open(f changes.File) tea.Cmd {
	m.forget()
	m.chosen = f
	if p, c := m.readyOf(f); m.enough(f, p) {
		return m.show(f, p, c)
	}
	if m.ready.file == f && m.enough(f, m.ready.prepared) {
		return m.show(f, m.ready.prepared, nil)
	}
	ctx, n := m.request()
	prepare := m.prepare(f)
	run := m.jobs.run(func() tea.Msg {
		p, err := prepare(ctx)
		if err != nil { // another file was asked for
			return nil
		}
		return textMsg{n, p}
	})
	if f.Path == m.shown.Path {
		return run
	}
	return tea.Batch(run, m.slowly())
}

// request is the context and the number of what is asked for now.
func (m *model) request() (context.Context, int) {
	if m.drop != nil {
		m.drop()
	}
	ctx, drop := context.WithCancel(m.jobs.ctx)
	m.drop = drop
	return ctx, m.asked
}

func (m *model) onText(msg textMsg) tea.Cmd {
	if msg.request != m.asked {
		return nil
	}
	if !m.enough(m.chosen, msg.prepared) { // it is to be rendered since it was asked for
		return m.open(m.chosen)
	}
	return m.show(m.chosen, msg.prepared, nil)
}

func (m *model) onColors(msg colorsMsg) {
	if msg.request == m.asked {
		m.diff.SetColors(msg.colors.Row)
	}
}

// onSlow tells that the file takes its time, in place of the one before.
func (m *model) onSlow(msg slowMsg) {
	if msg.request == m.asked && m.shown.Path != m.chosen.Path {
		at := m.leave(m.chosen)
		m.shown = changes.File{File: m.chosen.File}
		m.shown.Old.ID, m.shown.New.ID = "", "" // it is there by its name only
		m.lines = nil
		m.unrender()
		c := named(m.chosen)
		c.Note = diffpane.Note{Head: text.Const("Loading the file…"), Tone: diffpane.Quiet}
		m.diff.Show(c, at)
	}
}

// leave keeps where one is in the file on the screen, for as long as that file
// is there. It gives the place to be at in f, which can be the same file under
// a new name.
func (m *model) leave(f changes.File) diffpane.Place {
	was, at := m.shown.Path, m.diff.Place()
	if m.has(was) {
		m.places[was] = at
	}
	if p, ok := m.places[f.Path]; ok || was == "" || was != f.OldPath {
		return p
	}
	return at
}

// show puts a file on the screen, and asks for its colors when they are not
// known: the text is what one waits for.
func (m *model) show(f changes.File, p prepared, c *changes.Colors) tea.Cmd {
	return m.put(f, p, c, m.leave(f))
}

func (m *model) put(f changes.File, p prepared, c *changes.Colors, at diffpane.Place) tea.Cmd {
	if f.Path != m.shown.Path {
		m.toldSource = ""
	}
	m.shown, m.lines = f, p.text
	put := content(f, p.text, c)
	if m.tab == filesTab {
		put = whole(f, p.text, c)
	}
	m.endRender()
	if !m.renders(f) {
		p.md = nil
	}
	blocks, code := m.blocks(p.md)
	put.Rendered, put.AsSource = blocks, m.asSource()
	put.Comments = m.boxes()
	m.diff.Show(put, at)
	m.goLand()
	arrived := tea.Batch(m.arrive(), code, m.tellSource(f, false))
	if c != nil {
		return arrived
	}
	ctx, n := m.request()
	return tea.Batch(arrived, m.jobs.run(func() tea.Msg {
		c, err := m.files.Colors(ctx, f)
		if err != nil {
			return nil
		}
		return colorsMsg{n, c}
	}))
}

// waitForSpinner starts the spinner when the first read of a scope takes long.
func (m *model) waitForSpinner() tea.Cmd {
	m.spins++
	return m.nextSpin(patience)
}

func (m *model) nextSpin(after time.Duration) tea.Cmd {
	n := m.spins
	return tea.Tick(after, func(time.Time) tea.Msg { return spinMsg{n} })
}

func (m *model) onSpin(msg spinMsg) tea.Cmd {
	if !m.loading() || msg.wait != m.spins {
		return nil
	}
	m.spin++
	m.showNote()
	return m.nextSpin(spinnerGap)
}

// showNote says in place of a file why there is none.
func (m *model) showNote() {
	if n, ok := m.note(); ok {
		m.diff.Show(diffpane.Content{Note: n}, diffpane.Place{})
	}
}
