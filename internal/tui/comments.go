package tui

import (
	"context"
	"errors"
	"io"
	"maps"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
)

// comments is what is known of the review comments: the set of them, and how
// far the file they are kept in is behind it.
type comments struct {
	store Comments
	set   *comment.Set
	// revision counts what changes where comments are, so that a Follow of
	// those before it is known to be out of date.
	revision int
	// lost are the comments whose lines were not looked for yet. They are not
	// shown until then.
	lost map[string]bool

	// saving tells that a save is going on: one at a time. retrying tells that
	// one is to come after a failure.
	saving, retrying bool
	told             string // the last failure the user was told of
	loaded           bool
	// back tells that there were comments at the start, which is still to be
	// told.
	back bool
}

type (
	loadedMsg struct {
		result comment.Result
		err    error
	}
	nextCommentsMsg  loadedMsg // another rexiew changed the file
	savedCommentsMsg loadedMsg
	retryMsg         struct{}
	cleanMsg         struct{}
)

const (
	// saveRetry is how long after a failure a save is tried again.
	saveRetry = 30 * time.Second
	// cleanAfter is when files of worktrees that are gone are looked for. It
	// is not to slow down the start.
	cleanAfter = time.Minute
	// lastSave is how long the save at the end can take. The terminal is
	// given back by then, but its shell waits.
	lastSave = 5 * time.Second
)

// load reads the comments that were kept.
func (m *model) load() tea.Cmd {
	return tea.Batch(m.call(func(ctx context.Context) tea.Msg {
		r, err := m.store.Load(ctx)
		return loadedMsg{r, err}
	}), tea.Tick(cleanAfter, func(time.Time) tea.Msg { return cleanMsg{} }))
}

// call runs f beside the screen. What it gives once the program has ended is
// for nobody.
func (m *model) call(f func(ctx context.Context) tea.Msg) tea.Cmd {
	return m.jobs.run(func() tea.Msg {
		msg := f(m.jobs.ctx)
		if m.jobs.ctx.Err() != nil {
			return nil
		}
		return msg
	})
}

func (m *model) onLoaded(msg loadedMsg) tea.Cmd {
	m.loaded = true
	m.back = msg.result.Len() > 0
	return tea.Batch(m.takeComments(msg.result), m.tell(msg.err, readFailed), m.saveComments(), m.nextComments())
}

// nextComments waits for another rexiew to change the comments.
func (m *model) nextComments() tea.Cmd {
	return m.call(func(ctx context.Context) tea.Msg {
		r, err := m.store.Next(ctx)
		return nextCommentsMsg{r, err}
	})
}

func (m *model) onNextComments(msg nextCommentsMsg) tea.Cmd {
	return tea.Batch(m.takeComments(msg.result), m.tell(msg.err, readFailed), m.saveComments(), m.nextComments())
}

// takeComments brings in what is in the file.
func (m *model) takeComments(r comment.Result) tea.Cmd {
	m.takeInto(m.set, func() { m.set.Take(r) })
	if r.Bad == "" {
		return nil
	}
	m.log.Warn("the comments could not be read and were set aside", logging.KeyFile, r.Bad)
	return m.say(text.Concat(text.Const("the comments could not be read: kept as "), text.Name(r.Bad)))
}

// takeInto does what can bring comments into set, and has the new ones followed
// to where they are now.
func (m *model) takeInto(set *comment.Set, do func()) {
	was := map[string]*comment.Code{}
	for _, i := range set.List(nil) {
		was[i.ID] = i.Code
	}
	do()
	fresh := false
	for _, i := range set.List(nil) {
		if was[i.ID] == i.Code {
			continue
		}
		fresh = true
		if i.Code.View.Scope != comment.Commits { // those stay where they are
			m.lost[i.ID] = true
		}
	}
	if fresh {
		m.revision++
		m.unplaced, m.looking.due, m.all.due, m.strayed = true, true, true, true
	}
	m.showComments()
}

// saveComments writes what is not in the file yet, after the save that is going
// on.
func (m *model) saveComments() tea.Cmd {
	if m.saving {
		return nil
	}
	c, ok := m.set.Unsaved()
	if !ok {
		return nil
	}
	m.saving = true
	// First, so that the file has no older text of it than that of the comments.
	keep := m.draftKeeper()
	return m.call(func(ctx context.Context) tea.Msg {
		if err := keep(); err != nil {
			m.log.Warn("cannot keep what is being saved", logging.KeyError, err)
		}
		r, err := m.store.Save(ctx, c)
		return savedCommentsMsg{r, err}
	})
}

func (m *model) onSavedComments(msg savedCommentsMsg) tea.Cmd {
	m.saving = false
	took := m.takeComments(msg.result)
	if msg.err == nil {
		m.told = ""
		return tea.Batch(took, m.saveComments())
	}
	cmds := []tea.Cmd{took, m.tell(msg.err, saveFailed)}
	if !m.retrying {
		m.retrying = true
		cmds = append(cmds, tea.Tick(saveRetry, func(time.Time) tea.Msg { return retryMsg{} }))
	}
	return tea.Batch(cmds...)
}

var (
	readFailed = text.Const("could not read the comments: ")
	saveFailed = text.Const("could not save the comments: ")
)

// tell says why the comments could not be read or saved. The same failure is
// told once: it comes again with every try.
func (m *model) tell(err error, what text.Line) tea.Cmd {
	if err == nil {
		return nil
	}
	m.log.Warn("the file of the comments", logging.KeyError, err)
	why := err.Error()
	if errors.Is(err, comment.ErrNewer) {
		why = comment.ErrNewer.Error()
	}
	if m.told == why {
		return nil
	}
	m.told = why
	if errors.Is(err, comment.ErrNewer) {
		return m.say(text.Const("a newer rexiew keeps the comments here: those of this one are not saved"))
	}
	return m.say(text.Concat(what, text.Clean(why).Line()))
}

// clean removes what is kept for worktrees that are gone.
func (m *model) clean() tea.Cmd {
	return m.jobs.run(func() tea.Msg {
		if err := m.store.Clean(m.jobs.ctx, time.Now()); err != nil && m.jobs.ctx.Err() == nil {
			m.log.Warn("cannot remove old comments", logging.KeyError, err)
		}
		return nil
	})
}

// keepWhenDone saves the comments as soon as ctx ends, which is when the end is
// asked for from outside. The event loop can be stuck by then, in writing to a
// terminal that nobody reads. The function it gives waits for that, or has it
// not happen any more.
func (m *model) keepWhenDone(ctx context.Context) (wait func()) {
	saved := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(saved)
		defer logPanic(m.log)
		if err := m.keepAll(ctx); err != nil {
			m.log.Warn("cannot save the comments yet", logging.KeyError, err)
		}
	})
	return func() {
		if !stop() {
			<-saved
		}
	}
}

// finish is for the end, when the event loop is over. The comments do not wait
// for what still runs: none of it has the set of them. A send that is past its
// paste is taken in after it, and cut tells of one that did not get that far
// with all of its text. out is the terminal, given back.
func (m *model) finish(ctx context.Context, out io.Writer) (err, cut error) {
	m.jobs.cancel()
	err = m.keepAll(ctx)
	m.waitLast(out)
	took, cut := m.takeLast()
	if took {
		err = m.keepAll(ctx)
	}
	if m.drafts.file != nil {
		m.drafts.file.Close()
	}
	if serr := m.size.flush(); serr != nil {
		m.log.Warn("cannot keep the size of the list", logging.KeyError, serr)
	}
	return err, cut
}

// keepAll saves what is not saved yet, what is being written included. The
// model does nothing more from then on. A second call waits for the first and
// saves what that one could not, if anything. ctx may have ended.
func (m *model) keepAll(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ended {
		m.ended = true
		m.saveWritten(m.set)
		m.keepLast()
	}
	ctx, done := context.WithTimeout(context.WithoutCancel(ctx), lastSave)
	defer done()
	err := keep(ctx, m.set, m.store)
	m.keepLast()
	// What was sent comes last, and whatever becomes of it is nothing to the
	// comments that were not.
	if serr := keep(ctx, m.sent.set, m.sent.store); serr != nil {
		m.log.Warn("cannot save the comments that were sent", logging.KeyError, serr)
	}
	return err
}

// keep saves what of set is not saved yet.
func keep(ctx context.Context, set *comment.Set, store interface {
	Save(ctx context.Context, c comment.Changes) (comment.Result, error)
}) error {
	// Twice, for when the file turns out to be broken: all is to be saved
	// then, and not only what was new.
	for range 2 {
		c, ok := set.Unsaved()
		if !ok {
			return nil
		}
		r, err := store.Save(ctx, c)
		set.Take(r)
		if err != nil {
			return err
		}
	}
	return nil
}

// current reports whether the lines of a sheet of the tab on the screen are those
// of the changes as they were last read. Only then do comments have a place on
// them.
func (m *model) current(s *sheet) bool {
	return s.lines != nil && s.shown.Path != "" && s.chosen == s.shown &&
		(m.tab == filesTab || m.byPath[s.shown.Path] == s.shown)
}

// boxes are the comments of the file of a sheet of the tab on the screen, for its
// pane.
func (m *model) boxes(s *sheet) []diffpane.Comment {
	s.page = m.set.Page(m.seen(), commented(s.shown), s.lines.Rows)
	out := make([]diffpane.Comment, 0, len(s.page.Boxes))
	for _, b := range s.page.Boxes {
		if !m.lost[b.ID] {
			out = append(out, diffpane.Comment{ID: b.ID, From: b.From, To: b.To, Where: where(s.shown.Path, b.Place.Range), Text: b.Text, Stale: b.Place.Stale})
		}
	}
	return append(out, m.sentBoxes(s)...)
}

// placing tells that a comment is there, on lines that are still to be looked
// for: it cannot be opened yet, and nothing else be written in its place.
func (m *model) placing() tea.Cmd {
	return m.refuse(text.Const("a comment here is just being placed: try again"))
}

// showComments draws the comments as they are now. The lines on the screen
// that are not those of now keep what they have until they are.
func (m *model) showComments() {
	m.countComments()
	for _, s := range m.desk.sheets() {
		if m.current(s) {
			s.diff.SetComments(m.boxes(s))
		}
	}
}

// countComments tells the lists how many comments there are.
func (m *model) countComments() {
	// Nobody finds the place of a comment that is not there any more.
	maps.DeleteFunc(m.lost, func(id string, _ bool) bool {
		_, there := m.itemOf(id)
		return !there
	})
	m.list.SetComments(m.set.Count(m.seen()))
	m.quotes()
	if p, ok := m.over.(*commentsPopup); ok && !p.reload() {
		m.closePopup()
	}
}

// commented is a file for the comments.
func commented(f changes.File) comment.File {
	version := func(v git.Version) comment.Version {
		if v == (git.Version{}) {
			return comment.Version{}
		}
		return comment.Version{There: true, Unread: f.Skip != git.NotSkipped, Text: v.Text}
	}
	return comment.File{Path: f.Path, From: f.OldPath, Old: version(f.Old), New: version(f.New)}
}

// where is the lines of a comment in words, as in cart.go:38-46.
func where(path string, r comment.Range) text.Line {
	return text.Concat(text.Name(path[strings.LastIndexByte(path, '/')+1:]), text.Const(":"), linesOf(r))
}

func linesOf(r comment.Range) text.Line {
	l := r.New
	var removed text.Line
	if l.None() {
		l, removed = r.Old, text.Const(" (removed)")
	}
	out := text.Int(l.Start)
	if l.End != l.Start {
		out = text.Concat(out, text.Const("-"), text.Int(l.End))
	}
	return text.Concat(out, removed)
}

// plural is n of something, with the word for one or for more.
func plural(n int, one, more text.Line) text.Line {
	if n == 1 {
		more = one
	}
	return text.Concat(text.Int(n), more)
}
