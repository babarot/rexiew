package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// Searcher searches the files of the working tree as they are now. Both methods
// can block.
type Searcher interface {
	// Search gives the lines with words in them to found, some at a time, and
	// ends with the most lines asked for or once patience is over.
	Search(ctx context.Context, words string, most int, patience time.Duration, found func([]git.Hit)) (git.Ended, error)
	Listing(ctx context.Context, most int) (git.Listing, error)
}

const (
	// searchMost and searchTime end a search of the code. Whoever gets more than
	// that is to write more of the words.
	searchMost = 200
	searchTime = 2 * time.Second
	// searchPause is how long the words have to stay the same before the code
	// is searched for them, so that not every letter starts a program.
	searchPause = 60 * time.Millisecond

	namesMost = 50 // that are listed
)

// searching is the popup of the search and what it was closed with.
type searching struct {
	searcher Searcher
	search   *searchPopup // the one that is open, or was a moment ago
	last     searched
}

// searched is how the popup was left, to begin with the next time.
type searched struct {
	code  bool
	words string
	at    int
}

// searchPopup looks for files by name, and for words in the code of all of
// them. What it finds is above, and the file of the row that is chosen below.
type searchPopup struct {
	m *model
	entry
	code bool // the rows are lines of code, else files

	names     []string
	left      int // how many more files there are
	known     bool
	namesErr  error
	files     []namedFile
	allFiles  int // how many match, listed or not
	filesLate bool

	hits     []git.Hit
	ended    git.Ended
	codeLate bool // nothing has come yet for the words as they are now
	codeEnds bool // and all has
	codeErr  error

	asks int // the number of the last search
	drop context.CancelFunc

	at, top int
	free    bool // the wheel moved the rows
	// want is the row to choose once it is there, and going that enter was
	// pressed before there was any.
	want  int
	going bool

	tapped, taps int // as in pickList

	width, room, below int
	preview            *preview
}

type (
	allNamesMsg struct {
		p     *searchPopup
		files git.Listing
		err   error
	}
	filesMsg struct {
		p     *searchPopup
		n     int
		files []namedFile
		all   int
	}
	foundMsg struct {
		p     *searchPopup
		n     int
		from  <-chan foundPart
		drop  context.Context
		found foundPart
	}
	searchTapOverMsg struct {
		p    *searchPopup
		taps int
	}
	// modePlace switches between the files and the code.
	modePlace struct{ code bool }
	// previewPlace is the part with the file.
	previewPlace struct{}
)

// foundPart is some of what a search of the code found, and at its end how it
// went.
type foundPart struct {
	hits []git.Hit
	ends bool
	how  git.Ended
	err  error
}

func (m *model) openSearch() tea.Cmd {
	m.endSearch() // one that was closed by a key just before
	p := &searchPopup{m: m, entry: newEntry(maxWords, m.last.words, m.pen), code: m.last.code, want: m.last.at, tapped: -1}
	p.preview = newPreview(m)
	m.over, m.search = p, p
	list := m.call(func(ctx context.Context) tea.Msg {
		files, err := m.searcher.Listing(ctx, changes.MaxListed)
		return allNamesMsg{p, files, err}
	})
	return tea.Batch(list, p.look())
}

// endSearch ends what the popup started once it is closed, whichever way that
// was.
func (m *model) endSearch() {
	p := m.search
	if p == nil || m.over == popup(p) {
		return
	}
	m.search = nil
	m.last = searched{p.code, p.text(), p.at}
	p.drop()
	p.preview.end()
}

// look searches for the words as they are now, and drops the search before. What
// that one found stays in sight until something comes.
func (p *searchPopup) look() tea.Cmd {
	p.asks++
	if p.drop != nil {
		p.drop()
	}
	ctx, drop := context.WithCancel(p.m.jobs.ctx)
	p.drop = drop
	p.going = false
	return tea.Batch(p.lookInNames(ctx), p.lookInCode(ctx))
}

func (p *searchPopup) lookInNames(ctx context.Context) tea.Cmd {
	p.filesLate = true
	n, words, names := p.asks, p.text(), p.names
	// Neither the map nor the list is changed any more once it is there.
	first, has := p.m.changedPaths(), p.m.byPath
	return p.m.call(func(context.Context) tea.Msg {
		files, all := matchNames(ctx, words, first, func(path string) bool { _, ok := has[path]; return ok }, names)
		if ctx.Err() != nil {
			return nil
		}
		return filesMsg{p, n, files, all}
	})
}

func (p *searchPopup) lookInCode(ctx context.Context) tea.Cmd {
	n, words := p.asks, p.text()
	p.codeLate, p.codeEnds = true, false
	if strings.TrimSpace(words) == "" {
		p.hits, p.ended, p.codeErr, p.codeLate, p.codeEnds = nil, git.SearchedAll, nil, false, true
		return nil
	}
	// It has room for everything there can be, so the search never waits for
	// the screen.
	parts := make(chan foundPart, searchMost+1)
	run := p.m.call(func(context.Context) tea.Msg {
		pause := time.NewTimer(searchPause)
		defer pause.Stop()
		select {
		case <-pause.C:
		case <-ctx.Done():
			return nil
		}
		how, err := p.m.searcher.Search(ctx, words, searchMost, searchTime, func(hits []git.Hit) { parts <- foundPart{hits: hits} })
		parts <- foundPart{ends: true, how: how, err: err}
		return nil
	})
	return tea.Batch(run, p.m.nextFound(foundMsg{p: p, n: n, from: parts, drop: ctx}))
}

// nextFound waits for more of what a search finds, and takes all there is.
func (m *model) nextFound(of foundMsg) tea.Cmd {
	return m.call(func(context.Context) tea.Msg {
		select {
		case of.found = <-of.from:
		case <-of.drop.Done():
			return nil
		}
		for !of.found.ends {
			select {
			case next := <-of.from:
				next.hits = append(of.found.hits, next.hits...)
				of.found = next
			default:
				return of
			}
		}
		return of
	})
}

func (m *model) onAllNames(msg allNamesMsg) tea.Cmd {
	p := msg.p
	if m.over != popup(p) {
		return nil
	}
	p.known, p.names, p.left, p.namesErr = true, msg.files.Paths, msg.files.Left, msg.err
	if msg.err != nil {
		m.log.Warn("cannot list the files", logging.KeyError, msg.err)
	}
	return p.lookInNames(p.current())
}

// current is the context of the search that is going on.
func (p *searchPopup) current() context.Context {
	ctx, drop := context.WithCancel(p.m.jobs.ctx)
	before := p.drop
	p.drop = func() { drop(); before() }
	return ctx
}

func (m *model) onFiles(msg filesMsg) tea.Cmd {
	p := msg.p
	if m.over != popup(p) || msg.n != p.asks {
		return nil
	}
	p.files, p.allFiles = msg.files, msg.all
	p.filesLate = !p.known
	if p.code {
		return nil
	}
	return p.arrived(true, p.known)
}

func (m *model) onFound(msg foundMsg) tea.Cmd {
	p := msg.p
	if m.over != popup(p) || msg.n != p.asks {
		return nil
	}
	first := p.codeLate
	if first {
		p.hits, p.ended, p.codeErr = nil, git.SearchedAll, nil
	}
	p.codeLate = false
	p.hits = append(p.hits, msg.found.hits...)
	var next tea.Cmd
	if msg.found.ends {
		p.codeEnds, p.ended, p.codeErr = true, msg.found.how, msg.found.err
		if p.codeErr != nil {
			// The error of git can have the words in it.
			m.log.Warn("the search of the code failed")
		}
	} else {
		next = m.nextFound(msg)
	}
	if !p.code {
		return next
	}
	return tea.Batch(next, p.arrived(first, p.codeEnds))
}

// arrived chooses a row now that there are others: the first one, unless there
// is one to go back to. all tells that no more will come.
func (p *searchPopup) arrived(anew, all bool) tea.Cmd {
	if anew && p.want < 0 {
		p.at, p.free = 0, false
	}
	if p.want >= 0 && (p.want < p.len() || all) {
		p.at, p.want = min(p.want, max(p.len()-1, 0)), -1
	}
	p.at = max(min(p.at, p.len()-1), 0)
	if p.going && p.want < 0 && (all || p.code) {
		p.going = false
		return p.open()
	}
	return p.see()
}

// changedPaths are the files that changed, in the order of their list.
func (m *model) changedPaths() (paths []string) {
	m.onChanges(func() { paths = m.list.Paths() })
	return paths
}

// late reports that what is in sight is not of the words as they are now.
func (p *searchPopup) late() bool {
	if p.code {
		return p.codeLate
	}
	return p.filesLate
}

func (p *searchPopup) len() int {
	if p.code {
		return len(p.hits)
	}
	return len(p.files)
}

// chosen is the place of the row that is chosen.
func (p *searchPopup) chosen() (spot, bool) {
	switch {
	case p.at >= p.len():
		return spot{}, false
	case p.code:
		return spot{p.hits[p.at].Path, p.hits[p.at].Line}, true
	}
	return spot{p.files[p.at].path, p.files[p.at].line}, true
}

// open goes to the place that is chosen. When enter was faster than the search,
// it is done with the first that is found.
func (p *searchPopup) open() tea.Cmd {
	if p.late() || p.want >= 0 {
		p.going = true
		return nil
	}
	g, ok := p.chosen()
	if !ok {
		return nil
	}
	if p.code {
		p.m.words = p.text()
	}
	return p.m.goPlace(g)
}

// see shows the file of the row that is chosen.
func (p *searchPopup) see() tea.Cmd {
	g, ok := p.chosen()
	if !ok {
		p.preview.clear()
		return nil
	}
	words := ""
	if p.code {
		words = p.text()
	}
	return p.preview.show(g, words)
}

func (p *searchPopup) switchTo(code bool) tea.Cmd {
	if p.code == code {
		return nil
	}
	p.code, p.at, p.top, p.free, p.want, p.going, p.tapped = code, 0, 0, false, -1, false, -1
	return p.see()
}

func (p *searchPopup) keys() keymap.Place { return keymap.InFilter }

func (p *searchPopup) hints() []hint {
	h := func(a keymap.Action, what text.Line) hint { return p.m.hint(a, p.keys(), what) }
	var out []hint
	if p.len() > 0 {
		out = append(out, h(keymap.Enter, text.Const("open")))
	}
	other := text.Const("code")
	if p.code {
		other = text.Const("files")
	}
	out = append(out, hint{key: text.Const("tab"), what: other, target: modePlace{!p.code}})
	if !p.m.narrow() {
		out = append(out, hint{key: text.Const("↑↓"), what: text.Const("move")},
			hint{key: text.Const("pgup/pgdn"), what: text.Const("scroll the file")})
	}
	return append(out, h(keymap.Escape, text.Const("close")))
}

func (p *searchPopup) do(a keymap.Action) tea.Cmd {
	p.tapped = -1
	switch a {
	case keymap.Escape:
		p.m.over = nil
	case keymap.Enter:
		return p.open()
	case keymap.Down:
		return p.move(1)
	case keymap.Up:
		return p.move(-1)
	case keymap.PageDown:
		p.preview.pane.Scroll(max(p.below-1, 1))
	case keymap.PageUp:
		p.preview.pane.Scroll(-max(p.below-1, 1))
	}
	return nil
}

func (p *searchPopup) move(n int) tea.Cmd { return p.choose(p.at + n) }

func (p *searchPopup) choose(at int) tea.Cmd {
	p.want, p.going, p.free, p.selected = -1, false, false, false
	p.at = max(min(at, p.len()-1), 0)
	return p.see()
}

// insert and key are what is typed.
func (p *searchPopup) insert(s string) tea.Cmd { return p.typed(p.entry.insert(s)) }

func (p *searchPopup) key(name string) tea.Cmd {
	switch name {
	case "tab", "shift+tab":
		return p.switchTo(!p.code)
	case "ctrl+n":
		return p.move(1)
	case "ctrl+p":
		return p.move(-1)
	}
	return p.typed(p.entry.key(name))
}

func (p *searchPopup) typed(anew bool) tea.Cmd {
	if !anew {
		return nil
	}
	p.want, p.tapped = -1, -1
	return p.look()
}

func (p *searchPopup) press(h draw.Hit) (tea.Cmd, bool) {
	tapped := p.tapped
	p.tapped = -1
	switch t := h.Target.(type) {
	case filterTarget:
		p.entry.press(h.X)
	case modePlace:
		return p.switchTo(t.code), false
	case pickTarget:
		if t.n >= p.len() {
			break
		}
		if tapped == t.n {
			return p.open(), false
		}
		cmd := p.choose(t.n)
		p.tapped = t.n
		p.taps++
		n := p.taps
		return tea.Batch(cmd, tea.Tick(askTime, func(time.Time) tea.Msg { return searchTapOverMsg{p, n} })), false
	}
	return nil, false
}

func (m *model) onSearchTapOver(msg searchTapOverMsg) {
	if msg.p.taps == msg.taps {
		msg.p.tapped = -1
	}
}

// wheel scrolls the file when the mouse is over it, and else goes through what
// was found, as the file below is what one looks at.
func (p *searchPopup) wheel(h draw.Hit, n int) tea.Cmd {
	if t, ok := h.Target.(popupPlace); ok && t.target == (previewPlace{}) {
		p.preview.pane.Scroll(n)
		return nil
	}
	return p.move(n / wheelRows)
}

func (p *searchPopup) scroll(n int) { p.preview.pane.Scroll(n) }
