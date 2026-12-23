package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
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
	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// TestSimulation mixes keys, the mouse, sizes, changes of the files and
// answers that come late, in an order made from the seed. After each step the
// screen has to be as large as the terminal, and once all is quiet it has to
// show the changes as they are.
func TestSimulation(t *testing.T) {
	for seed := range uint64(60) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewPCG(seed, 1))
			pick := func(of ...string) string { return of[rnd.IntN(len(of))] }
			in(t, 1+rnd.IntN(200), 1+rnd.IntN(50), func(o *Options) {
				o.Settings.Panes.Frame = pick(config.FrameRounded, config.FrameSquare, config.FrameNone)
				o.Settings.FileList.Position = pick(config.PositionRight, config.PositionLeft, config.PositionTop, config.PositionBottom)
				o.Settings.Diff.View = pick(config.ViewUnified, config.ViewSplit)
				o.Settings.Start.Markdown = pick(config.MarkdownSource, config.MarkdownRendered)
				o.Problems = mistakes(rnd.IntN(3))
			}, func(w *world) {
				w.rnd = rand.New(rand.NewPCG(seed, 2))
				s := simulation{world: w, rnd: rnd, files: map[string]string{}, other: comment.NewSet(time.Now), deleted: map[string]bool{}, sent: map[string]bool{}}
				for _, p := range simPaths {
					w.tree.files[p] = simOld
				}
				w.read.first, w.read.again = s.first, s.again
				w.guard = s.nothingLost
				for range 150 {
					s.step()
				}
				s.quiet()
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
		for seed := range uint64(40) {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				in(t, widths[seed%3], 40, nil, func(w *world) {
					w.rnd = rand.New(rand.NewPCG(seed, 4))
					s := simulation{world: w, rnd: rand.New(rand.NewPCG(seed, 3)), files: map[string]string{}, other: comment.NewSet(time.Now),
						deleted: map[string]bool{}, sent: map[string]bool{}, sending: true}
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
	if n := sent.Load(); n < 100 {
		t.Errorf("only %d comments were sent: this tests little", n)
	}
}

// TestRenderedSimulation is TestSimulation with little else than Markdown files
// that are written to while they are read and commented on, in both views.
func TestRenderedSimulation(t *testing.T) {
	t.Parallel()
	var both, written atomic.Int64
	t.Run("seeds", func(t *testing.T) {
		for seed := range uint64(15) {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				in(t, widths[seed%3], 30, nil, func(w *world) {
					w.rnd = rand.New(rand.NewPCG(seed, 6))
					s := simulation{world: w, rnd: rand.New(rand.NewPCG(seed, 5)), files: map[string]string{}, other: comment.NewSet(time.Now),
						deleted: map[string]bool{}, sent: map[string]bool{}, reading: true}
					for _, p := range simPaths {
						w.tree.files[p] = simOld
					}
					w.read.first, w.read.again = s.first, s.again
					w.guard = s.nothingLost
					s.change()
					w.settle()
					views := map[bool]bool{}
					for range 200 {
						s.step()
						if w.m.current() && len(w.m.boxes()) > 0 {
							views[w.m.diff.Rendered()] = true
						}
					}
					s.quiet()
					if len(views) == 2 {
						both.Add(1)
					}
					written.Add(int64(w.m.set.Len()))
				})
			})
		}
	})
	if both.Load() < 8 || written.Load() < 25 {
		t.Errorf("%d seeds had comments in both views, and %d were written: this tests little", both.Load(), written.Load())
	}
}

type simulation struct {
	sending bool            // little else than sends
	reading bool            // little else than Markdown files in both views
	deleted map[string]bool // the comments that the other rexiew deleted
	*world
	rnd   *rand.Rand
	files map[string]string // what is not committed now, by path
	log   []string          // the steps, for when it fails
	state *changes.State    // the last one read, of the scope there is
	err   error
	down  bool         // the button of the mouse
	other *comment.Set // of another rexiew
	asked bool         // a step since all was taken in can have asked to quit
	// sent are the comments that an agent got, by ID and when they were last
	// written.
	sent map[string]bool
}

var simPaths = []string{"a.go", "b/b.go", "b/c.md", "b/日本語の長い名前のファイル.txt", "deep/er/x\ty.go", "z\x1b[31m.go", "README.md"}

const simEnd = "old\n"

var simOld = numbered("same", 30) + simEnd

func simKeys() []string {
	keys := []string{"s", "s", "s", "S", "S", "1", "2", "C", "y", "enter", "enter", "esc", "tab", "?", "z", "space", "c", "c", "d", "d", "shift+enter", "backspace", "ctrl+w"}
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
	switch n := s.rnd.IntN(100); {
	case s.m.writing() && n < 25:
		what = fmt.Sprintf("text %d ", s.rnd.IntN(1000))
		msg = tea.KeyPressMsg{Code: tea.KeyExtended, Text: what}
		if n < 8 {
			msg = tea.PasteMsg{Content: what + "\n長い行"}
		}
	case (s.sending || s.reading) && n < 20:
		what = fmt.Sprintf("comment %d", s.rnd.IntN(1000))
		for range s.rnd.IntN(8) {
			s.take(keyPress("j"))
		}
		s.take(keyPress("c"))
		s.take(tea.KeyPressMsg{Code: tea.KeyExtended, Text: what})
		msg = keyPress("enter")
	case n < 23:
		what = "there and back"
		defer s.thereAndBack()
	case n < 40:
		keys := simKeys()
		if s.sending {
			keys = []string{"shift+tab", "G", "c", "enter", "s", "s", "s", "s", "s", "S", "1", "2", "j", "k", "f", "n", "C", "y", "esc", "esc"}
		}
		if s.reading {
			keys = []string{"m", "m", "m", "m", "c", "c", "enter", "enter", "j", "j", "k", "G", "g", "]", "[", "n", "N", "v", "e", "d", "f", "ctrl+d", "ctrl+u", "esc", "shift+tab"}
		}
		k := keys[s.rnd.IntN(len(keys))]
		what, msg = "key "+k, keyPress(k)
	case (s.sending || s.reading) && n < 60:
		d := time.Duration(s.rnd.IntN(6000)) * time.Millisecond
		if s.reading {
			d /= 10
		}
		what = "wait " + d.String()
		defer s.pass(d)
	case s.reading && n < 80:
		what = s.change()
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
		b := []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelUp, tea.MouseWheelLeft}[s.rnd.IntN(3)]
		what, msg = fmt.Sprintf("wheel %v at %d,%d", b, x, y), tea.MouseWheelMsg{X: x, Y: y, Button: b}
	case n < 77:
		w := []int{1, 5, 30, 50, 79, 80, 100, 140, 200}[s.rnd.IntN(9)]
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

// thereAndBack leaves the scope and comes back to it at once, which the reader
// may get to know of when it is over. The changes have to be shown again, though
// they are what they were.
func (s *simulation) thereAndBack() {
	s.t.Helper()
	was, left := s.m.view, false
	for range 3 {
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
	if s.m.loading() {
		s.t.Fatal("the changes are not shown after leaving their scope and coming back")
	}
}

// compared is what a scope compares: the base has other text in one folder, and
// the commits have versions of their own that never change.
func (s *simulation) compared(scope changes.Scope) *changes.State {
	return simCompared(s.files, scope)
}

func simCompared(files map[string]string, scope changes.Scope) *changes.State {
	state := &changes.State{}
	add := func(p, old, now string) {
		if old == now {
			return
		}
		f := changed(p, old, now)
		if h := len(p) + len(now); h%6 == 0 {
			f.Skip = git.Binary
		}
		state.Files = append(state.Files, f)
	}
	for _, p := range simPaths {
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
		case changes.Commits:
			if len(p)%2 == 0 {
				add(p, simOld, c.From+"\n"+c.To+"\n"+simOld)
			}
		}
	}
	slices.SortFunc(state.Files, func(a, b changes.File) int { return strings.Compare(a.Path, b.Path) })
	return state
}

// first is what the reader tells first of a scope that was gone to.
func (s *simulation) first(scope changes.Scope) changes.Update {
	s.log = append(s.log, fmt.Sprintf("the scope is %#v", scope))
	s.state, s.err = s.compared(scope), nil
	if s.rnd.IntN(6) == 0 {
		s.state, s.err = nil, errors.New("git merge-base: no luck")
	}
	return changes.Update{Scope: scope, State: s.state, Err: s.err, Changed: s.state != nil}
}

// again is what the reader tells when it is asked to read once more.
func (s *simulation) again() changes.Update {
	return changes.Update{Scope: s.read.at(), State: s.state, Err: s.err, Asked: true}
}

// told has a send read what there is now.
func (s *simulation) told() {
	files := maps.Clone(s.files) // a send reads them while they change
	s.read.mu.Lock()
	defer s.read.mu.Unlock()
	s.read.any = func(scope changes.Scope) []git.File {
		var out []git.File
		for _, f := range simCompared(files, scope).Files {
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
		if s.state != nil {
			s.err = nil
			s.read.answers <- changes.Update{Scope: s.read.at(), State: s.state, Asked: true}
			return "nothing new"
		}
	default:
		for range 1 + s.rnd.IntN(3) {
			p := simPaths[s.rnd.IntN(len(simPaths))]
			if s.reading {
				p = []string{"b/c.md", "README.md"}[s.rnd.IntN(2)]
			}
			if s.rnd.IntN(4) == 0 {
				delete(s.files, p)
			} else {
				s.files[p] = numbered("new", s.rnd.IntN(60)) + strings.Repeat("長い行 ", s.rnd.IntN(60)) + numbered("same", 30)
				if changes.IsMarkdown(p) {
					s.files[p] = s.blocks() + numbered("same", s.rnd.IntN(31)) + "\n" + s.blocks()
				}
			}
		}
	}
	state := s.compared(s.read.at())
	s.state, s.err = state, nil
	s.read.answers <- changes.Update{Scope: s.read.at(), State: state, Changed: true}
	return fmt.Sprintf("%d files", len(state.Files))
}

// blocks are some blocks of Markdown.
func (s *simulation) blocks() string {
	var b strings.Builder
	for range s.rnd.IntN(12) {
		b.WriteString([]string{"# Title\n\n", "Words and `code`.\nMore of them.\n\n", "- a\n- b\n", "```go\nfunc a() {}\n\n\tb()\n```\n", "<!-- unseen -->\n",
			"\n", "| a | b |\n|---|---|\n| 1 | 日本 |\n\n", "> said\n\n", strings.Repeat("長い行 ", 60) + "\n\n", "```\n" + numbered("code", 50) + "```\n"}[s.rnd.IntN(10)])
	}
	return b.String()
}

// session has other agents, or has rex fail or be slow.
func (s *simulation) session() string {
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
		key := c.ID + c.Updated.String()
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

// quiet waits until nothing more comes, and checks what is on the screen.
func (s *simulation) quiet() {
	s.t.Helper()
	defer func() {
		if s.t.Failed() {
			s.t.Logf("the steps were:\n%s", strings.Join(s.log, "\n"))
		}
	}()
	s.send(tea.MouseReleaseMsg{})
	s.notes.mu.Lock()
	s.notes.err, s.notes.wait = nil, 0
	s.notes.mu.Unlock()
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
	if m.state != s.state || !errors.Is(m.err, s.err) {
		s.t.Errorf("the changes are not those read last: %v, %v", m.state == s.state, m.err)
	}
	if m.message.shown() {
		s.t.Error("a message stays")
	}
	if m.out.busy() || m.out.copying || m.out.leaving {
		s.t.Errorf("not over: asking %v, running %v, copying %v, leaving %v", m.out.asking, m.out.running, m.out.copying, m.out.leaving)
	}
	if len(m.held) > 0 && !m.loading() {
		s.t.Errorf("the keys %v are still held", m.held)
	}
	if m.chosen != m.shown {
		s.t.Errorf("%s is chosen and %s shown", m.chosen.Path, m.shown.Path)
	}
	if m.size.writing || m.size.newColumns || m.size.newRows ||
		m.size.columns > 0 && m.size.columns != s.store.columns || m.size.rows > 0 && m.size.rows != s.store.rows {
		s.t.Errorf("the size %d, %d is kept as %d, %d", m.size.columns, m.size.rows, s.store.columns, s.store.rows)
	}
	if m.pending != nil || m.running || m.unplaced && m.state != nil {
		s.t.Errorf("the changes still wait: pending %v, running %v, unplaced %v", m.pending != nil, m.running, m.unplaced)
	}
	if m.looking.due || m.looking.on {
		s.t.Errorf("comments of other scopes still wait: due %v, on %v", m.looking.due, m.looking.on)
	}
	if md := m.renders(m.shown) && m.lines != nil; md != (m.md != nil) || (md && m.md.Why == nil) != m.diff.Rendered() || m.splitting {
		s.t.Errorf("%s is to be rendered: %v, is: %v, is made ready: %v", m.shown.Path, md, m.diff.Rendered(), m.splitting)
	}
	s.keys("esc", "esc", "esc", "C") // which looks once more
	s.pass(time.Second)
	m.over = nil
	s.placed()
	s.sameInFile()
	if m.state == nil || len(m.state.Files) == 0 {
		if m.shown.Path != "" {
			s.t.Errorf("%s is shown, and nothing changed", m.shown.Path)
		}
		return
	}
	if i := slices.IndexFunc(m.state.Files, func(f changes.File) bool { return f.Path == m.shown.Path }); i < 0 || m.state.Files[i] != m.shown {
		s.t.Errorf("%s is not shown as it is now", m.shown.Path)
	}
	if n := len(m.places); n > len(m.state.Files) {
		s.t.Errorf("%d places are kept of %d files", n, len(m.state.Files))
	}
	// The pane has the file too, and not only the model.
	s.send(tea.WindowSizeMsg{Width: 200, Height: 60})
	m.over = nil
	s.want(content(m.shown, &changes.Text{}, nil).Name.String())
}

// placed fails unless every comment is where a look at all scopes finds it,
// whichever of them is on the screen.
func (s *simulation) placed() {
	s.t.Helper()
	if s.state == nil || s.state.TooMany > 0 {
		return // nothing on the screen tells of the files
	}
	items := s.m.set.List(nil)
	var nows []comment.Now
	for _, v := range viewsOf(comment.Untold(items)) {
		nows = append(nows, now(v, commentedAll(s.compared(scopeOf(v)).Files), items, s.tree))
	}
	want := s.m.set.Copy()
	p, err := comment.Follow(context.Background(), items, nows...)
	if err != nil {
		s.t.Fatal(err)
	}
	want.Move(p)
	for _, i := range items {
		if w, _ := want.Get(i.ID); w.Place.Stale != i.Place.Stale || !i.Place.Stale && w.Place.New != i.Place.New {
			s.t.Errorf("%q of %+v is at %+v, and its scope has it at %+v", i.Text, i.Code.View, i.Place, w.Place)
		}
	}
}

// saves has the file of the comments fail or be slow, or another rexiew write to
// it.
func (s *simulation) saves() string {
	// The other rexiew below can wait for a save, which needs this lock.
	set := func(err error, wait time.Duration) {
		s.notes.mu.Lock()
		defer s.notes.mu.Unlock()
		s.notes.err, s.notes.wait = err, wait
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
		f := changed(simPaths[s.rnd.IntN(len(simPaths))], simOld, simOld+"more\n")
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
	held := slices.Clone(m.held)
	draft, wrote := m.diff.Writing()
	wrote = wrote && m.diff.Changed() && strings.TrimSpace(draft.Text) != ""
	var sent map[string]bool
	if _, ok := msg.(sentMsg); ok {
		sent = s.noneTwice()
	}
	before := map[string]string{}
	for _, i := range m.set.List(nil) {
		before[i.ID] = i.Text
	}
	return func() {
		s.t.Helper()
		k, isKey := msg.(tea.KeyPressMsg)
		_, isClick := msg.(tea.MouseClickMsg)
		dropped := isKey && k.Code == tea.KeyEscape || isClick && s.cancels()
		if wrote && !m.writing() && !dropped {
			found := false
			for _, i := range m.set.List(nil) {
				found = found || i.Text == draft.Text
			}
			if !found {
				s.t.Fatalf("%q was lost by %T %v", draft.Text, msg, msg)
			}
		}
		gone := 0
		for id := range before {
			if _, ok := m.set.Get(id); !ok && !s.deleted[id] && !sent[id] {
				gone++
			}
		}
		// A key that was held can have deleted it, and the next one ended the
		// message.
		pressed := slices.ContainsFunc(held[:len(held)-min(len(m.held), len(held))], func(k heldKey) bool { return k.name == "d" })
		if gone > 1 || gone == 1 && m.message.text.String() != "comment deleted" && !pressed {
			s.t.Fatalf("%d comments are gone after %T %v", gone, msg, msg)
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
