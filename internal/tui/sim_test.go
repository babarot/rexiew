package tui

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/lastturn"
	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/turn"
)

// more is for looking longer: go test -run Simulation -more 5.
var more = flag.Uint64("more", 1, "run the simulations with so many times the seeds")

// stackedFrom has the files one below another in the seeds from that one on.
func stackedFrom(seed, seeds uint64) func(*Options) {
	return func(o *Options) {
		if seed >= seeds {
			stacks(o)
		}
	}
}

// TestSimulation mixes keys, the mouse, sizes, changes of the files and
// answers that come late, in an order made from the seed. After each step the
// screen has to be as large as the terminal, and once all is quiet it has to
// show the changes as they are.
func TestSimulation(t *testing.T) {
	t.Parallel()
	var quoted, news, noted, saved, rebound, wheels atomic.Int64
	t.Run("seeds", func(t *testing.T) { simulate(t, &quoted, &news, &noted, &saved, &rebound, &wheels) })
	t.Logf("%d comments quote the pull request, %d words of a release, %d times the release notes, the settings were saved %d times, the keys changed %d times, and the wheel chose %d times",
		quoted.Load(), news.Load(), noted.Load(), saved.Load(), rebound.Load(), wheels.Load())
	if wheels.Load() < 60 {
		t.Error("this tests little of the wheel")
	}
	if news.Load() < 60 || noted.Load() < 60 {
		t.Error("this tests little of the releases")
	}
	if saved.Load() < 30 || rebound.Load() < 60 {
		t.Error("this tests little of the settings")
	}
	if n := quoted.Load(); n < 15 {
		t.Errorf("only %d comments quote the pull request: this tests little", n)
	}
}

func simulate(t *testing.T, quoted, news, noted, saved, rebound, wheels *atomic.Int64) {
	for seed := range 90 * *more {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewPCG(seed, 1))
			pick := func(of ...string) string { return of[rnd.IntN(len(of))] }
			in(t, 1+rnd.IntN(200), 1+rnd.IntN(50), func(o *Options) {
				o.Settings.Panes.Frame = pick(config.FrameRounded, config.FrameSquare, config.FrameNone)
				o.Settings.FileList.Position = pick(config.PositionRight, config.PositionLeft, config.PositionTop, config.PositionBottom)
				o.Settings.PRInfo.Position = pick(config.PositionRight, config.PositionLeft, config.PositionTop, config.PositionBottom)
				o.Settings.Diff.View = pick(config.ViewUnified, config.ViewSplit)
				o.Settings.Start.Markdown = pick(config.MarkdownSource, config.MarkdownRendered)
				o.Problems = mistakes(rnd.IntN(3))
				stackedFrom(seed, 60**more)(o)
			}, func(w *world) {
				w.rnd = rand.New(rand.NewPCG(seed, 2))
				s := simulation{world: w, rnd: rnd, paths: simPaths, files: map[string]string{}, other: comment.NewSet(time.Now), deleted: map[string]bool{}, sent: map[string]bool{}, quotes: map[string]bool{}, turned: map[string]map[string]string{}, earlier: map[string]bool{}}
				for _, p := range simPaths {
					w.tree.files[p] = simOld
				}
				w.read.first, w.read.again = s.first, s.again
				w.guard = s.nothingLost
				s.told()
				for range 150 {
					s.step()
				}
				s.quiet()
				quoted.Add(int64(len(s.quotes)))
				news.Add(int64(len(s.words)))
				noted.Add(int64(s.noted))
				saved.Add(int64(s.conf.saves))
				rebound.Add(int64(s.rebound))
				wheels.Add(int64(s.wheels))
			})
		})
	}
}

// TestSendSimulation is TestSimulation with little else than comments, agents
// and sends, so that a send meets all that can happen during one. No comment
// may be lost, and none sent twice.
func TestSendSimulation(t *testing.T) {
	t.Parallel()
	var sent atomic.Int64
	t.Run("seeds", func(t *testing.T) {
		for seed := range 60 * *more {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				in(t, widths[seed%3], 40, stackedFrom(seed, 40**more), func(w *world) {
					w.rnd = rand.New(rand.NewPCG(seed, 4))
					s := simulation{world: w, rnd: rand.New(rand.NewPCG(seed, 3)), paths: simPaths, files: map[string]string{}, other: comment.NewSet(time.Now),
						deleted: map[string]bool{}, sent: map[string]bool{}, quotes: map[string]bool{}, sending: true, turned: map[string]map[string]string{}, earlier: map[string]bool{}}
					for _, p := range simPaths {
						w.tree.files[p] = simOld
						s.files[p] = "new\n" + simOld
					}
					w.read.first, w.read.again = s.first, s.again
					w.guard = s.nothingLost
					s.change()
					w.settle()
					for range 200 {
						s.step()
					}
					s.quiet()
					sent.Add(int64(len(s.sent)))
				})
			})
		}
	})
	// Chance alone moves it by 30 either way, from some 130.
	if n := sent.Load(); n < 50 {
		t.Errorf("only %d comments were sent: this tests little", n)
	}
}

// TestRenderedSimulation is TestSimulation with little else than Markdown files
// that are written to while they are read and commented on, in both views and
// both tabs, with turns that begin meanwhile.
func TestRenderedSimulation(t *testing.T) {
	t.Parallel()
	type look struct {
		tab      tab
		rendered bool
	}
	var all, turns, written atomic.Int64
	t.Run("seeds", func(t *testing.T) {
		for seed := range 30 * *more {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				in(t, widths[seed%3], 30, stackedFrom(seed, 20**more), func(w *world) {
					w.rnd = rand.New(rand.NewPCG(seed, 6))
					s := simulation{world: w, rnd: rand.New(rand.NewPCG(seed, 5)), paths: simNotes, files: map[string]string{}, other: comment.NewSet(time.Now),
						deleted: map[string]bool{}, sent: map[string]bool{}, quotes: map[string]bool{}, reading: true, turned: map[string]map[string]string{}, earlier: map[string]bool{}}
					for _, p := range simNotes {
						w.tree.files[p] = simOld
					}
					w.read.first, w.read.again = s.first, s.again
					w.guard = s.nothingLost
					s.change()
					w.settle()
					looks, inTurn := map[look]bool{}, false
					if seed%2 == 1 { // a turn is not often gone to by chance
						w.turn("begun", false)
						s.turned["begun"] = maps.Clone(s.files)
						s.told()
						for range 2 {
							w.keys("shift+tab")
							w.pass(time.Second)
						}
						s.files["b/c.md"] = "# Of this turn\n\n" + s.blocks()
						s.told()
						s.tell()
						w.pass(time.Second)
						w.keys("m")
						w.pass(time.Second)
						inTurn = w.m.view.Scope == comment.LastTurn && w.m.current(w.m.sheet) && w.m.diff.Rendered()
					}
					for range 300 {
						s.step()
						if w.m.current(w.m.sheet) && len(w.m.boxes(w.m.sheet)) > 0 {
							looks[look{w.m.tab, w.m.diff.Rendered()}] = true
						}
						inTurn = inTurn || w.m.tab == changesTab && w.m.view.Scope == comment.LastTurn && w.m.current(w.m.sheet) && w.m.diff.Rendered()
					}
					s.quiet()
					if len(looks) == 4 {
						all.Add(1)
					}
					if inTurn {
						turns.Add(1)
					}
					written.Add(int64(w.m.set.Len()))
				})
			})
		}
	})
	t.Logf("%d seeds had comments in both views of both tabs, %d had a rendered file of a turn, and %d comments were written", all.Load(), turns.Load(), written.Load())
	if all.Load() < 2 || turns.Load() < 3 || written.Load() < 25 {
		t.Error("this tests little")
	}
}

type simulation struct {
	sending bool            // little else than sends
	reading bool            // little else than Markdown files in both views
	deleted map[string]bool // the comments that the other rexiew deleted
	*world
	rnd   *rand.Rand
	paths []string          // the files of the repository
	files map[string]string // what is not committed now, by path, and empty for one that was deleted
	// turned are the files as they were when each turn began, by its snapshot,
	// and nil for one that git removed.
	turned map[string]map[string]string
	// earlier are those that may have others after them.
	earlier map[string]bool
	turn    lastturn.Update // the last one that was told
	log     []string        // the steps, for when it fails
	state   *changes.State  // the last one read, of the scope there is
	err     error
	down    bool         // the button of the mouse
	other   *comment.Set // of another rexiew
	asked   bool         // a step since all was taken in can have asked to quit
	// sent are the comments that an agent got, by ID and when they were last
	// written.
	sent map[string]bool
	// early are the comments that went away while a send ran, by ID and as they
	// were, since the file was read before the send told what the agent got. It
	// has to tell of each.
	early map[string]comment.Comment
	// pastes is how many there were when the last send was over.
	pastes int
	// dismissed are those of sent whose record the user dismissed.
	dismissed map[string]bool
	// pulls is how many states the pull request had, and quotes the comments that
	// quote it and were looked at, by ID.
	pulls  int
	quotes map[string]bool
	shows  map[*changes.State]changes.Scope // the scope each state is of
	// newest is the last release there was, words what was told of any, and noted
	// how often the release notes were opened.
	newest  int
	words   map[string]bool
	noted   int
	rebound int // how often the keys changed
	wheels  int // how often the wheel was turned in a list
}

// simNotes are the files of a simulation that is about Markdown.
var simNotes = []string{"README.md", "a.go", "b/c.md", "docs/用語.md"}

var simPaths = []string{"a.go", "b/b.go", "b/c.md", "b/日本語の長い名前のファイル.txt", "deep/er/x\ty.go", "z\x1b[31m.go", "README.md"}

// simIgnored is what is in the one ignored folder.
var simIgnored = git.Inside{Paths: []string{"zz/a.js", "zz/b.js"}}

const simEnd = "old\n"

var simOld = numbered("same", 30) + simEnd

func simKeys() []string {
	keys := []string{"s", "s", "s", "S", "S", "1", "2", "1", "2", "1", "2", "C", "y", "enter", "enter", "esc", "tab", "?", "z", "space", "c", "c", "d", "d", "D", "D", "shift+enter", "backspace", "ctrl+w"}
	for _, d := range keymap.Defs() {
		if d.Action != keymap.QuitDiscard {
			keys = append(keys, d.Keys...)
		}
	}
	return keys
}

func (s *simulation) step() {
	s.t.Helper()
	x, y := s.rnd.IntN(s.m.width+2)-1, s.rnd.IntN(s.m.height+2)-1
	var what string
	var msg tea.Msg
	if s.rnd.IntN(20) == 0 {
		s.drags()
	}
	if !s.sending && !s.reading && s.rnd.IntN(25) == 0 {
		s.asksForField()
	}
	if s.rnd.IntN(40) == 0 {
		s.log = append(s.log, s.releases())
	}
	if !s.sending && !s.reading && s.rnd.IntN(25) == 0 {
		s.opensNotes()
	}
	switch n := s.rnd.IntN(100); {
	case s.rnd.IntN(16) == 0 && (!s.sending || s.rnd.IntN(2) == 0):
		what = s.setting()
	case !s.sending && s.rnd.IntN(12) == 0:
		what = s.mouseOnText()
	case s.m.writing() && n < 25:
		what = fmt.Sprintf("text %d ", s.rnd.IntN(1000))
		msg = tea.KeyPressMsg{Code: tea.KeyExtended, Text: what}
		if n < 8 {
			msg = tea.PasteMsg{Content: what + "\n長い行"}
		}
	case s.m.typesInto() != nil && n < 20:
		what = []string{"same", "old", "a.go:7", "本", "12", "b"}[s.rnd.IntN(6)]
		msg = tea.KeyPressMsg{Code: tea.KeyExtended, Text: what}
		what = "search " + what
	case (s.sending || s.reading) && n < 20:
		what = fmt.Sprintf("comment %d", s.rnd.IntN(1000))
		for range s.rnd.IntN(8) {
			s.take(keyPress("j"))
		}
		s.take(keyPress("c"))
		s.take(tea.KeyPressMsg{Code: tea.KeyExtended, Text: what})
		msg = keyPress("enter")
	case n < 22 && s.rnd.IntN(2) == 0:
		if what = "quote"; s.rnd.IntN(3) == 0 {
			what += ", " + s.pull()
		}
		s.quote()
	case n < 23:
		what = "there and back"
		defer s.thereAndBack()
	case n < 40:
		keys := simKeys()
		if s.sending {
			keys = []string{"shift+tab", "G", "c", "enter", "s", "s", "s", "s", "s", "S", "1", "2", "j", "k", "f", "n", "C", "y", "esc", "esc", "1", "2", "2", "d", "D"}
		}
		if s.reading {
			keys = []string{"m", "m", "m", "m", "m", "m", "c", "enter", "enter", "j", "j", "k", "g", "]", "[", "n", "N", "x", "Z", "v", "e", "d", "f", "ctrl+d", "ctrl+u", "esc", "shift+tab", "shift+tab"}
		}
		k := keys[s.rnd.IntN(len(keys))]
		what, msg = "key "+k, keyPress(k)
	case s.reading && n < 50:
		k := []string{"m", "m", "1", "2", "f", "shift+tab", "shift+tab"}[s.rnd.IntN(7)]
		what, msg = "key "+k, keyPress(k)
	case (s.sending || s.reading) && n < 60:
		d := time.Duration(s.rnd.IntN(6000)) * time.Millisecond
		if s.reading {
			d /= 10
		}
		what = "wait " + d.String()
		defer s.pass(d)
	case s.reading && n < 68:
		what = s.change()
	case s.reading && n < 72:
		what = s.nextTurn()
	case s.sending && n < 72:
		what = s.session()
	case n < 55:
		what, msg = fmt.Sprintf("click %d,%d", x, y), tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
		s.down = true
	case n < 62 && s.down:
		what, msg = fmt.Sprintf("drag to %d,%d", x, y), tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft}
	case n < 66:
		what, msg = "release", tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
		s.down = false
	case n < 72:
		b := []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelUp, tea.MouseWheelLeft, tea.MouseWheelRight}[s.rnd.IntN(4)]
		if s.rnd.IntN(2) == 0 { // a list is small, and seldom met by chance
			x, y = s.overList(x, y)
		}
		e := tea.MouseWheelMsg{X: x, Y: y, Button: b}
		if s.rnd.IntN(3) == 0 {
			e.Mod = tea.ModShift
		}
		what = fmt.Sprintf("wheel %v at %d,%d", tea.Mouse(e), x, y)
		for range 1 + s.rnd.IntN(3) {
			s.turnsWheel(e)
		}
	case n < 77:
		w := []int{1, 5, 30, 50, 71, 72, 100, 140, 200}[s.rnd.IntN(9)]
		h := []int{1, 2, 3, 6, 10, 20, 40}[s.rnd.IntN(7)]
		what, msg = fmt.Sprintf("size %dx%d", w, h), tea.WindowSizeMsg{Width: w, Height: h}
	case n < 79:
		what, msg = "dark", uv.DarkColorSchemeEvent{}
	case n < 81:
		what, msg = "light", uv.LightColorSchemeEvent{}
	case n < 89:
		what = s.change()
	case n < 92:
		what = s.session()
	case n < 95:
		what = s.saves()
	case n < 96:
		what = s.pull()
	case n < 97:
		what = s.releases()
	default:
		d := time.Duration(s.rnd.IntN(700)) * time.Millisecond
		what = "wait " + d.String()
		defer s.pass(d)
	}
	s.log = append(s.log, what)
	defer func() {
		if s.t.Failed() {
			s.t.Logf("the steps were:\n%s", strings.Join(s.log, "\n"))
		}
	}()
	// Half of the time the next step comes before the answers to this one.
	if msg != nil {
		s.take(msg)
	}
	s.asked = s.asked || strings.HasPrefix(what, "click ") || what == "key q" || what == "key ctrl+c"
	settled := s.rnd.IntN(2) == 0
	if settled {
		s.settle()
	}
	if s.quit && !s.asked {
		s.t.Fatalf("the program quit at: %s", what)
	}
	if settled {
		// Here the program goes on. A quit can still wait for a send.
		s.quit, s.asked = false, s.m.out.leaving
	}
}

// releases has another pane find a release or start with one, has the notes fail,
// or changes the setting. This pane gets to know when it has the focus.
func (s *simulation) releases() string {
	what := ""
	switch s.rnd.IntN(8) {
	case 0:
		fails := s.rnd.IntN(2) == 0
		s.shelf.set(func() {
			s.shelf.err = nil
			if fails {
				s.shelf.err = errors.New("no luck")
			}
		})
		return fmt.Sprintf("the notes fail: %v", fails)
	case 1:
		on := s.rnd.IntN(3) > 0
		if d, ok := config.Find("release.check"); ok {
			s.run(s.m.try(d, on))
		}
		return fmt.Sprintf("release.check is %v", on)
	case 2:
		s.newest++
		what = fmt.Sprintf("0.%d.0", s.newest+1)
		s.shelf.installed(what)
		what += " is installed"
	default:
		s.newest++
		what = fmt.Sprintf("0.%d.0", s.newest+1)
		s.shelf.known(what)
		what += " is out"
	}
	s.take(tea.FocusMsg{})
	return what
}

// opensNotes goes to the release notes as one does, and presses something there.
func (s *simulation) opensNotes() {
	s.t.Helper()
	s.log = append(s.log, "the release notes")
	s.take(keyPress("?"))
	s.take(keyPress("w"))
	if _, ok := s.m.over.(*notesPopup); !ok {
		return // the keys went somewhere else
	}
	s.noted++
	s.pass(time.Duration(s.rnd.IntN(600)) * time.Millisecond)
	if at := s.m.screen().places; len(at) > 0 {
		p := at[s.rnd.IntN(len(at))]
		s.log = append(s.log, fmt.Sprintf("press %T at %d,%d", p.Target, p.X, p.Y))
		s.take(tea.MouseClickMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
		s.take(tea.MouseReleaseMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
		s.asked = true // it can have been on quit
	}
}

// newsInPlace fails when a word of a release hides what something else asks or
// says, or is told again. was is the message before.
func (s *simulation) newsInPlace(was message) {
	s.t.Helper()
	m := s.m
	if !m.message.news {
		return
	}
	if n := len(m.settings.unsaved()); n > 0 {
		s.t.Fatalf("%q hides that %d settings are not saved", m.message.text, n)
	}
	if !m.free() {
		s.t.Fatalf("%q hides what is asked: %+v, the popup %T", m.message.text, m.asking, m.over)
	}
	words := m.message.text.String()
	if was.news && was.text == m.message.text {
		return
	}
	if s.words == nil {
		s.words = map[string]bool{}
	}
	if s.words[words] {
		s.t.Fatalf("%q is told again", words)
	}
	s.words[words] = true
}

// releasesRight fails unless this pane knows what there is to know of the
// releases, and told it.
func (s *simulation) releasesRight() {
	s.t.Helper()
	m := s.m
	want, err := s.shelf.Status(m.settings.Release.Check)
	if err != nil {
		s.t.Error(err)
	}
	if m.news.status != want {
		s.t.Errorf("the pane knows %+v of the releases, and there is %+v", m.news.status, want)
	}
	if m.news.reading {
		s.t.Error("the release notes are still read")
	}
}

// overList is somewhere in a list or a popup, and x and y when there is none.
func (s *simulation) overList(x, y int) (int, int) {
	places := slices.DeleteFunc(slices.Clone(s.m.screen().places), func(p draw.Place) bool {
		switch p.Target.(type) {
		case listPlace, pullInfoPlace, popupPlace:
			return p.W <= 0 || p.H <= 0
		}
		return true
	})
	if len(places) == 0 {
		return x, y
	}
	p := places[s.rnd.IntN(len(places))]
	return p.X + s.rnd.IntN(p.W), p.Y + s.rnd.IntN(p.H)
}

// turnsWheel turns the wheel. In a list the chosen row has to be in sight after
// that, and what is being written has to stay, with the file it is on.
func (s *simulation) turnsWheel(e tea.MouseWheelMsg) {
	s.t.Helper()
	m := s.m
	// chosen reports whether a row of the list or the popup under the mouse is
	// drawn as the chosen one.
	chosen := func() bool {
		var lines []draw.Line
		switch at := m.screen().places.At(e.X, e.Y); at.Target.(type) {
		case popupPlace:
			_, lines, _ = m.over.view()
		case listPlace:
			lines = m.list.View().Lines
		}
		return slices.ContainsFunc(lines, func(l draw.Line) bool {
			return slices.ContainsFunc(l.Runs(), func(r draw.Run) bool { return r.Ground == m.theme.Selected.Ground })
		})
	}
	w := m.wheeledAt(m.screen().places.At(e.X, e.Y))
	_, list := w.(listWheel)
	upright := e.Button == tea.MouseWheelUp || e.Button == tea.MouseWheelDown
	draft, wrote := m.diff.Writing()
	file, shown := m.chosen.Path, chosen()
	s.take(e)
	if now, writes := m.diff.Writing(); wrote && (!writes || now.Text != draft.Text || m.chosen.Path != file) {
		s.t.Fatalf("%q on %s was being written, and after the wheel it is %q on %s", draft.Text, file, now.Text, m.chosen.Path)
	}
	if !list || !upright {
		return
	}
	s.wheels++
	_, pane := m.screen().places.At(e.X, e.Y).Target.(listPlace)
	if there := m.list.Rows() > 0 && m.layout().list.h > 2 && m.layout().list.w > 4; !chosen() && (shown || m.over == nil && pane && there) {
		s.t.Fatalf("after the wheel at %d,%d the chosen row is out of sight:\n%s", e.X, e.Y, s.text())
	}
}

// drags takes hold of a scrollbar or of the gap, when there is one, and drags it
// while other things go on. The release can get lost.
func (s *simulation) drags() {
	s.t.Helper()
	var there draw.Places
	for _, p := range s.m.screen().places {
		if _, gap := p.Target.(gapPlace); gap || p.W == 1 && p.H >= 3 {
			there = append(there, p)
		}
	}
	if len(there) == 0 {
		return
	}
	p := there[s.rnd.IntN(len(there))]
	_, gap := p.Target.(gapPlace)
	gap = gap && len(s.m.held) == 0 // keys that waited are done after the press, and can open a popup
	x, y := p.X+s.rnd.IntN(p.W), p.Y+s.rnd.IntN(p.H)
	s.log = append(s.log, fmt.Sprintf("hold %T at %d,%d", p.Target, x, y))
	s.take(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if gap && !s.m.holdsGap() {
		s.t.Fatal("a press on the gap does not hold it")
	}
	for range s.rnd.IntN(6) {
		switch n := s.rnd.IntN(12); n {
		case 0:
			s.log = append(s.log, "meanwhile "+s.change())
		case 1:
			s.log = append(s.log, "meanwhile "+s.session())
		case 2, 3:
			d := time.Duration(s.rnd.IntN(60)) * time.Millisecond
			s.log = append(s.log, "meanwhile "+d.String())
			s.pass(d)
		}
		x, y = s.rnd.IntN(s.m.width+20)-10, s.rnd.IntN(s.m.height+20)-10
		s.log = append(s.log, fmt.Sprintf("drag to %d,%d", x, y))
		s.take(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	var end tea.Msg
	switch s.rnd.IntN(8) {
	case 0: // whatever is next has to do
		s.down = true
		s.log = append(s.log, "no release")
		return
	case 1:
		end = tea.MouseMotionMsg{X: x, Y: y}
	case 2:
		end = keyPress("j")
	case 3:
		end = tea.WindowSizeMsg{Width: 1 + s.rnd.IntN(200), Height: 1 + s.rnd.IntN(50)}
	default:
		end = tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
	}
	s.log = append(s.log, fmt.Sprintf("ended by %T %v", end, end))
	s.take(end)
	if s.m.drag != nil {
		s.t.Fatalf("%T is still held after %T %v", s.m.drag, end, end)
	}
}

// thereAndBack leaves the scope and comes back to it at once, which the reader
// may get to know of when it is over. The changes have to be shown again, though
// they are what they were.
func (s *simulation) thereAndBack() {
	s.t.Helper()
	was, left := s.m.view, false
	for range 4 {
		s.take(keyPress("shift+tab"))
		left = left || s.m.view != was
		if left && s.m.view == was {
			break
		}
	}
	if !left {
		return // the key went somewhere else
	}
	s.pass(5 * time.Second)
	if s.m.view == was && s.m.state == nil && s.m.err == nil && !s.m.noTurn() && s.m.pending == nil {
		s.t.Fatal("the changes are not shown after leaving their scope and coming back")
	}
}

// compared is what a scope compares: the base has other text in one folder, and
// the commits have versions of their own that never change.
func (s *simulation) compared(scope changes.Scope) *changes.State {
	state := simCompared(s.paths, s.files, s.turned, scope)
	if s.shows == nil {
		s.shows = map[*changes.State]changes.Scope{}
	}
	s.shows[state] = scope
	return state
}

// lostTurn reports that git has removed what the changes are compared with.
func (s *simulation) lostTurn() bool {
	t, ok := s.read.at().(changes.Since)
	return ok && s.turned[string(t.Tree)] == nil
}

func simCompared(paths []string, files map[string]string, turned map[string]map[string]string, scope changes.Scope) *changes.State {
	state := &changes.State{}
	add := func(p, old, now string) {
		if old == now {
			return
		}
		f := changed(p, old, now)
		f.Skip = simSkip(p, now)
		state.Files = append(state.Files, f)
	}
	for _, p := range paths {
		now, ok := files[p]
		if !ok {
			now = simOld
		}
		switch c := scope.(type) {
		case changes.Uncommitted:
			add(p, simOld, now)
		case changes.Branch:
			old := simOld
			if strings.HasPrefix(p, "b/") {
				old = c.Base + "\n" + simOld
			}
			add(p, old, now)
		case changes.Since:
			old, ok := turned[string(c.Tree)][p]
			if !ok {
				old = simOld
			}
			add(p, old, now)
		case changes.Commits:
			if len(p)%2 == 0 {
				add(p, simOld, c.From+"\n"+c.To+"\n"+simOld)
			}
		}
	}
	slices.SortFunc(state.Files, func(a, b changes.File) int { return strings.Compare(a.Path, b.Path) })
	return state
}

// simSkip has some versions of the files be binary.
func simSkip(path, now string) git.Skip {
	if now != simOld && (len(path)+len(now))%6 == 0 {
		return git.Binary
	}
	return git.NotSkipped
}

// first is what the reader tells first of a scope that was gone to.
func (s *simulation) first(scope changes.Scope) changes.Update {
	s.log = append(s.log, fmt.Sprintf("the scope is %#v", scope))
	s.state, s.err = s.compared(scope), nil
	if s.rnd.IntN(6) == 0 {
		s.state, s.err = nil, errors.New("git merge-base: no luck")
	}
	if t, ok := scope.(changes.Since); ok && s.turned[string(t.Tree)] == nil {
		s.state, s.err = nil, git.ErrTreeGone
	}
	return changes.Update{Scope: scope, State: s.state, Err: s.err, Changed: s.state != nil}
}

// again is what the reader tells when it is asked to read once more.
func (s *simulation) again() changes.Update {
	return changes.Update{Scope: s.read.at(), State: s.state, Err: s.err, Asked: true}
}

// told has a send read what there is now.
func (s *simulation) told() {
	paths, files, turned := s.paths, maps.Clone(s.files), maps.Clone(s.turned) // a send reads them while they change
	all := map[string]string{}
	for _, p := range paths {
		if now, ok := files[p]; !ok {
			all[p] = simOld
		} else if now != "" {
			all[p] = now
		}
	}
	s.disk.set(func() {
		s.disk.files, s.disk.skip = all, simSkip
		s.disk.ignored, s.disk.in = []string{"zz/"}, map[string]git.Inside{"zz/": simIgnored}
	})
	s.tree.mu.Lock()
	s.tree.files, s.tree.skip = maps.Clone(all), simSkip
	s.tree.mu.Unlock()
	s.read.mu.Lock()
	defer s.read.mu.Unlock()
	s.read.any = func(scope changes.Scope) []git.File {
		var out []git.File
		for _, f := range simCompared(paths, files, turned, scope).Files {
			out = append(out, f.File)
		}
		return out
	}
}

// change writes to a file, takes one out, or has the read fail, and has the
// reader tell of it.
func (s *simulation) change() string {
	defer s.told()
	switch s.rnd.IntN(8) {
	case 0:
		s.err = errors.New("git diff: no luck")
		s.read.answers <- changes.Update{Scope: s.read.at(), State: s.state, Err: s.err}
		return "the read fails"
	case 1:
		s.state, s.err = &changes.State{TooMany: 30_000}, nil
		s.read.answers <- changes.Update{Scope: s.read.at(), State: s.state, Changed: true}
		return "too many files"
	case 2:
		clear(s.files)
	case 3:
		if s.state != nil && !s.lostTurn() { // of a lost one each read fails
			s.err = nil
			s.read.answers <- changes.Update{Scope: s.read.at(), State: s.state, Asked: true}
			return "nothing new"
		}
	default:
		for range 1 + s.rnd.IntN(3) {
			p := s.paths[s.rnd.IntN(len(s.paths))]
			switch s.rnd.IntN(8) {
			case 0, 1:
				delete(s.files, p)
			case 2:
				s.files[p] = ""
			default:
				s.files[p] = numbered("new", s.rnd.IntN(60)) + strings.Repeat("長い行 ", s.rnd.IntN(60)) + numbered("same", 30)
				if changes.IsMarkdown(p) {
					s.files[p] = s.blocks() + numbered("same", s.rnd.IntN(31)) + "\n" + s.blocks()
				}
			}
		}
	}
	s.tell()
	return fmt.Sprintf("%d files", len(s.files))
}

// tell has the reader tell of the files as they are.
func (s *simulation) tell() {
	state := s.compared(s.read.at())
	s.err = nil
	if s.lostTurn() {
		state, s.err = s.state, git.ErrTreeGone // what was read before stays
	}
	s.state = state
	s.read.answers <- changes.Update{Scope: s.read.at(), State: state, Err: s.err, Changed: true}
}

// nextTurn has a turn begin with the files as they are now, or one be missed,
// or git remove the snapshots of those before.
func (s *simulation) nextTurn() string {
	u := lastturn.Update{Here: lastturn.Somebody}
	switch s.rnd.IntN(8) {
	case 0:
		u.Known = turn.Missed
	case 1:
		u.Here, u.Err = lastturn.Nobody, errors.New("rex died")
	case 2:
		for tree := range s.turned {
			s.turned[tree] = nil
		}
		s.told()
		return "git removes the snapshots"
	default:
		tree := fmt.Sprint("turn", len(s.turned))
		s.turned[tree] = maps.Clone(s.files)
		u.Known, u.Tree = turn.Ready, tree
		s.told()
	}
	u.Earlier = u.Tree != "" && s.rnd.IntN(3) == 0
	if u.Earlier {
		s.earlier[u.Tree] = true
	}
	// Files of a turn that are read stay when there is another one.
	s.settle()
	m := s.m
	read := m.tab == changesTab && m.view.Scope == comment.LastTurn && m.state != nil && len(m.byPath) > 0
	view, shown, place, room := m.view, m.shown, m.diff.Place(), m.layout().diff
	s.turns.updates <- u
	s.turn = u
	s.settle()
	// The word of the new turn can take a row from the diff on a narrow screen.
	moved := m.layout().diff == room && !reflect.DeepEqual(m.diff.Place(), place)
	if read && !m.loading() && (m.view != view || m.shown != shown && (shown.Path != "" || !m.inStack()) || moved) {
		s.t.Fatalf("a turn took %s of %+v from the screen, and it shows %s of %+v", shown.Path, view, m.shown.Path, m.view)
	}
	return fmt.Sprintf("a turn: %+v", u)
}

// blocks are some blocks of Markdown.
func (s *simulation) blocks() string {
	var b strings.Builder
	for range s.rnd.IntN(12) {
		b.WriteString([]string{"# Title\n\n", "Words and `code`.\nMore of them.\n\n", "- a\n- b\n", "```go\nfunc a() {}\n\n\tb()\n```\n", "<!-- unseen -->\n",
			"\n", "| a | b |\n|---|---|\n| 1 | 日本 |\n\n", "> said\n\n", "See [the place](https://example.com/a) and <https://github.com@evil.example/>.\n\n", strings.Repeat("長い行 ", 60) + "\n\n", "```\n" + numbered("code", 50) + "```\n"}[s.rnd.IntN(11)])
	}
	return b.String()
}

// session has other agents, or has rex fail or be slow.
func (s *simulation) session() string {
	if s.rnd.IntN(3) == 0 {
		return s.nextTurn()
	}
	r := s.rex
	switch s.rnd.IntN(6) {
	case 0:
		s.refs.set(func() { s.refs.wait = time.Duration(s.rnd.IntN(3000)) * time.Millisecond })
		r.set(func() {
			r.slow, r.pasting = time.Duration(s.rnd.IntN(3000))*time.Millisecond, time.Duration(s.rnd.IntN(3000))*time.Millisecond
		})
		return "rex and git are slow"
	case 1:
		err := []error{ErrAgentGone, ErrAtPrompt, &PartlyError{1, 2, ErrAtPrompt}, errors.New("no luck")}[s.rnd.IntN(4)]
		r.set(func() { r.fails = err })
		return "pastes fail: " + err.Error()
	case 2:
		s.refs.set(func() { s.refs.wait = 0 })
		r.set(func() { r.slow, r.pasting, r.fails = 0, 0, nil })
		return "rex and git work"
	}
	if s.rnd.IntN(2) == 0 {
		r.tell(nil, claude)
		return "one agent"
	}
	var there []send.Agent
	for _, a := range []send.Agent{claude, codex, elsewhere, hidden} {
		switch s.rnd.IntN(5) {
		case 0, 1:
			there = append(there, a)
		case 2:
			there = append(there, atPrompt(a))
		}
	}
	var err error
	if s.rnd.IntN(5) == 0 {
		err = errors.New("no luck")
	}
	r.tell(err, there...)
	return fmt.Sprintf("%d agents, %v", len(there), err)
}

// noneTwice takes in what an agent got, and fails when it had it before.
func (s *simulation) noneTwice() (now map[string]bool) {
	s.t.Helper()
	o := <-s.m.out.over
	s.m.out.over <- o
	now = map[string]bool{}
	for _, c := range o.done.Comments {
		key := sentKey(c) // with the text, as the clock can stand still between two versions
		if s.sent[key] {
			s.t.Fatalf("%q was sent twice", c.Text)
		}
		s.sent[key], now[c.ID] = true, true
		got := s.rex.got()
		if len(got) == 0 || !strings.Contains(got[len(got)-1].text, strings.TrimSpace(strings.Split(strings.TrimSpace(c.Text), "\n")[0])) {
			s.t.Fatalf("%q counts as sent and was not", c.Text)
		}
	}
	return now
}

// gotEarly fails unless the agent got what went away before the send told of it,
// as it was or as another rexiew rewrote it since.
func (s *simulation) gotEarly() {
	s.t.Helper()
	o := <-s.m.out.over
	s.m.out.over <- o
	for id, was := range s.early {
		if !slices.ContainsFunc(o.done.Comments, func(c comment.Comment) bool {
			return c.ID == id && (c.Text == was.Text || c.Updated.After(was.Updated))
		}) {
			s.t.Fatalf("%q went away during a send that did not have it", was.Text)
		}
	}
}

// quiet waits until nothing more comes, and checks what is on the screen.
func (s *simulation) quiet() {
	s.t.Helper()
	defer func() {
		if s.t.Failed() {
			s.t.Logf("the steps were:\n%s", strings.Join(s.log, "\n"))
		}
	}()
	s.send(tea.MouseReleaseMsg{})
	if s.m.drag != nil || s.m.dragOn.runs {
		s.t.Errorf("%T is still held after the release", s.m.drag)
	}
	s.notes.mu.Lock()
	s.notes.err, s.notes.wait = nil, 0
	s.notes.mu.Unlock()
	s.record.mu.Lock()
	s.record.err, s.record.wait = nil, 0
	s.record.mu.Unlock()
	s.rex.set(func() { s.rex.slow, s.rex.pasting, s.rex.fails = 0, 0, nil })
	s.pass(3 * time.Second) // for a slow one that is still to fail
	s.pass(saveRetry)
	// In small steps, since what an answer starts takes time as well.
	for range 200 {
		s.pass(100 * time.Millisecond)
		if s.m.writing() { // a key that was held can have begun it
			s.send(keyPress("enter"))
		}
	}
	m := s.m
	if len(s.early) > 0 {
		s.t.Errorf("%d comments went away during a send that never ended", len(s.early))
	}
	s.quietSettings()
	s.releasesRight()
	s.quietPull()
	if m.tab == filesTab {
		s.quietFiles()
		s.keys("esc", "esc", "esc", "esc", "1")
		if m.tab == filesTab {
			s.t.Fatalf("the way back does not work, with the popup %T", m.over)
		}
		for range 100 {
			s.pass(100 * time.Millisecond)
		}
	}
	s.lastTurnRight()
	if m.noTurn() {
		// Nothing is read for the screen then, and no comment is on it. They are
		// looked for when they are to be seen, in the list, as below.
		s.keys("esc", "esc", "esc", "C")
		s.pass(time.Second)
		m.closePopup()
		s.placed()
		s.sameInFile()
		s.recorded()
		return
	}
	// What was read of a scope before one left it can come once one is back. It
	// stays when the read after it fails, and is told to be behind.
	late := s.state == nil && m.behind() && s.shows[m.state] == s.read.at()
	if m.state != s.state && !late || !errors.Is(m.err, s.err) {
		s.t.Errorf("the changes of %+v are not those read last: %v, %v, listening %v, reading %#v", m.view, m.state == s.state, m.err, m.listening, s.read.at())
	}
	if f := s.finder(); f.now != 0 || f.most > 1 || m.trip.stage != nowhere && (m.state != nil || m.trip.stage != landing) {
		s.t.Errorf("%d searches still run, %d did at one time, and %+v is still to go to", f.now, f.most, m.trip)
	}
	if m.message.shown() && !m.message.news { // that one can have waited until now
		s.t.Errorf("a message stays: %s", m.message.text)
	}
	if m.out.busy() || m.out.copying || m.out.leaving {
		s.t.Errorf("not over: asking %v, running %v, copying %v, leaving %v", m.out.asking, m.out.running, m.out.copying, m.out.leaving)
	}
	if len(m.held) > 0 && !m.loading() {
		s.t.Errorf("the keys %v are still held", m.held)
	}
	if m.chosen != m.shown && !m.onHeading() {
		s.t.Errorf("%s is chosen and %s shown", m.chosen.Path, m.shown.Path)
	}
	if m.size.writing || m.size.newColumns || m.size.newRows ||
		m.size.columns > 0 && m.size.columns != s.store.columns || m.size.rows > 0 && m.size.rows != s.store.rows {
		s.t.Errorf("the size %d, %d is kept as %d, %d", m.size.columns, m.size.rows, s.store.columns, s.store.rows)
	}
	if m.pending != nil || m.running || m.unplaced && m.state != nil {
		s.t.Errorf("the changes still wait: pending %v, running %v, unplaced %v", m.pending != nil, m.running, m.unplaced)
	}
	if len(m.lost) > 0 && m.state != nil {
		s.t.Errorf("%d comments were never looked for", len(m.lost))
	}
	if m.looking.due || m.looking.on {
		s.t.Errorf("comments of other scopes still wait: due %v, on %v", m.looking.due, m.looking.on)
	}
	s.rendersRight()
	s.keys("esc", "esc", "esc", "C") // which looks once more
	s.pass(time.Second)
	m.closePopup()
	s.placed()
	s.sameInFile()
	s.recorded()
	if m.state == nil || len(m.state.Files) == 0 {
		if m.shown.Path != "" {
			s.t.Errorf("%s is shown, and nothing changed", m.shown.Path)
		}
		return
	}
	s.stackRight()
	if i := slices.IndexFunc(m.state.Files, func(f changes.File) bool { return f.Path == m.shown.Path }); !m.onHeading() && (i < 0 || m.state.Files[i] != m.shown) {
		s.t.Errorf("%s is not shown as it is now", m.shown.Path)
	}
	if n := len(m.places); n > len(m.state.Files) {
		s.t.Errorf("%d places are kept of %d files", n, len(m.state.Files))
	}
	// The pane has the file too, and not only the model.
	s.send(tea.WindowSizeMsg{Width: 200, Height: 60})
	m.closePopup()
	s.want(content(m.chosen, &changes.Text{}, nil).Name.String())
}

// stackRight fails unless every file that is open and in sight is there as it is
// now.
func (s *simulation) stackRight() {
	s.t.Helper()
	m := s.m
	if !m.inStack() {
		return
	}
	k := m.stack
	if len(k.files) != len(m.state.Files) {
		s.t.Errorf("%d files are one below another, and %d changed", len(k.files), len(m.state.Files))
	}
	for i, f := range k.files {
		if m.byPath[f.file.Path] != f.file {
			s.t.Errorf("%s is not as it is now", f.file.Path)
		}
		in := k.starts[i+1] > k.top() && k.starts[i] < k.top()+k.height
		if in && !k.folded[f.file.Path] && (!f.read() || f.on.shown != f.file || f.on.chosen != f.file) {
			s.t.Errorf("%s is in sight and was not read", f.file.Path)
		}
	}
}

// lastTurnRight fails when what is on the screen is not the last turn, or has
// more in it, without a word of that.
func (s *simulation) lastTurnRight() {
	s.t.Helper()
	m := s.m
	if m.tab != changesTab || m.view.Scope != comment.LastTurn {
		return
	}
	told := slices.ContainsFunc(m.marks(), func(h hint) bool { return strings.Contains(h.what.String(), "new turn") })
	if other := m.view.From != s.turn.Tree; other && !told && !m.noTurn() || !other && told {
		s.t.Errorf("the turn on the screen is %q and the last one %q, and that there is a new one is told: %v", m.view.From, s.turn.Tree, told)
	}
	more := s.earlier[m.view.From]
	if row := m.earlierTurn(); more != row {
		s.t.Errorf("the turn %q may have others after it: %v, and that is told: %v", m.view.From, more, row)
	}
}

// rendersRight fails when the file on the screen is not in the view it is to be
// in.
func (s *simulation) rendersRight() {
	s.t.Helper()
	m := s.m
	if md := m.renders(m.shown) && m.lines != nil; md != (m.md != nil) || (md && m.md.Why == nil) != m.diff.Rendered() || m.splitting {
		s.t.Errorf("%s is to be rendered: %v, is: %v, is made ready: %v", m.shown.Path, md, m.diff.Rendered(), m.splitting)
	}
}

// quietFiles checks the Files tab once nothing more comes.
func (s *simulation) quietFiles() {
	s.t.Helper()
	m := s.m
	if m.trip.stage != nowhere && len(m.all.known.Paths) > 0 {
		s.t.Errorf("%+v is still to go to", m.trip)
	}
	if m.all.pending != nil || m.all.due || m.all.reading || m.looking.due || m.looking.on {
		s.t.Errorf("the files still wait: %v, due %v, reading %v, looking %+v", m.all.pending != nil, m.all.due, m.all.reading, m.looking)
	}
	if len(m.lost) > 0 {
		for id := range m.lost {
			i, ok := m.set.Get(id)
			s.t.Errorf("a comment was never looked for: %v, %+v, %+v; followed %q, chosen %q", ok, i.Code.View, i.Place, m.all.followed, m.chosen.Path)
		}
	}
	s.disk.mu.Lock()
	files := maps.Clone(s.disk.files)
	s.disk.mu.Unlock()
	for _, p := range simIgnored.Paths { // those of the folder that is open
		if _, open := m.all.opened["zz/"]; open {
			files[p] = ""
		}
	}
	if got, want := m.list.Paths(), slices.Sorted(maps.Keys(files)); !slices.Equal(slices.Sorted(slices.Values(got)), want) {
		s.t.Errorf("%q are listed of %q", got, want)
	}
	for _, p := range simIgnored.Paths {
		delete(files, p)
	}
	if slices.Contains(simIgnored.Paths, m.chosen.Path) {
		return
	}
	if len(files) > 0 && (m.shown.Path == "" || m.chosen != m.shown || m.shown.New.Text != files[m.shown.Path]) {
		s.t.Errorf("%q is chosen and %q shown, not as it is", m.chosen.Path, m.shown.Path)
	}
	s.rendersRight()
	if len(files) > 0 {
		s.boxed()
	}
	s.placed()
	s.sameInFile()
}

// boxed fails unless the pane has every comment on the file it shows.
func (s *simulation) boxed() {
	s.t.Helper()
	m := s.m
	unsent, sent := 0, 0
	for _, b := range m.boxes(m.sheet) {
		if b.Sent == nil {
			unsent++
		} else {
			sent++
		}
	}
	if want := m.set.Count(m.seen())[m.shown.Path]; unsent != want {
		s.t.Errorf("%d comments are shown of %d", unsent, want)
	}
	want := 0
	if m.settings.Diff.SentComments {
		want = m.sent.set.Count(m.seen())[m.shown.Path]
	}
	if sent != want {
		s.t.Errorf("%d comments that were sent are shown of %d", sent, want)
	}
}

// recorded fails unless every comment that was sent is kept, on the screen and
// in the file, but for those that were dismissed.
func (s *simulation) recorded() {
	s.t.Helper()
	next := comment.NewSet(time.Now)
	r, err := s.record.other.Load(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	next.Take(r)
	for name, set := range map[string]*comment.Set{"screen": s.m.sent.set, "file": next} {
		there := map[string]bool{}
		for _, i := range set.List(nil) {
			if there[sentKey(i.Comment)] {
				s.t.Errorf("%q is there twice in the %s", i.Text, name)
			}
			there[sentKey(i.Comment)] = true
		}
		for key := range s.sent {
			if there[key] == s.dismissed[key] {
				s.t.Errorf("%q was sent; in the %s %v, dismissed %v", key, name, there[key], s.dismissed[key])
			}
		}
	}
}

// sentKey tells one version of a comment that was sent from all others, as
// simulation.sent has it.
func sentKey(c comment.Comment) string {
	id := c.ID
	if c.Sent != nil {
		id = c.Sent.Origin
	}
	return id + c.Updated.String() + c.Text
}

// placed fails unless every comment is where a look at all scopes finds it,
// whichever of them is on the screen.
func (s *simulation) placed() {
	s.t.Helper()
	if s.m.tab == changesTab && !s.m.noTurn() && (s.state == nil || s.state.TooMany > 0 || errors.Is(s.err, git.ErrTreeGone) || s.lostTurn()) {
		return // nothing on the screen tells of the files
	}
	items := s.m.everyItem()
	var nows []comment.Now
	for _, v := range append(viewsOf(comment.Untold(items)), uncommitted) {
		if scopeOf(v) == nil || v.Scope == comment.LastTurn && s.turned[v.From] == nil {
			continue
		}
		nows = append(nows, now(v, commentedAll(s.compared(scopeOf(v)).Files), items, s.tree))
	}
	want, sent := s.m.set.Copy(), s.m.sent.set.Copy()
	p, err := comment.Follow(context.Background(), items, nows...)
	if err != nil {
		s.t.Fatal(err)
	}
	want.Move(p)
	sent.Move(p)
	for _, i := range items {
		w, unsent := want.Get(i.ID)
		if !unsent {
			w, _ = sent.Get(i.ID)
		}
		if w.Place.Change != i.Place.Change {
			s.t.Errorf("what became of %q is %v, and its scope has %v", i.Text, i.Place.Change, w.Place.Change)
		}
		if w.Place.Stale != i.Place.Stale || !i.Place.Stale && w.Place.New != i.Place.New {
			s.t.Errorf("%q of %+v is at %+v, and its scope has it at %+v", i.Text, i.Code.View, i.Place, w.Place)
		}
	}
}

// saves has the file of the comments fail or be slow, or another rexiew write to
// it.
func (s *simulation) saves() string {
	// The other rexiew below can wait for a save, which needs this lock.
	set := func(err error, wait time.Duration) {
		n := []*notes{s.notes, s.record}[s.rnd.IntN(2)]
		n.mu.Lock()
		defer n.mu.Unlock()
		n.err, n.wait = err, wait
	}
	switch s.rnd.IntN(6) {
	case 0:
		set(errors.New("no room"), 0)
		return "saves fail"
	case 1:
		wait := time.Duration(s.rnd.IntN(3000)) * time.Millisecond
		set(nil, wait)
		return "saves take " + wait.String()
	case 2:
		set(nil, 0)
		return "saves work"
	}
	ctx := context.Background()
	r, err := s.notes.other.Load(ctx) // the other one knows what there is
	if err != nil {
		s.t.Error(err)
	}
	s.other.Take(r)
	what := fmt.Sprintf("other %d", s.rnd.IntN(1000))
	there := s.other.List(nil)
	switch n := s.rnd.IntN(4); {
	case n == 0 && len(there) > 0:
		id := there[s.rnd.IntN(len(there))].ID
		s.other.Delete(id)
		s.deleted[id] = true
		what = "a deletion"
	case n == 1 && len(there) > 0:
		d, _ := s.other.Edit(there[s.rnd.IntN(len(there))].ID)
		s.other.Save(d, what)
	default:
		f := changed(s.paths[s.rnd.IntN(len(s.paths))], simOld, simOld+"more\n")
		rows := textOf(f).Rows
		row := s.rnd.IntN(len(rows))
		s.other.Save(s.other.Page(uncommitted, commented(f), rows).Start(row, row, nil), what)
	}
	c, _ := s.other.Unsaved()
	r, err = s.notes.other.Save(ctx, c)
	s.other.Take(r)
	if err != nil {
		s.t.Error(err)
	}
	return "another rexiew writes " + what
}

// nothingLost fails when a message has what the user wrote go away without
// having asked for it.
func (s *simulation) nothingLost(msg tea.Msg) func() {
	m := s.m
	held, keysHeld := slices.Clone(m.held), s.keysHeld()
	draft, wrote := m.diff.Writing()
	began := m.draft
	was := ""
	if m.draft.Quote != "" { // the end of one is trimmed
		draft.Text = strings.TrimRight(draft.Text, " \n")
		was = strings.TrimRight(m.draft.Text, " \n")
	}
	wrote = wrote && m.diff.Changed() && strings.TrimSpace(draft.Text) != "" && (m.draft.ID == "" || draft.Text != was)
	said := m.message
	press, isClick := msg.(tea.MouseClickMsg)
	onEscape := isClick && m.screen().places.At(press.X, press.Y).Target == keymap.Escape
	var sent map[string]bool
	mayBeEarly := false
	switch msg.(type) {
	case sentMsg:
		sent = s.noneTwice()
		s.gotEarly()
		s.early, s.pastes = nil, len(s.rex.got())
	case savedCommentsMsg, nextCommentsMsg:
		// Once the agent has the text, the send takes the comments out of the file.
		mayBeEarly = m.out.running && len(s.rex.got()) > s.pastes
	}
	before := map[string]comment.Comment{}
	for _, i := range m.set.List(nil) {
		before[i.ID] = i.Comment
	}
	kept := m.sent.set.List(nil)
	return func() {
		s.t.Helper()
		s.newsInPlace(said)
		keysHeld()
		k, isKey := msg.(tea.KeyPressMsg)
		dropped := isKey && k.Code == tea.KeyEscape || onEscape || isClick && s.cancels()
		if wrote && !m.writing() && !dropped {
			found := false
			for _, i := range m.set.List(nil) {
				found = found || i.Text == draft.Text
			}
			s.rightQuotes(began)
			if !found {
				s.t.Fatalf("%q was lost by %T %v", draft.Text, msg, msg)
			}
		}
		gone := 0
		for id, was := range before {
			if _, ok := m.set.Get(id); ok || s.deleted[id] || sent[id] {
				continue
			}
			if mayBeEarly && len(m.held) == len(held) { // else a key can have deleted it
				if s.early == nil {
					s.early = map[string]comment.Comment{}
				}
				s.early[id] = was
				continue
			}
			gone++
		}
		// A key that was held can have deleted it, and the next one ended the
		// message.
		pressed := slices.ContainsFunc(held[:len(held)-min(len(m.held), len(held))], func(k heldKey) bool { return k.name == "d" || k.name == "v" })
		if gone > 1 || gone == 1 && m.message.text.String() != "comment deleted" && !pressed {
			s.t.Fatalf("%d comments are gone after %T %v", gone, msg, msg)
		}
		gone = 0
		for _, i := range kept {
			if _, ok := m.sent.set.Get(i.ID); !ok {
				gone++
				if s.dismissed == nil {
					s.dismissed = map[string]bool{}
				}
				s.dismissed[sentKey(i.Comment)] = true
			}
		}
		pressed = pressed || slices.ContainsFunc(held, func(k heldKey) bool { return k.name == "D" })
		if gone > 0 && !strings.HasPrefix(m.message.text.String(), "dismissed ") && !pressed {
			s.t.Fatalf("%d comments that were sent are gone after %T %v", gone, msg, msg)
		}
	}
}

// cancels reports whether a press was on what drops a comment. By the time it
// is asked the button is gone, so any press that ended without a word counts.
func (s *simulation) cancels() bool { return !s.m.message.shown() }

// sameInFile fails unless the next rexiew finds all that this one has.
func (s *simulation) sameInFile() {
	s.t.Helper()
	next := comment.NewSet(time.Now)
	r, err := s.notes.other.Load(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	next.Take(r)
	for _, i := range s.m.set.List(nil) {
		if got, _ := next.Get(i.ID); got.Text != i.Text {
			s.t.Errorf("%q is kept as %q", i.Text, got.Text)
		}
	}
	if next.Len() != s.m.set.Len() {
		s.t.Errorf("%d comments are kept of %d", next.Len(), s.m.set.Len())
	}
	if s.notes.most > 2 { // one of a send, and one of the screen
		s.t.Errorf("%d saves went on at one time", s.notes.most)
	}
}
