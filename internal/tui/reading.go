package tui

import (
	"context"
	"errors"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
)

// readNow reads the files as they are at this moment, for a send and a copy.
// What is on the screen can be older, and is of one scope alone, while the
// comments can be from several. Each view they were written in is read, so that
// what is told of a comment is the same whichever scope is on the screen.
//
// A view that cannot be read, as one whose base is gone, holds nothing up: its
// comments on lines that are in the file go by the other views, and those on
// deleted lines stay as they are, which is what comment.Untold finds. The
// versions of commits never change, so comments on them need nothing read.
func (m *model) readNow(ctx context.Context, items []comment.Item) ([]comment.Now, error) {
	needed := comment.Untold(items)
	if len(needed) == 0 {
		return nil, nil
	}
	// The first one is what tells of the lines of the views that cannot be
	// read, and fails when nothing here can.
	uncommitted := comment.View{Scope: comment.Uncommitted}
	out, errs := m.readViews(ctx, append([]comment.View{uncommitted}, viewsOf(needed)...), items)
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if err := errs[uncommitted]; err != nil {
		if _, many := errors.AsType[*git.TooManyFilesError](err); !many {
			return nil, err
		}
	}
	if len(out) == 0 {
		// Too much changed to tell what. The files themselves can still be read,
		// but nothing tells what the lines that were deleted are now.
		out = append(out, now(comment.View{}, nil, items, m.tree))
	}
	return out, nil
}

// viewsOf are the views that items were written in.
func viewsOf(items []comment.Item) []comment.View {
	var out []comment.View
	for _, i := range items {
		if !slices.Contains(out, i.Code.View) {
			out = append(out, i.Code.View)
		}
	}
	return out
}

// readViews reads the working tree once and compares it as each of views does.
// What cannot be read is left out, and errs tells why.
func (m *model) readViews(ctx context.Context, views []comment.View, items []comment.Item) (nows []comment.Now, errs map[comment.View]error) {
	var known []comment.View
	var scopes []changes.Scope
	for _, v := range views {
		if s := scopeOf(v); s != nil && !slices.Contains(known, v) {
			known, scopes = append(known, v), append(scopes, s)
		}
	}
	errs = map[comment.View]error{}
	for n, r := range m.reader.Once(ctx, scopes...) {
		if r.Err != nil {
			errs[known[n]] = r.Err
			continue
		}
		files := make([]comment.File, len(r.Files))
		for i, f := range r.Files {
			files[i] = commented(changes.File{File: f})
		}
		nows = append(nows, now(known[n], files, items, m.tree))
	}
	return nows, errs
}

// asWritten tells that n comments went out without having been looked for, and
// is empty when there are none.
func asWritten(n int) text.Line {
	if n == 0 {
		return text.Line{}
	}
	return text.Concat(text.Const(" · "), plural(n, text.Const(" is as it was written: its scope could not be read"),
		text.Const(" are as they were written: their scopes could not be read")))
}

// looking follows the comments that what is on the screen does not tell of:
// those on lines deleted in another scope, while commits are shown all that are
// about the files as they are now, and in the Files tab those in other files.
// They are in the list of comments, which is to say when one is stale. It costs
// one more read, beside the screen, and none when there are no such comments.
type looking struct {
	// due tells that they are to be looked for, and on that it goes on.
	due, on bool
	// unseen are those whose scope could not be read the last time.
	unseen map[string]bool
}

type lookedMsg struct {
	view     comment.View // the one on the screen when it began
	revision int
	items    []comment.Item
	places   comment.Places
	unseen   map[string]bool
}

// lookElsewhere begins that when it is due. Update calls it after every message.
// It keeps out of the way of bringIn, whose answer is about all comments and
// would put these back.
func (m *model) lookElsewhere() tea.Cmd {
	if !m.looking.due || m.looking.on || m.running || m.loading() || !m.loaded {
		return nil
	}
	m.looking.due = false
	view, revision := m.seen(), m.revision
	items := m.untold()
	if len(items) == 0 {
		m.looking.unseen = nil
		return nil
	}
	m.looking.on = true
	return m.call(func(ctx context.Context) tea.Msg {
		views := viewsOf(items)
		if slices.ContainsFunc(items, func(i comment.Item) bool { return i.Code.Now() }) {
			// It tells of these also when their own view cannot be read.
			views = append(views, comment.View{Scope: comment.Uncommitted})
		}
		nows, errs := m.readViews(ctx, views, items)
		for _, err := range errs {
			m.log.Debug("cannot look for the comments of another scope", logging.KeyError, err)
		}
		out := lookedMsg{view: view, revision: revision, items: items, unseen: map[string]bool{}}
		for _, i := range comment.Untold(items, nows...) {
			out.unseen[i.ID] = true
		}
		var err error
		if out.places, err = comment.Follow(ctx, items, nows...); err != nil {
			return nil // the program has ended
		}
		return out
	})
}

// untold are the comments that what is on the screen does not tell of.
func (m *model) untold() []comment.Item {
	switch {
	case m.tab == filesTab:
		return slices.DeleteFunc(comment.Untold(m.set.List(nil)), m.toldHere)
	case m.state == nil:
		return comment.Untold(m.set.List(nil))
	}
	return comment.Untold(m.set.List(nil), comment.Now{View: m.view})
}

// toldHere reports whether a comment is followed along with the file on the screen
// of the Files tab.
func (m *model) toldHere(i comment.Item) bool {
	return i.Code.Now() && i.Place.Path == m.all.followed && i.Place.Path == m.chosen.Path
}

func (m *model) onLooked(msg lookedMsg) tea.Cmd {
	m.looking.on = false
	if msg.view != m.seen() || m.running {
		m.looking.due = true
		return nil
	}
	m.looking.unseen = msg.unseen
	if msg.revision != m.revision && len(m.lost) > 0 {
		m.looking.due = true
	}
	files := m.tab == filesTab
	for _, i := range msg.items {
		// The lines on the screen are of another read, which has the last word.
		if now, ok := m.set.Get(i.ID); files && ok && m.toldHere(now) {
			msg.places.Drop(i.ID)
		}
	}
	moved := m.set.Move(msg.places) // the others are not among them, which is no news
	if files {
		m.strayed = m.strayed || len(moved.Files) > 0
	}
	for _, i := range msg.items {
		now, ok := m.set.Get(i.ID)
		switch {
		case !ok || msg.revision != m.revision:
		case files && m.toldHere(now) && !m.toldHere(i): // it came to the file on the screen
			m.lost[i.ID], m.all.due = true, true
		default:
			delete(m.lost, i.ID)
		}
	}
	m.showComments()
	return m.tellBack()
}
