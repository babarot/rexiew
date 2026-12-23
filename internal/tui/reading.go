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

// looking follows the comments that the changes on the screen do not tell of:
// those on lines deleted in another scope and, while commits are shown, all that
// are about the files as they are now. They are in the list of comments, which
// is to say when one is stale. It costs one more read, beside the screen, and
// none when there are no such comments.
type looking struct {
	// due tells that they are to be looked for, and on that it goes on.
	due, on bool
	// unseen are those whose scope could not be read the last time.
	unseen map[string]bool
}

type lookedMsg struct {
	view   comment.View // the one on the screen when it began
	places comment.Places
	unseen map[string]bool
}

// lookElsewhere begins that when it is due. Update calls it after every message.
// It keeps out of the way of bringIn, whose answer is about all comments and
// would put these back.
func (m *model) lookElsewhere() tea.Cmd {
	if !m.looking.due || m.looking.on || m.running || m.loading() || !m.loaded {
		return nil
	}
	m.looking.due = false
	view := m.view
	items := comment.Untold(m.set.List(nil), comment.Now{View: view})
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
		out := lookedMsg{view: view, unseen: map[string]bool{}}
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

func (m *model) onLooked(msg lookedMsg) {
	m.looking.on = false
	if msg.view != m.view || m.running {
		m.looking.due = true
		return
	}
	m.looking.unseen = msg.unseen
	m.set.Move(msg.places) // the others are not among them, which is no news
	m.showComments()
}
