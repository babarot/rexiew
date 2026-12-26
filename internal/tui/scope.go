package tui

import (
	"context"
	"maps"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
)

// scoping is what is compared, and what there is to choose from.
type scoping struct {
	refs Refs
	// view is what is asked for. The comments go by it, and the changes on the
	// screen are of it, or none are while they are read.
	view comment.View
	// base is what the branch scope compares with, and empty until it is known.
	base string
	// asking tells that the base is asked for, and toBranch that the branch
	// scope is waiting for it.
	askingBase, toBranch bool
	// gone is a base that was chosen before and is not there any more, which is
	// told of when it matters.
	gone string
	// picked is the commits that were chosen last, and known what is known of
	// all that were chosen since the start.
	picked comment.View
	known  map[comment.View]picked
	// kept are the places in the files of the scopes that are not on the
	// screen.
	kept map[comment.Scope]map[string]diffpane.Place
}

// picked is what the header tells of the commits that were chosen.
type picked struct {
	n       int
	subject string // when it is one
}

type baseMsg struct {
	name, gone string
	err        error
}

type savedBaseMsg struct{ err error }

// scopeOf is what the reader is to read for a view, and nil for one that compares
// nothing.
func scopeOf(v comment.View) changes.Scope {
	switch v.Scope {
	case comment.Uncommitted:
		return changes.Uncommitted{}
	case comment.Branch:
		return changes.Branch{Base: v.Base}
	case comment.LastTurn:
		if v.From != "" {
			return changes.Since{Tree: git.Tree(v.From)}
		}
	case comment.Commits:
		return changes.Commits{From: v.From, To: v.To}
	}
	return nil
}

// viewAt is the view of a scope as it was chosen last. ok is false when there is
// something to choose or to wait for first.
func (m *model) viewAt(s comment.Scope) (v comment.View, ok bool) {
	switch s {
	case comment.Branch:
		return comment.View{Scope: s, Base: m.base}, m.base != ""
	case comment.LastTurn:
		return m.lastTurn(), true
	case comment.Commits:
		return m.picked, m.picked != comment.View{}
	}
	return comment.View{Scope: s}, true
}

// start is what to show first.
func (m *model) start() tea.Cmd {
	cmds := []tea.Cmd{m.askBase()}
	switch startScope(m.settings.Start) {
	case comment.Branch:
		// Nothing is read before the base is known: it would not be shown.
		m.view, m.toBranch = comment.View{Scope: comment.Branch}, true
		return tea.Batch(cmds...)
	case comment.LastTurn:
		// It is read once it is known what it began with.
		m.view = comment.View{Scope: comment.LastTurn}
		m.noteTurn()
		return tea.Batch(cmds...)
	}
	return tea.Batch(append(cmds, m.nextUpdate())...)
}

// nextScope goes to the scope after this one. That of the commits is one of
// them once some were chosen.
func (m *model) nextScope() tea.Cmd {
	switch m.view.Scope {
	case comment.Uncommitted:
		return m.toScope(comment.Branch)
	case comment.Branch:
		return m.toScope(comment.LastTurn)
	case comment.LastTurn:
		if _, ok := m.viewAt(comment.Commits); ok {
			return m.toScope(comment.Commits)
		}
	}
	return m.toScope(comment.Uncommitted)
}

// toScope goes to a scope, or to what has to be chosen for it first.
func (m *model) toScope(s comment.Scope) tea.Cmd {
	v, ok := m.viewAt(s)
	switch {
	case ok && s == comment.Branch:
		return m.lookAtBranch()
	case ok:
		return m.look(v)
	case s == comment.Commits:
		return m.openCommits()
	}
	m.toBranch = true
	return m.askBase()
}

// look has the changes of another view read and shown. What was there goes at
// once: lines of one scope below the name of another would be taken for what they
// are not. Only the picture of it stays for a moment, see steady. Its comments
// stay, wherever they are shown.
//
// In the Files tab it is done beside the screen, which stays as it is.
func (m *model) look(v comment.View) tea.Cmd {
	if v != m.view && m.tab == changesTab {
		m.cancel()
	}
	return m.lookOn(v)
}

// lookOn is look on the way to a comment that is to be seen there.
func (m *model) lookOn(v comment.View) (cmd tea.Cmd) {
	if v.Scope != comment.Branch {
		m.toBranch = false
	}
	if v == m.view {
		return nil
	}
	m.onChanges(func() { cmd = m.lookAt(v) })
	return cmd
}

func (m *model) lookAt(v comment.View) tea.Cmd {
	seen := m.tab == changesTab
	for _, s := range m.desk.sheets() {
		if m.stack != nil && s.shown.Path != "" {
			m.places[s.shown.Path] = s.diff.Place()
		}
	}
	if m.shown.Path != "" && seen {
		m.places[m.shown.Path] = m.diff.Place()
	}
	m.kept[m.view.Scope] = m.places
	places := maps.Clone(m.kept[v.Scope])
	if places == nil {
		places = map[string]diffpane.Place{}
	}
	if m.shown.Path != "" { // the same file is opened where one is in it
		places[m.shown.Path] = m.places[m.shown.Path]
	}
	m.places = places

	m.view = v
	m.state, m.err, m.byPath = nil, nil, nil
	left := m.emptyStack()
	m.chosen, m.shown, m.lines = changes.File{}, changes.File{}, nil
	m.list.SetUnknown()
	if m.noTurn() {
		m.list.SetFiles(nil)
		m.looking.due = true
	}
	m.pending = nil
	var next tea.Cmd
	if s := scopeOf(v); s != nil {
		m.reader.SetScope(s)
		next = m.nextUpdate()
	}
	if !seen {
		return tea.Batch(left, next)
	}
	m.unask()
	m.forget()
	m.unrender()
	m.diff.ClearChoice()
	m.spin.step = 0
	m.showNote()
	m.countComments()
	return tea.Batch(left, next, m.waitForSpinner(), m.keepPicture())
}

// askBase asks what the branch scope is to compare with: what was chosen in this
// worktree, or else the default branch.
func (m *model) askBase() tea.Cmd {
	if m.askingBase {
		return nil
	}
	m.askingBase = true
	return m.call(func(ctx context.Context) tea.Msg {
		saved, err := m.refs.SavedBase(ctx)
		if err != nil {
			m.log.Warn("cannot read the base that was chosen", logging.KeyError, err)
		}
		if saved != "" {
			if _, err := m.refs.FindCommit(ctx, saved); err == nil {
				return baseMsg{name: saved}
			}
		}
		name, err := m.refs.DefaultBase(ctx)
		return baseMsg{name, saved, err}
	})
}

func (m *model) onBase(msg baseMsg) tea.Cmd {
	m.askingBase = false
	if m.base == "" { // else one was chosen meanwhile
		m.base, m.gone = msg.name, msg.gone
	}
	if !m.toBranch {
		return nil
	}
	m.toBranch = false
	if m.writing() && m.tab == changesTab { // the lines it is about would go away under it
		return m.say(text.Const("the branch scope waited for your comment: choose it again"))
	}
	if m.base == "" {
		m.log.Warn("cannot find a base", logging.KeyError, msg.err)
		return tea.Batch(m.look(comment.View{Scope: comment.Uncommitted}),
			m.say(text.Const("no branch to compare with: choose one")))
	}
	return m.lookAtBranch()
}

func (m *model) lookAtBranch() tea.Cmd {
	cmd := m.look(comment.View{Scope: comment.Branch, Base: m.base})
	if m.gone == "" {
		return cmd
	}
	gone := m.gone
	m.gone = ""
	return tea.Batch(cmd, m.say(text.Concat(text.Name(gone), text.Const(" is gone: comparing with "), text.Name(m.base))))
}

// useBase compares with another base from now on, also the next time.
func (m *model) useBase(name string) tea.Cmd {
	m.base, m.gone = name, ""
	return tea.Batch(m.lookAtBranch(), m.call(func(ctx context.Context) tea.Msg {
		return savedBaseMsg{m.refs.SaveBase(ctx, name)}
	}))
}

func (m *model) onSavedBase(msg savedBaseMsg) tea.Cmd {
	if msg.err == nil {
		return nil
	}
	m.log.Warn("cannot keep the base", logging.KeyError, msg.err)
	return m.say(text.Concat(text.Const("could not keep the base for the next time: "), text.Clean(msg.err.Error()).Line()))
}

// useCommits shows the commits from the older one to the newer one, which are n.
func (m *model) useCommits(from, to git.Commit, n int) tea.Cmd {
	v := comment.View{Scope: comment.Commits, From: from.ID, To: to.ID}
	m.picked, m.known[v] = v, picked{n, to.Subject}
	return m.look(v)
}

// lookFor goes to the view a comment was written in. What it compares is what is
// chosen for its scope from then on, though not for the next time.
func (m *model) lookFor(v comment.View) tea.Cmd {
	switch v.Scope {
	case comment.Branch:
		m.base, m.gone = v.Base, ""
	case comment.Commits:
		m.picked = v
	}
	return m.lookOn(v)
}

// scopeName is a scope as the header calls it.
func scopeName(s comment.Scope) text.Line {
	switch s {
	case comment.Branch:
		return text.Const("branch")
	case comment.LastTurn:
		return text.Const("last turn")
	case comment.Commits:
		return text.Const("commits")
	case comment.Files:
		return text.Const("Files")
	}
	return text.Const("uncommitted")
}

// viewName is a view in a few words, as in "branch vs main".
func viewName(v comment.View) text.Line {
	switch {
	case v.Scope == comment.Branch:
		return text.Concat(text.Const("branch vs "), text.Name(v.Base))
	case v.Scope == comment.Commits && v.From == v.To:
		return text.Concat(text.Const("commit "), short(v.To))
	case v.Scope == comment.Commits:
		return text.Concat(text.Const("commits "), commitRange(v))
	}
	return scopeName(v.Scope)
}

func commitRange(v comment.View) text.Line {
	if v.From == v.To {
		return short(v.To)
	}
	return text.Concat(short(v.From), text.Const(".."), short(v.To))
}

// short is a commit as people write it, and as an agent is told of it.
func short(id string) text.Line { return text.Name(id[:min(len(id), 7)]) }
