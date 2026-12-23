package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
)

// trip is the way to a place that is not on the screen yet: a line of a file, or
// a comment. There is one at a time. begin takes the place of the one before, and
// end is the only other way in which one is over.
type trip struct {
	// n tells it from the others, for an answer that comes later.
	n     int
	stage stage
	spot

	// id is the comment to go to, and empty for the line alone. It is opened to be
	// changed when edit is set.
	id   string
	edit bool

	// from is the file that was on the screen when the files were asked for once
	// more: who goes elsewhere meanwhile stays there. It is empty when there was
	// none.
	from string
}

// stage is what a trip waits for.
type stage int

const (
	// nowhere is the stage when there is no trip.
	nowhere stage = iota
	// reading waits for the scope or the tab that the comment is to be seen in.
	reading
	// opening waits for the ignored folders on the way to the file of the comment.
	opening
	// listing waits for the files to be listed once more, as the list does not have
	// this one, and relisting for the list that is made of them.
	listing
	relisting
	// landing has the list go to the file as soon as it can, and arriving has it
	// there. Both wait for the file to be shown.
	landing
	arriving
)

// begin sets out for a place, and not for the one before any more.
func (m *model) begin(t trip) {
	m.end()
	if t.path == "" && t.id == "" {
		return
	}
	m.trips++
	t.n = m.trips
	m.trip = t
}

// end is over with a trip, whether or not it came to its place.
func (m *model) end() { m.trip = trip{} }

// endWith is end for a trip that did not come to its place, and tells why.
func (m *model) endWith(why text.Line) tea.Cmd {
	m.end()
	return m.say(why)
}

// looksFor reports whether the files are listed once more for the trip.
func (t trip) looksFor() bool { return t.stage == listing || t.stage == relisting }

// goNear sets out for a place in the tab that is on the screen.
func (m *model) goNear(at spot) tea.Cmd {
	m.begin(trip{stage: landing, spot: at})
	if m.loading() {
		return nil
	}
	said := m.land()
	next := m.follow()
	if next == nil && m.current() { // or the next read would still look for it
		next = m.arrive()
	}
	return tea.Batch(said, next)
}

// land has the list go to the file, and tells when it is not there. Files looks
// for it once more first, as its list can be older than the file.
func (m *model) land() tea.Cmd {
	t := &m.trip
	if t.stage != landing || m.list.ShowFile(t.path) {
		return nil
	}
	if m.tab == filesTab {
		l, _ := m.list.Shown()
		t.stage, t.from = listing, l.Path
		m.all.from.Refresh()
		return nil
	}
	return m.endWith(text.Concat(text.Name(t.path), text.Const(" has no changes: Changes stays where it was")))
}

// arrive goes to the line or the comment, now that a file is shown. When that is
// another one the trip is over: one went elsewhere.
func (m *model) arrive() tea.Cmd {
	t, here := m.trip, m.trip.path == m.shown.Path
	switch {
	case t.stage != landing && t.stage != arriving:
		return nil
	case t.id == "":
		m.end()
		if here && t.line > 0 {
			m.diff.ToLine(t.line)
		}
		return nil
	case !m.current():
		return nil
	}
	m.end()
	switch {
	case !here:
		return nil
	case !m.diff.ToComment(t.id):
		return m.say(text.Const("the lines of this comment are not shown"))
	case t.edit:
		return m.rewrite(t.id)
	}
	return nil
}
