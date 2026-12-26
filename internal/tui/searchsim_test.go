package tui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/match"
)

// TestSearchSimulation is TestSimulation with little else than searches, lines
// to go to and the editor, while the files change and the answers come late.
func TestSearchSimulation(t *testing.T) {
	t.Parallel()
	var landed, edited, searched atomic.Int64
	t.Run("seeds", func(t *testing.T) {
		for seed := range 30 * *more {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				in(t, widths[seed%3], 5+int(seed), stackedFrom(seed, 20**more), func(w *world) {
					w.rnd = rand.New(rand.NewPCG(seed, 8))
					s := simulation{world: w, rnd: rand.New(rand.NewPCG(seed, 7)), paths: simPaths, turned: map[string]map[string]string{}, files: map[string]string{}, other: comment.NewSet(time.Now),
						deleted: map[string]bool{}, sent: map[string]bool{}, quotes: map[string]bool{}, earlier: map[string]bool{}}
					for _, p := range simPaths {
						w.tree.files[p] = simOld
					}
					w.read.first, w.read.again = s.first, s.again
					w.guard = s.nothingLost
					s.change()
					w.settle()
					for range 200 {
						s.seek()
						if t.Failed() {
							t.Logf("the steps were:\n%s", strings.Join(s.log, "\n"))
							return
						}
					}
					s.lands(&landed)
					s.quiet()
					if f := w.finder(); f.now != 0 || f.most > 1 {
						t.Errorf("%d searches still run, and %d did at one time", f.now, f.most)
					}
					edited.Add(int64(len(w.desk.files)))
					searched.Add(int64(len(w.finder().searched)))
				})
			})
		}
	})
	if landed.Load() < 25 || edited.Load() < 8 || searched.Load() < 100 {
		t.Errorf("%d places were gone to, %d files edited and %d searches run: this tests little", landed.Load(), edited.Load(), searched.Load())
	}
}

// seek is a step with something to search.
func (s *simulation) seek() {
	s.t.Helper()
	one := func(of ...string) string { return of[s.rnd.IntN(len(of))] }
	x, y := s.rnd.IntN(s.m.width), s.rnd.IntN(s.m.height)
	var what string
	var msg tea.Msg
	switch n := s.rnd.IntN(110); {
	case n >= 100:
		s.asksForField()
		return
	case n < 25:
		k := one("/", "/", ":", "ctrl+f", "ctrl+f", "e", "f", "1", "2", "2", "m", "shift+tab", "c", "r", "3", "3", "n")
		what, msg = "key "+k, keyPress(k)
	case n < 45:
		w := one("same", "old", "same 1", "a.go", "b.go:7", "Same", "日本", "7", "12", "$", "nothing", "\x1b[2J", "e", "md:")
		what, msg = fmt.Sprintf("text %q", w), tea.KeyPressMsg{Code: tea.KeyExtended, Text: w}
		if n < 28 {
			msg = tea.PasteMsg{Content: w + "\n" + w}
		}
	case n < 70:
		k := one("enter", "enter", "down", "up", "tab", "pgdown", "backspace", "ctrl+u", "ctrl+w", "esc", "left")
		what, msg = "key "+k, keyPress(k)
	case n < 78:
		what, msg = fmt.Sprintf("click %d,%d", x, y), tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
		defer s.take(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	case n < 81:
		what, msg = "wheel", tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown}
	case n < 84:
		what, msg = "size", tea.WindowSizeMsg{Width: []int{20, 50, 100, 170}[s.rnd.IntN(4)], Height: 1 + s.rnd.IntN(40)}
	case n < 87:
		what = s.change()
	case n < 88:
		what = s.nextTurn()
	case n < 89:
		what = s.pull()
	case n < 90:
		s.finder().takes(time.Duration(s.rnd.IntN(200))*time.Millisecond, time.Duration(s.rnd.IntN(500))*time.Millisecond)
		what = "another speed"
	case n < 92:
		s.desk.mu.Lock()
		s.desk.run = []*handed{nil, {}}[s.rnd.IntN(2)]
		s.desk.wait = time.Duration(s.rnd.IntN(100)) * time.Millisecond
		s.desk.mu.Unlock()
		what = "another editor"
	default:
		d := time.Duration(s.rnd.IntN(400)) * time.Millisecond
		what = "wait " + d.String()
		defer s.pass(d)
	}
	s.log = append(s.log, what)
	if msg != nil {
		s.take(msg)
	}
	if s.rnd.IntN(2) == 0 {
		s.settle()
	}
	for _, l := range s.m.screen().lines {
		if strings.ContainsAny(l.Plain(), "\x1b\n\r\t") {
			s.t.Fatalf("after %s there is a control character on the screen: %q", what, l.Plain())
		}
	}
	if m := s.m; m.writing() && m.bar != nil {
		s.t.Fatalf("after %s a comment and the bar are open", what)
	}
}

// asksForField presses a key for something to write in, and types letters while
// all kinds of things happen. Each is written there or held for it: none of
// them may do what it does elsewhere, also when there is nothing to comment on.
func (s *simulation) asksForField() {
	s.t.Helper()
	s.settle() // a key before this one can have asked to quit
	m := s.m
	if m.trip.visit != nil { // it is still to go to another tab
		return
	}
	if m.over != nil || m.writing() || m.bar != nil || m.opening || len(m.held) > 0 || m.out.busy() || m.out.copying || m.out.leaving || s.quit {
		return
	}
	did := []string{[]string{"ctrl+f", ":", "/", "B", "c", "c"}[s.rnd.IntN(6)]}
	pull := m.pr.open
	asked := m.asking // stays when the key is held back
	s.take(keyPress(did[0]))
	tab, scope, edited, last := m.tab, m.view.Scope, len(s.desk.files), time.Now()
	for range 1 + s.rnd.IntN(10) {
		what := []string{"s", "S", "q", "Q", "d", "y", "r", "1", "2", "e", "c", "x"}[s.rnd.IntN(12)]
		switch n := s.rnd.IntN(10); {
		case n < 5:
			had := m.set.Len() // another rexiew writes some too, but not in here
			s.take(keyPress(what))
			last = time.Now()
			if m.set.Len() != had {
				s.t.Fatalf("after %q %s made %d comments of %d", did, what, m.set.Len(), had)
			}
		case n < 7:
			what = s.change()
		case n < 8:
			what = s.nextTurn()
		case n < 9:
			what = "all is committed"
			clear(s.files)
			s.told()
			s.tell()
		default:
			d := time.Duration(s.rnd.IntN(900)) * time.Millisecond
			what = "wait " + d.String()
			s.pass(d)
		}
		if s.rnd.IntN(2) == 0 {
			s.settle()
		}
		did = append(did, what)
		if !m.message.shown() && time.Since(last) >= messageTime {
			break // what was refused is long told
		}
		// A comment on what was said in the pull request can be in another tab, also
		// when another key was refused first.
		leaves := pull && slices.Contains(did, "c")
		if m.typesInto() == nil && !m.writing() && !m.trip.typed && len(m.held) == 0 && !m.message.drops || s.quit || m.out.busy() || m.out.copying || m.opening || m.asking != (question{}) && m.asking != asked ||
			!leaves && (m.tab != tab || m.view.Scope != scope) || len(s.desk.files) != edited {
			s.t.Fatalf("after %q nothing is there to write in, or a letter did something: held %v, quit %v, tab %v, scope %v",
				did, m.held, s.quit, m.tab, m.view.Scope)
		}
	}
	s.log = append(s.log, fmt.Sprintf("a field: %q", did))
}

// lands searches the code once nothing changes any more: what is found is what
// the files have, and enter goes to that very line.
func (s *simulation) lands(n *atomic.Int64) {
	s.t.Helper()
	s.send(tea.WindowSizeMsg{Width: 170, Height: 40})
	for range 12 {
		s.pass(30 * time.Second)
		for i := 0; s.m.over != nil || s.m.bar != nil || s.m.writing(); i++ {
			s.send(keyPress("esc"))
			if s.pass(time.Second); i > 9 { // the key can be held until a file is read
				s.t.Fatalf("it stays open:\n%s", s.text())
			}
		}
		words := []string{"same 1", "same 2", "old", "SAME", "new"}[s.rnd.IntN(5)]
		s.send(keyPress("/"))
		p, ok := s.m.over.(*searchPopup)
		if !ok {
			return // nothing was read, for one
		}
		if !p.code {
			s.send(keyPress("tab"))
		}
		s.send(keyPress("ctrl+u"), tea.PasteMsg{Content: words})
		s.pass(30 * time.Second)
		want := 0
		for _, text := range s.tree.files {
			for l := range strings.Lines(text) {
				if match.Index(l, words) >= 0 {
					want++
				}
			}
		}
		if want = min(want, searchMost); len(p.hits) != want {
			s.t.Fatalf("%d lines have %q, and %d were found", want, words, len(p.hits))
		}
		for range s.rnd.IntN(20) {
			s.send(keyPress("down"))
		}
		s.pass(time.Second)
		g, any := p.chosen()
		// The line is one of the file as it is now, which the changes can be behind of.
		behind := s.m.stack != nil || s.m.away.stack != nil
		behind = behind && any && s.m.byPath[g.path].New.Text != s.tree.files[g.path]
		s.send(keyPress("enter"))
		s.pass(30 * time.Second)
		if !any || behind || s.m.lines == nil || len(s.m.lines.Rows) == 0 {
			continue
		}
		c, _ := s.m.diff.Cursor()
		if s.m.shown.Path != g.path || s.m.here().line > g.line || c.New != 0 && c.New != g.line && !s.m.diff.Rendered() {
			s.t.Fatalf("line %d of %q was asked for, and the cursor is on %+v of %q\n%s", g.line, g.path, c, s.m.shown.Path, s.text())
		}
		n.Add(1)
	}
}
