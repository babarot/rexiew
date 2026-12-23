package tui

import (
	"context"
	"errors"
	"io/fs"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
)

// following brings in what was read: the lines and the comments on them change
// in one step, so the comments are followed to their new lines before anything
// of it is shown.
type following struct {
	tree Worktree
	// pending is what was read and is not shown yet. The reader is not asked
	// for more until it is.
	pending *changes.Update
	// unplaced tells that there are comments to follow, whether or not
	// anything was read.
	unplaced bool
	running  bool
	// ready is the text that was prepared along with it.
	ready struct {
		file changes.File
		prepared
	}
}

// followedMsg tells where the comments are in a state, with the text of the
// file on the screen as it is then.
type followedMsg struct {
	state    *changes.State
	revision int
	places   comment.Places
	file     changes.File
	prepared // empty when the file did not change
}

// bringIn takes in what is pending. While a comment is written it waits, since
// the lines would change under it. Update calls it after every message.
func (m *model) bringIn() tea.Cmd {
	if m.tab != changesTab || m.running || m.writing() || m.pending == nil && !m.unplaced {
		return nil
	}
	s := m.state
	if m.pending != nil {
		s = m.pending.State
	}
	if s == nil && m.pending == nil {
		return nil // there is nothing to follow them in
	}
	f, changed := m.next(s)
	var p prepared
	if changed {
		p, _ = m.readyOf(f)
	}
	known, prepare := !changed || m.enough(f, p), m.prepare(f)
	if s == nil || !m.unplaced && known && (s == m.state || m.set.Len() == 0) {
		return m.commit()
	}

	m.running = true
	items, revision, view := m.set.List(nil), m.revision, m.view
	return m.call(func(ctx context.Context) tea.Msg {
		out := followedMsg{state: s, revision: revision, file: f, prepared: p}
		var err error
		if !known {
			if out.prepared, err = prepare(ctx); err != nil {
				return nil // the program has ended
			}
		}
		if out.places, err = comment.Follow(ctx, items, now(view, commentedAll(s.Files), items, m.tree)); err != nil {
			return nil
		}
		return out
	})
}

// commentedAll are files for the comments.
func commentedAll(files []changes.File) []comment.File {
	out := make([]comment.File, len(files))
	for i, f := range files {
		out[i] = commented(f)
	}
	return out
}

// now is the files that comments are followed to in a view: those that changed,
// and those of the working tree with a comment.
func now(view comment.View, changed []comment.File, items []comment.Item, tree Worktree) comment.Now {
	n := comment.Now{View: view, Files: changed}
	for _, p := range n.Missing(items) {
		c, skip, err := tree.ReadFile(p)
		v := comment.Version{There: true, Unread: true}
		switch {
		case errors.Is(err, fs.ErrNotExist):
			v = comment.Version{}
		case err != nil: // nothing is known of it, so its comments stay
			continue
		case skip == git.NotSkipped:
			v = comment.Text(c.Text)
		}
		n.Files = append(n.Files, comment.File{Path: p, Old: v, New: v})
	}
	return n
}

// next is the file on the screen as it is in s, when that is another version of
// it.
func (m *model) next(s *changes.State) (changes.File, bool) {
	if s == nil || m.chosen.Path == "" || m.chosen.Path != m.shown.Path {
		return changes.File{}, false
	}
	i := slices.IndexFunc(s.Files, func(f changes.File) bool { return f.Path == m.chosen.Path })
	if i < 0 || s.Files[i] == m.chosen {
		return changes.File{}, false
	}
	return s.Files[i], true
}

// commit shows what is pending, and asks for what comes next.
func (m *model) commit() tea.Cmd {
	u := *m.pending
	m.pending = nil
	return tea.Batch(m.onUpdate(u), m.nextUpdate())
}

// onFollowed shows the comments at their places, along with what is pending. When
// anything has changed since, bringIn starts over.
func (m *model) onFollowed(msg followedMsg) tea.Cmd {
	m.running = false
	if m.tab != changesTab { // it begins anew on the way back
		return nil
	}
	s := m.state
	if m.pending != nil {
		s = m.pending.State
	}
	f, changed := m.next(s)
	if m.writing() || msg.state != s || msg.revision != m.revision || changed && f != msg.file {
		return nil
	}
	m.unplaced = false
	moved := m.set.Move(msg.places)
	if moved.Again {
		m.unplaced = true
	} else {
		clear(m.lost)
	}
	fresh := m.pending != nil && s != m.state
	var cmds []tea.Cmd
	if m.pending != nil {
		m.ready.file, m.ready.prepared = msg.file, msg.prepared
		cmds = append(cmds, m.commit())
		m.ready.file, m.ready.prepared = changes.File{}, prepared{}
	}
	m.showComments()
	switch {
	case m.back:
		cmds = append(cmds, m.tellBack())
	case fresh && len(moved.Files) > 0:
		cmds = append(cmds, m.say(movedWords(moved.Files)))
	}
	return tea.Batch(cmds...)
}

// tellBack tells once of the comments of the last time, when all were looked
// for.
func (m *model) tellBack() tea.Cmd {
	if !m.back || len(m.lost) > 0 {
		return nil
	}
	m.back = false
	return m.say(m.backAgain())
}

// backAgain tells of the comments of the last time.
func (m *model) backAgain() text.Line {
	t := plural(m.set.Len(), text.Const(" unsent comment is back"), text.Const(" unsent comments are back"))
	if n := m.set.Stale(); n > 0 {
		t = text.Concat(t, text.Const(" · "), text.Int(n), text.Const(" stale"))
	}
	return t
}

// movedWords tells what became of comments when their files changed.
func movedWords(files []comment.MovedIn) text.Line {
	followed, stale := 0, 0
	for _, f := range files {
		followed += f.Followed
		stale += f.Stale
	}
	t := text.Concat(text.Name(files[0].Path), text.Const(" changed"))
	if len(files) > 1 {
		t = text.Concat(text.Int(len(files)), text.Const(" files changed"))
	}
	if followed > 0 {
		t = text.Concat(t, text.Const(" · "), plural(followed, text.Const(" comment followed its code"), text.Const(" comments followed their code")))
	}
	if stale > 0 {
		t = text.Concat(t, text.Const(" · "), plural(stale, text.Const(" comment is stale: its lines were rewritten"),
			text.Const(" comments are stale: their lines were rewritten")))
	}
	return t
}
