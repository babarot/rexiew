package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
)

// trip is the way to a place that is not on the screen yet: a line of a file, a
// comment, or the lines of a thread of the pull request. There is one at a time.
// begin takes the place of the one before, and end is the only other way in which
// one is over.
type trip struct {
	// n tells it from the others, for an answer that comes later.
	n     int
	stage stage
	spot

	// id is the comment to go to, and empty for the line alone. It is opened to be
	// changed when edit is set.
	id   string
	edit bool

	// visit is what is known of the lines of a thread, for the way to them.
	visit *visit
	// typed tells that a comment is to open for a thread, and is not open yet. All
	// keys are for it.
	typed bool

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
	// tracing waits for where the lines of the thread are in the file now.
	tracing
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

// begin sets out for a place, and not for the one before any more. A trip that
// goes on in another way begins anew too, and the keys held for it stay.
func (m *model) begin(t trip) {
	if !t.typed {
		m.end()
	}
	if t.path == "" && t.id == "" {
		return
	}
	m.trips++
	t.n = m.trips
	m.trip = t
}

// end is over with a trip that came to its place, or that the user left. The keys
// that were held for a comment go to it when it is open, and nowhere when it is
// not: they are text, and no commands.
func (m *model) end() {
	if m.trip.typed {
		m.limit.stop()
		if !m.writing() {
			m.held = nil
		}
	}
	m.trip = trip{}
}

// cancel is end for a trip that cannot come to its place. When a comment was to
// open, what is typed next is still meant for that.
func (m *model) cancel() {
	typed := m.trip.typed
	m.end()
	if typed {
		m.dropTyped()
	}
}

// goneBefore is cancel for a file that went before the trip came to it. What is
// typed next for a comment there is only dropped while a message tells why.
func (m *model) goneBefore() tea.Cmd {
	if !m.trip.typed {
		m.cancel()
		return nil
	}
	return m.giveUp(text.Concat(text.Name(m.trip.path), text.Const(" has no changes any more")))
}

// giveUp is cancel, and tells why.
func (m *model) giveUp(why text.Line) tea.Cmd {
	cmd := m.say(why)
	m.cancel()
	return cmd
}

// looksFor reports whether the files are listed once more for the trip.
func (t trip) looksFor() bool { return t.stage == listing || t.stage == relisting }

// goNear sets out for a place in the tab that is on the screen.
func (m *model) goNear(t trip) tea.Cmd {
	m.begin(t)
	if m.loading() {
		return nil
	}
	said := m.land()
	return tea.Batch(said, m.followAnyway())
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
	return m.giveUp(text.Concat(text.Name(t.path), text.Const(" has no changes: Changes stays where it was")))
}

// arrive goes to the line or the comment, now that a file is shown. When that is
// another one the trip is over: one went elsewhere.
func (m *model) arrive() tea.Cmd {
	t, here := m.trip, m.trip.path == m.shown.Path
	switch {
	case t.stage != landing && t.stage != arriving:
		return nil
	case t.visit != nil: // arriveVisit goes on
		m.trip.stage = arriving
		return nil
	case t.id == "":
		m.end()
		if here && t.line > 0 {
			m.intoLines()
			m.diff.ToLine(t.line)
		}
		return nil
	case !m.current(m.sheet):
		return nil
	}
	var cmd tea.Cmd
	if here {
		m.intoLines()
	}
	switch {
	case !here:
	case m.diff.ToComment(t.id):
		if t.edit {
			cmd = m.rewrite(t.id)
		}
	case m.toSentLine(t.id):
	default:
		cmd = m.say(text.Const("the lines of this comment are not shown"))
	}
	m.cancel() // which has nothing to drop when the comment is open
	return cmd
}
