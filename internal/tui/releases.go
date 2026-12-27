package tui

import (
	"context"
	"image/color"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/release"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keyhelp"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/whatsnew"
)

// Releases tells of the releases of rexiew, as release.Client does. Every method
// can block. What comes with an error can be used, and the error is for the log.
type Releases interface {
	Started(ctx context.Context, settings []string) (release.Updated, error)
	Status(check bool) (release.Status, error)
	Look(ctx context.Context, check bool) (release.Status, error)
	Claim(ctx context.Context, v release.Version) (bool, error)
	Notes(ctx context.Context) (release.Notes, error)
}

// newsTime is how long a message about a release is there. It comes only once,
// so it stays longer than the others.
const newsTime = 2 * messageTime

// news is what is known of the releases of rexiew.
type news struct {
	from Releases
	how  text.Line // how to update

	status release.Status
	reads  int // the number of the last read of status
	// started tells that it is kept which version runs. Nobody looks before.
	started bool
	// updated is what this start was the first to know of an update.
	updated release.Updated

	// notes are the release notes, nil until they were read once. reading tells
	// that a read goes on, and failed why the last one gave nothing newer.
	notes   *whatsnew.Ready
	reading bool
	failed  error

	// What was told is not told again: the update, the version one gets by
	// opening the pane again, and the one that is out. Of all panes one tells the
	// last, so that has to be asked first: asked is the version it was asked of,
	// and mine the one that this pane is to tell and has not yet.
	toldUpdate  bool
	toldRestart release.Version
	asked, mine release.Version
}

type (
	startedMsg       struct{ updated release.Updated }
	lookHourMsg      struct{} // it is time to look for a release again
	lookedReleaseMsg struct{}
	releasesMsg      struct {
		n      int
		status release.Status
	}
	claimedMsg struct{ version release.Version }
	notesMsg   struct {
		notes *whatsnew.Ready
		err   error
	}
)

// startReleases keeps that this version runs, before anything else is asked of
// the releases.
func (m *model) startReleases() tea.Cmd {
	return m.call(func(ctx context.Context) tea.Msg {
		u, err := m.news.from.Started(ctx, settingNames())
		m.releaseTrouble(ctx, "cannot keep which version runs", err)
		return startedMsg{u}
	})
}

// settingNames are the names of all settings but the keys.
func settingNames() []string {
	var out []string
	for _, s := range config.All() {
		out = append(out, s.Name)
	}
	return out
}

func (m *model) onStarted(msg startedMsg) tea.Cmd {
	m.news.started, m.news.updated = true, msg.updated
	m.showNews()
	return tea.Batch(m.checkReleases(), m.nextLook())
}

// checkReleases goes by release.check as it is now: at the start, and whenever
// the setting changes while rexiew runs.
func (m *model) checkReleases() tea.Cmd {
	return tea.Batch(m.readReleases(), m.lookForRelease())
}

// nextLook waits for the time to look again. It ends with the program.
func (m *model) nextLook() tea.Cmd {
	return m.call(func(ctx context.Context) tea.Msg {
		t := time.NewTimer(release.Every)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
		}
		return lookHourMsg{}
	})
}

// lookForRelease looks for a newer release, when it is time to. What is known
// after it is read with readReleases, which alone changes the status.
func (m *model) lookForRelease() tea.Cmd {
	check := m.settings.Release.Check
	return m.call(func(ctx context.Context) tea.Msg {
		_, err := m.news.from.Look(ctx, check)
		m.releaseTrouble(ctx, "cannot look for a newer release", err)
		return lookedReleaseMsg{}
	})
}

// readReleases reads what is known without looking.
func (m *model) readReleases() tea.Cmd {
	m.news.reads++
	n, check := m.news.reads, m.settings.Release.Check
	return m.call(func(ctx context.Context) tea.Msg {
		s, err := m.news.from.Status(check)
		m.releaseTrouble(ctx, "cannot read what is known of the releases", err)
		return releasesMsg{n, s}
	})
}

func (m *model) onReleases(msg releasesMsg) {
	if msg.n != m.news.reads { // a later read is on its way
		return
	}
	m.news.status = msg.status
	m.showNews()
}

// releaseTrouble logs an error. None is worth a word on the screen.
func (m *model) releaseTrouble(ctx context.Context, what string, err error) {
	if err != nil && ctx.Err() == nil {
		m.log.Warn(what, logging.KeyError, err)
	}
}

// free reports that the row of keys has only the marks and the hints of the
// panes. Nothing about a release takes the place of anything else, such as of
// what a second press will do.
func (m *model) free() bool {
	return m.over == nil && m.bar == nil && m.asking == question{} && !m.diff.AsksDelete() && !m.writing() && !m.opening
}

// tellNews tells of a release when there is room, each thing once: first that
// rexiew was updated, then that opening the pane again is enough to use a newer
// version, then that one is out. A setting that is not saved is told of in the
// same row, and comes first.
func (m *model) tellNews() tea.Cmd {
	n := &m.news
	free := m.free() && !m.out.busy() && !m.out.copying && !m.out.leaving && len(m.settings.unsaved()) == 0
	if m.message.news && !free {
		m.hush()
	}
	if !free || m.message.shown() {
		return nil
	}
	var t text.Line
	newer := n.status.Newer
	switch {
	case !n.updated.IsZero() && !n.toldUpdate:
		n.toldUpdate = true
		t = text.Concat(text.Const("updated to "), n.updated.To.Line())
		if k := len(n.updated.Settings); k > 0 {
			t = text.Concat(t, text.Const(" · "), plural(k, text.Const(" new setting"), text.Const(" new settings")))
		}
		t = m.withNotes(t)
	case newer.IsZero():
		return nil
	case n.status.Installed:
		if n.toldRestart == newer {
			return nil
		}
		n.toldRestart = newer
		t = text.Concat(text.Const("rexiew "), newer.Line(), text.Const(" is installed · "), whatsnew.Restart())
	case n.asked != newer:
		n.asked = newer
		return m.claim(newer)
	case n.mine == newer:
		n.mine = release.Version{}
		t = m.withNotes(text.Concat(text.Const("rexiew "), newer.Line(), text.Const(" is out")))
	default:
		return nil
	}
	cmd := m.sayFor(t, newsTime)
	m.message.news = true
	return cmd
}

// claim asks whether this pane is the one to tell that v is out.
func (m *model) claim(v release.Version) tea.Cmd {
	return m.call(func(ctx context.Context) tea.Msg {
		mine, err := m.news.from.Claim(ctx, v)
		m.releaseTrouble(ctx, "cannot keep which release was told of", err)
		if !mine {
			return nil
		}
		return claimedMsg{v}
	})
}

// notesKeys are the keys that go to the release notes from here, empty when there
// are none.
func (m *model) notesKeys() text.Line {
	list := m.settings.Keys.Hint(keymap.KeyList, keymap.InDiff)
	notes := m.settings.Keys.Hint(keymap.WhatsNew, keymap.InKeyList)
	if list == "" || notes == "" {
		return text.Line{}
	}
	return text.Clean(list + " " + notes).Line()
}

// withNotes is a message with the way to the release notes after it.
func (m *model) withNotes(t text.Line) text.Line {
	if keys := m.notesKeys(); keys != (text.Line{}) {
		return text.Concat(t, text.Const(" · "), keys, text.Const(" what's new"))
	}
	return t
}

// newerWords tell of a newer version, and the way to it. Both are empty without one.
func (m *model) newerWords() (is, how text.Line) {
	switch s := m.news.status; {
	case s.Newer.IsZero():
		return text.Line{}, text.Line{}
	case s.Installed:
		return text.Concat(s.Newer.Line(), text.Const(" is installed")), whatsnew.Restart()
	default:
		return text.Concat(s.Newer.Line(), text.Const(" is out")), m.news.how
	}
}

// newsLabels tell of a newer version at the right end of the row of keys.
func (m *model) newsLabels() []draw.Label {
	s, in := m.news.status, m.theme.Plain
	if s.Newer.IsZero() || !m.free() {
		return nil
	}
	label := func(t text.Line, ink color.Color) draw.Label { return m.label(t, ink, false, "") }
	out := []draw.Label{label(text.Const("rexiew "), in.Faint), label(s.Newer.Line(), in.Added)}
	if s.Installed {
		return append(out, label(text.Concat(text.Const(" is installed · "), whatsnew.Restart(), text.Const(" ")), in.Faint))
	}
	out = append(out, label(text.Const(" is available"), in.Faint))
	if keys := m.notesKeys(); keys != (text.Line{}) {
		way := []draw.Label{m.label(keys, in.Text, true, ""), label(text.Const(" what's new"), in.Faint)}
		for i := range way {
			way[i].Target = newsPlace{}
		}
		out = append(append(out, label(text.Const(" · "), in.Faint)), way...)
	}
	return append(out, label(text.Const(" "), nil))
}

// whatsNew is what the release notes are shown from.
func (m *model) whatsNew() whatsnew.News {
	n := m.news
	return whatsnew.News{Notes: n.notes, Err: n.failed, Status: n.status, How: n.how, Updated: n.updated}
}

// showNews has the popup that is open tell what is known now.
func (m *model) showNews() {
	switch over := m.over.(type) {
	case *keysPopup:
		over.help.SetKeys(over.told())
	case *notesPopup:
		over.pane.SetNews(m.whatsNew())
	}
}

// readNotes reads the release notes, unless that goes on already. Those there
// are stay on the screen meanwhile.
func (m *model) readNotes() tea.Cmd {
	if m.news.reading {
		return nil
	}
	m.news.reading, m.news.failed = true, nil
	return m.call(func(ctx context.Context) tea.Msg {
		n, err := m.news.from.Notes(ctx)
		m.releaseTrouble(ctx, "cannot read the release notes", err)
		if len(n.Releases) == 0 {
			return notesMsg{nil, err}
		}
		ready, rerr := whatsnew.Read(ctx, n)
		if rerr != nil {
			err = rerr
		}
		return notesMsg{ready, err}
	})
}

func (m *model) onNotes(msg notesMsg) {
	m.news.reading, m.news.failed = false, msg.err
	if msg.notes != nil {
		m.news.notes = msg.notes
	}
	m.showNews()
}

// notesPopup is the release notes, in the place of the list of keys they were
// opened from.
type notesPopup struct {
	m    *model
	list *keysPopup
	pane *whatsnew.Pane
}

func (p *keysPopup) openNotes() tea.Cmd {
	cmd := p.m.readNotes()
	p.m.openPopup(&notesPopup{p.m, p, whatsnew.New(p.m.theme, p.m.pen, p.m.whatsNew())})
	return cmd
}

// openWhatsNew opens them without the list being open, as its two keys do.
func (m *model) openWhatsNew() tea.Cmd {
	cmd := m.openKeys()
	if p, ok := m.over.(*keysPopup); ok {
		cmd = tea.Batch(cmd, p.openNotes())
	}
	return cmd
}

// back shows the list of keys again, where one was in it.
func (p *notesPopup) back() {
	p.list.refresh()
	p.m.openPopup(p.list)
}

func (p *notesPopup) keys() keymap.Place { return p.list.keys() }

func (p *notesPopup) hints() []hint {
	out := []hint{p.m.hint(keymap.Escape, p.keys(), text.Const("back"))}
	if k := p.m.moveKeys(keymap.Up, keymap.Down, p.keys()); k != "" && !p.m.narrow() {
		out = append([]hint{{key: text.Clean(k).Line(), what: text.Const("scroll")}}, out...)
	}
	return out
}

func (p *notesPopup) do(a keymap.Action) tea.Cmd {
	switch a {
	case keymap.Escape:
		p.back()
	case keymap.Quit, keymap.KeyList:
		p.m.closePopup()
	case keymap.Down:
		p.pane.Scroll(1)
	case keymap.Up:
		p.pane.Scroll(-1)
	case keymap.PageDown, keymap.ScrollPage:
		p.pane.Scroll(keyhelp.PageRows)
	case keymap.PageUp:
		p.pane.Scroll(-keyhelp.PageRows)
	case keymap.HalfDown:
		p.pane.Scroll(keyhelp.PageRows / 2)
	case keymap.HalfUp:
		p.pane.Scroll(-keyhelp.PageRows / 2)
	}
	return nil
}

func (p *notesPopup) press(h draw.Hit) (tea.Cmd, bool) {
	asked := p.m.asking
	p.m.unask()
	link, scrolled := p.pane.Press(h)
	return p.m.pressLink(link, asked), scrolled
}

func (p *notesPopup) wheel(any) wheeled { return scrolling(p.pane.Scroll) }

func (p *notesPopup) widest() int { return p.list.widest() }

func (p *notesPopup) need(w int) int { return p.list.need(w) }

func (p *notesPopup) place(rows int) (area, bool) { return p.list.place(rows) }

func (p *notesPopup) arrange(w, h int) { p.pane.SetSize(w, h) }

func (p *notesPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	v := p.pane.View()
	return p.pane.Title(), v.Lines, v.Places
}
