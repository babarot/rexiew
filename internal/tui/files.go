package tui

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/listpane"
)

// AllFiles tells of every file of the working tree, whether or not it changed.
type AllFiles interface {
	// Next waits until a file was written, made or removed. Its error is for the
	// end of ctx only.
	Next(ctx context.Context) (changes.AllUpdate, error)
	Refresh()
	// Read reads one of them as it is now. It can block.
	Read(ctx context.Context, path string) (changes.Entry, error)
	// InFolder tells what is in an ignored folder now. It can block.
	InFolder(ctx context.Context, path string) (git.Inside, error)
}

// opened are the ignored folders that the user opened, by path, with the paths
// that are in them. It is never changed, so that a job can read it.
type opened map[string][]string

// with is o with another one, and without is o without one and those in it.
func (o opened) with(path string, in []string) opened {
	out := maps.Clone(o)
	if out == nil {
		out = opened{}
	}
	out[path] = in
	return out
}

func (o opened) without(path string) opened {
	out := maps.Clone(o)
	maps.DeleteFunc(out, func(p string, _ []string) bool { return strings.HasPrefix(p, path) })
	return out
}

// inside are the paths of what is in the folder at path. When these are not all,
// those on the way to the files of needed are there anyway.
func inside(path string, in git.Inside, needed []string) []string {
	if !in.More {
		return in.Paths
	}
	out := slices.Clone(in.Paths)
	for _, p := range needed {
		if rest, ok := strings.CutPrefix(p, path); ok {
			if i := strings.IndexByte(rest, '/'); i >= 0 {
				rest = rest[:i+1]
			}
			out = append(out, path+rest)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// allListed is the list made of all files and of the folders that were open then.
type allListed struct {
	files  *git.Listing
	opened opened
	turn   int // all.turn when it was begun
	list   *listpane.Prepared
}

func newListed(files *git.Listing, o opened, turn int) *allListed {
	out := make([]listpane.File, len(files.Paths), len(files.Paths)+len(files.Ignored))
	for i, p := range files.Paths {
		out[i].Path = p
	}
	var folders []listpane.Folder
	var add func(paths []string)
	add = func(paths []string) {
		for _, p := range paths {
			if !strings.HasSuffix(p, "/") {
				out = append(out, listpane.File{Path: p, Ignored: true})
				continue
			}
			in, open := o[p]
			folders = append(folders, listpane.Folder{Path: p, Open: open})
			add(in)
		}
	}
	add(files.Ignored)
	return &allListed{files, o, turn, listpane.Prepare(out, folders...)}
}

// maxPlaces is how many files of the Files tab the place is kept of. Each holds
// on to the text of its file.
const maxPlaces = 32

// all is what is known of all files, for the Files tab. They are listed only
// while that tab is on the screen.
type all struct {
	from AllFiles
	// known is the files that the list has, or nil before they were listed.
	known *git.Listing
	err   error // why the last listing failed

	// wait is the number of the last Next, and stop ends it. took is that of
	// the last one taken in: an older one can come after it.
	wait, took int
	stop       context.CancelFunc
	// pending is what was listed and is not shown yet: while a comment is
	// written nothing moves.
	pending *allMsg
	asked   bool // by the user, who is told that it was done
	// sought is a place whose file is not in the list, until the next listing
	// tells whether it is there now.
	sought sought

	// due tells that the file on the screen is to be read again, and reading the
	// request that does it.
	due     bool
	reading int
	// opened are the ignored folders that are open, and turn counts how often the
	// user opened or closed one. relisted is a list with that, not shown yet.
	opened   opened
	turn     int
	relisted *allListed
	// opening tells that folders are being opened for the comment that m.target
	// is about.
	opening bool
	// followed is the file whose comments were followed when it was read.
	followed string
	// recent are the files that places are kept of, the latest last.
	recent []string
}

// sought is a place to go to, and the file that was on the screen when it was
// asked for: who goes elsewhere meanwhile stays there.
type sought struct {
	spot
	from string
	// listed tells that the files were listed since, and that only the list on
	// the screen is still to come.
	listed bool
}

type allMsg struct {
	n int
	changes.AllUpdate
	list *allListed // nil when the files are the same as before
}

type (
	// openedMsg is what is in an ignored folder that was opened.
	openedMsg struct {
		path string
		in   git.Inside
		err  error
	}
	// openedToMsg is what is in the folders on the way to a file.
	openedToMsg struct {
		path string // of the one that err is about
		in   opened
		err  error
	}
	relistedMsg struct{ list *allListed }
)

// wholeMsg is a file as it was read, ready to be shown.
type wholeMsg struct {
	request  int
	revision int
	entry    changes.Entry
	err      error
	prepared // with no text when the file has no lines
	// followed are the comments that were followed to it.
	followed []comment.Item
	places   comment.Places
}

// openAll is for coming to the tab. The file is read again before it is shown,
// as nobody looked at it since.
func (m *model) openAll() tea.Cmd {
	m.shown, m.lines, m.all.followed, m.all.opening = changes.File{}, nil, "", false
	m.looking.due = true
	cmds := []tea.Cmd{m.listAll()}
	if m.all.known == nil {
		m.showNote()
		return tea.Batch(cmds...)
	}
	m.chosen = changes.File{}
	return tea.Batch(append(cmds, m.land(), m.follow())...)
}

// leaveAll stops listing the files, which costs time after every change.
func (m *model) leaveAll() {
	if m.all.stop != nil {
		m.all.stop()
		m.all.stop = nil
	}
}

// listAll waits for what there is to know next.
func (m *model) listAll() tea.Cmd {
	if m.all.stop != nil || m.all.pending != nil {
		return nil
	}
	ctx, stop := context.WithCancel(m.jobs.ctx)
	m.all.wait++
	m.all.stop = stop
	n, known, o, turn := m.all.wait, m.all.known, m.all.opened, m.all.turn
	return m.jobs.run(func() tea.Msg {
		u, err := m.all.from.Next(ctx)
		if err != nil {
			return nil
		}
		out := allMsg{n: n, AllUpdate: u}
		if u.Files != nil && u.Files != known {
			out.list = newListed(u.Files, o, turn)
		}
		return out
	})
}

// onAll takes in what was listed, also when the tab was left meanwhile: it is
// not told a second time.
func (m *model) onAll(msg allMsg) {
	if msg.n < m.all.took {
		return
	}
	m.all.took = msg.n
	if msg.n == m.all.wait && m.all.stop != nil {
		m.all.stop()
		m.all.stop = nil
	}
	if msg.list == nil && m.all.pending != nil { // the files are those that are pending
		msg.list = m.all.pending.list
	}
	m.all.pending = &msg
}

// bringInAll shows what was listed, and reads the file on the screen again when
// it may be another. Update calls it after every message.
func (m *model) bringInAll() tea.Cmd {
	if m.tab != filesTab || m.writing() {
		return nil
	}
	var cmds []tea.Cmd
	if u := m.all.pending; u != nil {
		m.all.pending = nil
		cmds = append(cmds, m.takeAll(*u), m.listAll())
	}
	cmds = append(cmds, m.turnFolder())
	if m.all.relisted != nil {
		cmds = append(cmds, m.takeRelisted())
	}
	if m.all.due && m.all.reading != m.asked {
		cmds = append(cmds, m.readWhole())
	}
	return tea.Batch(cmds...)
}

func (m *model) takeAll(u allMsg) tea.Cmd {
	was := m.all.err
	m.all.err = u.Err
	asked := m.all.asked
	m.all.asked = false
	at := m.all.sought
	m.all.sought = sought{}
	if u.Err != nil {
		m.log.Debug("the files are not listed", logging.KeyError, u.Err)
		m.showNote()
		if m.all.known != nil && (was == nil || asked || at.path != "") {
			return m.say(text.Concat(text.Const("refresh failed: "), text.Clean(u.Err.Error()).Line()))
		}
		return nil
	}
	m.all.due, m.looking.due = true, true
	if m.all.known == nil {
		at, m.landing = sought{spot: m.landing}, spot{}
	} else if l, _ := m.list.Shown(); l.Path != at.from {
		at = sought{}
	}
	var cmds []tea.Cmd
	if asked {
		cmds = append(cmds, m.say(text.Const("read the files again")))
	}
	if u.list != nil {
		m.all.known = u.Files
	}
	switch {
	case len(m.all.opened) > 0 || u.list != nil && u.list.turn != m.all.turn:
		// The list was begun with the folders as they were before, and to show it
		// could take the file on the screen away.
		m.all.sought = at
		m.all.sought.listed = true
		cmds = append(cmds, m.relist(true))
	case u.list != nil:
		m.list.Set(u.list.list, u.Files.Left)
		m.forgetGone()
		fallthrough
	default:
		cmds = append(cmds, m.landSought(at.spot))
	}
	m.showNote()
	return tea.Batch(append(cmds, m.follow())...)
}

// turnFolder opens or closes an ignored folder when the list was asked to.
func (m *model) turnFolder() tea.Cmd {
	f, ok := m.list.Asked()
	switch {
	case !ok || m.tab != filesTab:
		return nil
	case !f.Open:
		m.all.opened = m.all.opened.without(f.Path)
		m.all.turn++
		return m.relist(false)
	}
	return m.call(func(ctx context.Context) tea.Msg {
		in, err := m.all.from.InFolder(ctx, f.Path)
		return openedMsg{f.Path, in, err}
	})
}

func (m *model) onOpened(msg openedMsg) tea.Cmd {
	if msg.err != nil {
		return m.cannotOpen(msg.path, msg.err)
	}
	m.all.opened = m.all.opened.with(msg.path, inside(msg.path, msg.in, m.commented()))
	m.all.turn++
	var said tea.Cmd
	switch {
	case msg.in.More:
		said = m.say(text.Concat(text.Const("only "), draw.Grouped(len(msg.in.Paths)), text.Const(" of what is in "), text.Name(msg.path), text.Const(" are listed")))
	case len(msg.in.Paths) == 0:
		said = m.say(text.Concat(text.Name(msg.path), text.Const(" is empty")))
	}
	return tea.Batch(said, m.relist(false))
}

// commented are the files that have comments.
func (m *model) commented() []string {
	return slices.Collect(maps.Keys(m.set.Count(comment.View{Scope: comment.Files})))
}

// inClosed reports whether a file is in an ignored folder of the Files tab that
// is not open.
func (m *model) inClosed(path string) bool {
	_, ok := m.list.Closed(path)
	return ok && m.tab == filesTab
}

// openTo opens the folders on the way to the file of a comment. landed goes on
// from there.
func (m *model) openTo(t target) tea.Cmd {
	folder, _ := m.list.Closed(t.path)
	m.over, m.inList = nil, false
	m.target, m.heading, m.all.opening = t, true, true
	needed := append(m.commented(), t.path)
	return m.call(func(ctx context.Context) tea.Msg {
		out := opened{}
		for {
			in, err := m.all.from.InFolder(ctx, folder)
			if err != nil {
				return openedToMsg{folder, nil, err}
			}
			out[folder] = inside(folder, in, needed)
			i := strings.IndexByte(t.path[len(folder):], '/')
			if i < 0 {
				return openedToMsg{folder, out, nil}
			}
			folder = t.path[:len(folder)+i+1]
		}
	})
}

func (m *model) onOpenedTo(msg openedToMsg) tea.Cmd {
	if msg.err != nil {
		if m.all.opening {
			m.all.opening, m.heading, m.target = false, false, target{}
		}
		return m.cannotOpen(msg.path, msg.err)
	}
	for path, in := range msg.in {
		m.all.opened = m.all.opened.with(path, in)
	}
	m.all.turn++
	return m.relist(false)
}

func (m *model) cannotOpen(path string, err error) tea.Cmd {
	return m.say(text.Concat(text.Const("cannot open "), text.Name(path), text.Const(": "), text.Clean(err.Error()).Line()))
}

// relist makes the list anew with the folders that are open now. What git
// ignores is not watched, so read has what is in them be read again.
func (m *model) relist(read bool) tea.Cmd {
	files, o, turn, needed := m.all.known, m.all.opened, m.all.turn, m.commented()
	return m.call(func(ctx context.Context) tea.Msg {
		if read {
			for path := range o {
				if in, err := m.all.from.InFolder(ctx, path); err != nil {
					o = o.without(path)
				} else if now := inside(path, in, needed); !slices.Equal(now, o[path]) {
					o = o.with(path, now)
				}
			}
		}
		return relistedMsg{newListed(files, o, turn)}
	})
}

// takeRelisted shows a list with other folders open, unless a later one is on
// its way.
func (m *model) takeRelisted() tea.Cmd {
	l := m.all.relisted
	m.all.relisted = nil
	if l.turn != m.all.turn || l.files != m.all.known {
		return nil
	}
	was, _ := m.list.Shown() // the list goes elsewhere by itself when that is gone
	m.all.opened, m.all.opening = l.opened, false
	m.list.Set(l.list, l.files.Left)
	m.forgetGone()
	at := m.all.sought
	if !at.listed {
		return m.follow()
	}
	m.all.sought = sought{}
	if at.from != "" && was.Path != at.from {
		at = sought{}
	}
	return tea.Batch(m.landSought(at.spot), m.follow())
}

// landSought goes to a file that the list may have now, and else tells why it
// has not.
func (m *model) landSought(at spot) tea.Cmd {
	switch {
	case at.path == "":
	case m.list.ShowFile(at.path):
		m.landing = at
	case m.all.known.Left > 0:
		return m.say(text.Concat(text.Name(at.path), text.Const(" is not among the "), draw.Grouped(len(m.all.known.Paths)),
			text.Const(" files listed: Files stays where it was")))
	default:
		return m.say(text.Concat(text.Name(at.path), text.Const(" is not there any more: Files stays where it was")))
	}
	return nil
}

// readWhole reads the file that is chosen, and follows its comments to the
// lines it has now, so that both change in one step.
func (m *model) readWhole() tea.Cmd {
	m.forget()
	m.all.due = false
	path := m.chosen.Path
	if path == "" {
		return nil
	}
	m.all.reading = m.asked
	ctx, n := m.request()
	out := wholeMsg{request: n, revision: m.revision}
	renders := m.rendered && changes.IsMarkdown(path)
	items := slices.DeleteFunc(m.set.List(nil), func(i comment.Item) bool { return i.Place.Path != path || !i.Code.Now() })
	return m.jobs.run(func() tea.Msg {
		out.entry, out.err = m.all.from.Read(ctx, path)
		if ctx.Err() != nil { // another file was asked for
			return nil
		}
		if out.err != nil || out.entry.Gone || out.entry.Kind != git.Regular {
			out.entry.Path = path
			return out
		}
		var err error
		if out.text, err = m.files.Text(ctx, out.entry.File); err != nil {
			return nil
		}
		if renders && why(out.entry.File) == hasLines {
			if out.md, err = m.files.Markdown(ctx, out.entry.File, out.text); err != nil {
				return nil
			}
		}
		out.followed = items
		if out.places, err = comment.Follow(ctx, items, comment.Now{View: comment.View{Scope: comment.Files},
			Files: []comment.File{commented(out.entry.File)}}); err != nil {
			return nil
		}
		return out
	})
}

func (m *model) onWhole(msg wholeMsg) tea.Cmd {
	if msg.request != m.asked || m.tab != filesTab {
		return nil
	}
	m.all.reading = 0
	// It can be that it is to be rendered since it was asked for.
	if m.writing() || msg.revision != m.revision || msg.text != nil && !m.enough(msg.entry.File, msg.prepared) {
		// bringInAll reads it once more
		m.all.due = true
		return nil
	}
	again := m.shown.Path == msg.entry.Path
	same := msg.text != nil && msg.text == m.lines && msg.entry.File == m.shown
	var cmds []tea.Cmd
	m.all.followed = ""
	if msg.text != nil {
		m.all.followed = msg.entry.Path
		moved := m.set.Move(msg.places)
		m.strayed = m.strayed || len(moved.Files) > 0
		for _, i := range msg.followed {
			delete(m.lost, i.ID)
		}
		if again && len(moved.Files) > 0 {
			cmds = append(cmds, m.say(movedWords(moved.Files)))
		}
	}
	m.chosen = msg.entry.File
	if msg.text == nil { // nobody told of the comments that were on it
		m.looking.due = true
	}
	switch {
	case same: // nothing on the screen is to be disturbed
		m.showComments()
		m.goLand()
	case msg.text == nil:
		at := m.leave(m.chosen)
		m.unrender()
		m.shown, m.lines = m.chosen, &changes.Text{}
		c := diffpane.Content{Name: text.Name(m.chosen.Path), Note: entryNote(msg.entry, msg.err)}
		m.page = m.set.Page(m.seen(), commented(m.shown), nil)
		m.diff.Show(c, at)
		m.goLand()
		cmds = append(cmds, m.arrive())
	default:
		_, colors := m.files.Ready(m.chosen)
		cmds = append(cmds, m.show(m.chosen, msg.prepared, colors))
	}
	m.keepPlaces()
	m.countComments()
	return tea.Batch(append(cmds, m.tellBack())...)
}

// keepPlaces drops the places of the files one was in the longest ago.
func (m *model) keepPlaces() {
	a := &m.all
	a.recent = append(slices.DeleteFunc(a.recent, func(p string) bool { return p == m.shown.Path }), m.shown.Path)
	if n := len(a.recent) - maxPlaces; n > 0 {
		for _, p := range a.recent[:n] {
			delete(m.places, p)
		}
		a.recent = slices.Delete(a.recent, 0, n)
	}
}

func (m *model) forgetGone() {
	maps.DeleteFunc(m.places, func(p string, _ diffpane.Place) bool { return !m.has(p) })
	m.all.recent = slices.DeleteFunc(m.all.recent, func(p string) bool { return !m.has(p) })
}

// slowly says that the file that was asked for takes its time, once it does.
func (m *model) slowly() tea.Cmd {
	n := m.asked
	return tea.Tick(patience, func(time.Time) tea.Msg { return slowMsg{n} })
}

// whole is a file as it is, for the pane, or why it has no lines.
func whole(f changes.File, t *changes.Text, colors *changes.Colors) diffpane.Content {
	c := diffpane.Content{Name: text.Name(f.Path), Whole: true}
	switch why(f) {
	case hasLines:
		c.Diff, c.Colors = &t.Diff, colors.Row
		if n := len(t.Rows); n > 0 {
			c.Hunks = []diff.Hunk{{End: n}}
		}
	case binary:
		c.Note = diffpane.Binary(-1, size(f.New))
	default:
		c.Note = diffpane.TooLarge(f.New.Size, f.New.Lines, git.MaxFileBytes, git.MaxFileLines)
	}
	return c
}

// entryNote is why what is at a path has no lines.
func entryNote(e changes.Entry, err error) diffpane.Note {
	switch {
	case err != nil:
		return diffpane.Failed(text.Clean(err.Error()).Line())
	case e.Gone:
		return diffpane.Note{Head: text.Const("The file is not there any more")}
	case e.Kind == git.Link:
		return diffpane.Note{Head: text.Const("Symbolic link"), Why: []text.Line{text.Concat(text.Const("→ "), text.Name(e.To))}}
	case e.Kind == git.Repository:
		return diffpane.Note{Head: text.Const("A repository of its own"), Why: []text.Line{text.Const("Its files are not listed here.")}}
	case e.Kind == git.Folder:
		return diffpane.Note{Head: text.Const("A folder")}
	}
	return diffpane.Note{Head: text.Const("Not a regular file"), Why: []text.Line{text.Const("It is a pipe, a socket or a device, and is not read.")}}
}
