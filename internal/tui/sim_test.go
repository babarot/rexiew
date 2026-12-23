package tui

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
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
				o.Problems = mistakes(rnd.IntN(3))
			}, func(w *world) {
				w.rnd = rand.New(rand.NewPCG(seed, 2))
				s := simulation{world: w, rnd: rnd, files: map[string]string{}, other: comment.NewSet(time.Now), deleted: map[string]bool{}}
				for _, p := range simPaths {
					w.tree.files[p] = simOld
				}
				w.guard = s.nothingLost
				for range 150 {
					s.step()
				}
				s.quiet()
			})
		})
	}
}

type simulation struct {
	deleted map[string]bool // the comments that the other rexiew deleted
	*world
	rnd   *rand.Rand
	files map[string]string // what is changed now, by path
	log   []string          // the steps, for when it fails
	state *changes.State    // the last one read
	err   error
	down  bool         // the button of the mouse
	other *comment.Set // of another rexiew
	asked bool         // a step since all was taken in can have asked to quit
}

var simPaths = []string{"a.go", "b/b.go", "b/c.md", "b/日本語の長い名前のファイル.txt", "deep/er/x\ty.go", "z\x1b[31m.go", "README.md"}

const simEnd = "old\n"

var simOld = numbered("same", 30) + simEnd

func simKeys() []string {
	keys := []string{"enter", "enter", "esc", "tab", "?", "z", "space", "c", "c", "d", "d", "shift+enter", "backspace", "ctrl+w"}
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
	case n < 40:
		keys := simKeys()
		k := keys[s.rnd.IntN(len(keys))]
		what, msg = "key "+k, keyPress(k)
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
	case n < 92:
		what = s.change()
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
		s.quit, s.asked = false, false // here the program goes on
	}
}

// change writes to a file, takes one out, or has the read fail, and has the
// reader tell of it.
func (s *simulation) change() string {
	switch s.rnd.IntN(8) {
	case 0:
		s.err = errors.New("git diff: no luck")
		s.read.answers <- changes.Update{State: s.state, Err: s.err}
		return "the read fails"
	case 1:
		s.state, s.err = &changes.State{TooMany: 30_000}, nil
		s.read.answers <- changes.Update{State: s.state, Changed: true}
		return "too many files"
	case 2:
		clear(s.files)
	case 3:
		if s.state != nil {
			s.err = nil
			s.read.answers <- changes.Update{State: s.state, Asked: true}
			return "nothing new"
		}
	default:
		for range 1 + s.rnd.IntN(3) {
			p := simPaths[s.rnd.IntN(len(simPaths))]
			if s.rnd.IntN(4) == 0 {
				delete(s.files, p)
			} else {
				s.files[p] = numbered("new", s.rnd.IntN(60)) + strings.Repeat("長い行 ", s.rnd.IntN(60)) + numbered("same", 30)
			}
		}
	}
	state := &changes.State{}
	for p, now := range s.files {
		f := changed(p, simOld, now)
		if s.rnd.IntN(6) == 0 {
			f.Skip = git.Binary
		}
		state.Files = append(state.Files, f)
	}
	slices.SortFunc(state.Files, func(a, b changes.File) int { return strings.Compare(a.Path, b.Path) })
	s.state, s.err = state, nil
	s.read.answers <- changes.Update{State: state, Changed: true}
	return fmt.Sprintf("%d files", len(state.Files))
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

// saves has the file of the comments fail or be slow, or another rexiew write to
// it.
func (s *simulation) saves() string {
	s.notes.mu.Lock()
	defer s.notes.mu.Unlock()
	switch s.rnd.IntN(6) {
	case 0:
		s.notes.err = errors.New("no room")
		return "saves fail"
	case 1:
		s.notes.err, s.notes.wait = nil, time.Duration(s.rnd.IntN(3000))*time.Millisecond
		return "saves take " + s.notes.wait.String()
	case 2:
		s.notes.err, s.notes.wait = nil, 0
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
		s.other.Save(s.other.Page(view, commented(f), rows).Start(row, row, nil), what)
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
	draft, wrote := m.diff.Writing()
	wrote = wrote && m.diff.Changed() && strings.TrimSpace(draft.Text) != ""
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
			if _, ok := m.set.Get(id); !ok && !s.deleted[id] {
				gone++
			}
		}
		if gone > 1 || gone == 1 && m.message.text.String() != "comment deleted" {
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
	if s.notes.most > 1 {
		s.t.Errorf("%d saves went on at one time", s.notes.most)
	}
}
