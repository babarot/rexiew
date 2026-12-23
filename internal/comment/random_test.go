package comment

import (
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

// wish is the last thing a user did with a comment. Its text is empty for a
// delete.
type wish struct {
	n    int
	text string
}

// pane is a rexiew, with what its user did and saw.
type pane struct {
	st  *Store
	set *Set
	// saves are those that have begun and not reached the file, and answers
	// the Results that were not taken in.
	saves   []pending
	answers []Result
	draft   *Draft

	n      int
	wishes map[string]wish
	landed map[string]int             // the number of the last wish that is in the file
	seen   map[string]map[string]bool // the texts of each comment that were on the screen
}

type pending struct {
	changes Changes
	wishes  map[string]wish
}

func (p *pane) wish(id, text string) {
	p.n++
	p.wishes[id] = wish{p.n, text}
}

// look notes what is on the screen, which has to be what the user did last as
// long as that is not saved.
func (p *pane) look(t *testing.T) {
	t.Helper()
	for _, i := range p.set.List(nil) {
		if p.seen[i.ID] == nil {
			p.seen[i.ID] = map[string]bool{}
		}
		p.seen[i.ID][i.Text] = true
	}
	for id, w := range p.wishes {
		if i, _ := p.set.Get(id); w.n > p.landed[id] && i.Text != w.text {
			t.Fatalf("the user wrote %q, and sees %q", w.text, i.Text)
		}
	}
}

// land is what a save does to the file: what the user wrote goes in, and what
// the user deleted goes out, unless it has a text the user never saw.
func (p *pane) land(file map[string]string, wishes map[string]wish) {
	for id, w := range wishes {
		if w.n <= p.landed[id] {
			continue
		}
		p.landed[id] = w.n
		if w.text != "" {
			file[id] = w.text
		} else if p.seen[id][file[id]] {
			delete(file, id)
		}
	}
}

func (p *pane) save(t *testing.T, s pending, file map[string]string, fail string) {
	t.Helper()
	p.st.step = func(name string) error {
		if name == fail {
			return syscall.ENOSPC
		}
		return nil
	}
	r, err := p.st.Save(t.Context(), s.changes)
	if err == nil {
		p.land(file, s.wishes)
	} else if fail == "" {
		t.Fatal(err)
	}
	p.answers = append(p.answers, r)
}

func (p *pane) begin() {
	if c, ok := p.set.Unsaved(); ok {
		p.saves = append(p.saves, pending{c, maps.Clone(p.wishes)})
	}
}

func (p *pane) take(n int) {
	p.set.Take(p.answers[n])
	p.answers = slices.Delete(p.answers, n, n+1)
}

// TestRandomPanes has two rexiew on one file do anything in any order: write,
// rewrite and delete, with saves that fail, are late or overtake each other,
// and answers that do.
func TestRandomPanes(t *testing.T) {
	const parts, seeds = 8, 500
	for part := range int64(parts) {
		t.Run(fmt.Sprint(part), func(t *testing.T) {
			t.Parallel()
			for seed := part; seed < seeds; seed += parts {
				randomPanes(t, seed)
			}
		})
	}
}

func randomPanes(t *testing.T, seed int64) {
	t.Helper()
	dir := t.TempDir()
	r := rand.New(rand.NewSource(seed))
	const worktree = "/shop"
	file := map[string]string{}
	var panes []*pane
	for range 2 {
		st := Open(dir, worktree)
		st.sync = func(*os.File) error { return nil }
		panes = append(panes, &pane{st: st, set: NewSet(clock()),
			wishes: map[string]wish{}, landed: map[string]int{}, seen: map[string]map[string]bool{}})
	}
	words := 0
	word := func() string { words++; return fmt.Sprint("text ", words) }
	by := map[string]map[int]bool{} // who did something with each comment
	var done []string
	touched := func(who int, id, what string) {
		if by[id] == nil {
			by[id] = map[int]bool{}
		}
		by[id][who] = true
		done = append(done, fmt.Sprintf("%d %s %.4s", who, what, id))
	}
	for range 5 + r.Intn(40) {
		who := r.Intn(2)
		p := panes[who]
		items := p.set.List(nil)
		var it Item
		if len(items) > 0 {
			it = items[r.Intn(len(items))]
		}
		switch what := r.Intn(12); {
		case what == 0 || what < 5 && it.ID == "":
			text := word()
			it := add(p.set, "cart.go", 1+r.Intn(5), text)
			p.wish(it.ID, text)
			touched(who, it.ID, "adds "+text)
		case what == 1:
			d, _ := p.set.Edit(it.ID)
			p.draft = &d
		case what == 2:
			d, _ := p.set.Edit(it.ID)
			if p.draft != nil { // begun some time ago
				d, p.draft = *p.draft, nil
			}
			text := word()
			p.set.Save(d, text)
			p.wish(d.ID, text)
			touched(who, d.ID, "writes "+text)
		case what == 3 || what == 4:
			p.set.Delete(it.ID)
			p.wish(it.ID, "")
			touched(who, it.ID, "deletes")
		case what == 5 && r.Intn(4) == 0:
			p.set.Clear()
			for _, i := range items {
				p.wish(i.ID, "")
				touched(who, i.ID, "clears")
			}
		case what <= 7:
			p.begin()
			done = append(done, fmt.Sprint(who, " begins a save"))
		case what == 8 && len(p.saves) > 0:
			n := r.Intn(len(p.saves))
			fail := []string{"", "", "create", "rename", "remove"}[r.Intn(5)]
			p.save(t, p.saves[n], file, fail)
			done = append(done, fmt.Sprintf("%d saves the one begun as %d, failing at %q", who, n, fail))
			if r.Intn(4) > 0 {
				p.saves = slices.Delete(p.saves, n, n+1)
			}
		case what == 9:
			res, err := p.st.Load(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			p.answers = append(p.answers, res)
			done = append(done, fmt.Sprint(who, " reads"))
		case len(p.answers) > 0:
			n := r.Intn(len(p.answers))
			p.take(n)
			done = append(done, fmt.Sprintf("%d takes answer %d", who, n))
		}
		p.look(t)
	}
	// Both save until there is nothing new.
	for range 4 {
		for _, p := range panes {
			for len(p.answers) > 0 {
				p.take(r.Intn(len(p.answers)))
			}
			p.look(t)
			c, _ := p.set.Unsaved()
			p.save(t, pending{c, maps.Clone(p.wishes)}, file, "")
			p.take(0)
			p.look(t)
		}
	}
	for who, p := range append(panes, &pane{set: load(t, Open(dir, worktree))}) {
		got := map[string]string{}
		for _, i := range p.set.List(nil) {
			got[i.ID] = i.Text
		}
		if !maps.Equal(got, file) {
			t.Fatalf("seed %d: pane %d has %v, want %v\n%q", seed, who, got, file, done)
		}
		if _, ok := p.set.Unsaved(); ok {
			t.Fatalf("seed %d: pane %d has something left to save", seed, who)
		}
	}
	// Where only one of them was at a comment, there is no doubt.
	for id, whos := range by {
		for who := range whos {
			if want := panes[who].wishes[id].text; len(whos) == 1 && file[id] != want {
				t.Fatalf("seed %d: %.4s is %q, want %q\n%q", seed, id, file[id], want, done)
			}
		}
	}
}

// TestDeleteAfterRewrite deletes a comment whose rewrite is still being saved,
// in every order.
func TestDeleteAfterRewrite(t *testing.T) {
	// w and d are the saves of the rewrite and of the delete, and W and D the
	// answers to them being taken in. x is a save that fails.
	for _, order := range []string{"wdWD", "wdDW", "dwDW", "dwWD", "wWdD", "dDwW", "dD", "xdD", "wdD", "dxD"} {
		st, set := Open(t.TempDir(), "/shop"), NewSet(clock())
		it := add(set, "cart.go", 1, "one")
		save(t, set, st)
		d, _ := set.Edit(it.ID)
		set.Save(d, "uno")
		changes := map[rune]Changes{}
		changes['w'], _ = set.Unsaved()
		changes['x'] = changes['w']
		set.Delete(it.ID)
		changes['d'], _ = set.Unsaved()
		answers := map[rune]Result{}
		for _, step := range order {
			switch step {
			case 'w', 'd', 'x':
				st.step = func(name string) error {
					if step == 'x' && name != "done" {
						return syscall.EIO
					}
					return nil
				}
				answers[step-'a'+'A'], _ = st.Save(t.Context(), changes[step])
			default:
				set.Take(answers[step])
			}
			if set.Len() != 0 {
				t.Errorf("%s: at %c it is back", order, step)
			}
		}
		if _, ok := set.Unsaved(); ok || load(t, Open(filepath.Dir(st.dir), "/shop")).Len() != 0 {
			t.Errorf("%s: it is not deleted, left to save %v", order, ok)
		}
	}
}

// TestTwoSets has two Sets on one Store, which number their changes alike.
func TestTwoSets(t *testing.T) {
	st, a, b := Open(t.TempDir(), "/shop"), NewSet(clock()), NewSet(clock())
	it := add(a, "cart.go", 1, "one")
	save(t, a, st)
	save(t, b, st)
	for _, s := range []*Set{b, a, b} {
		d, _ := s.Edit(it.ID)
		text := d.Text + "!"
		s.Save(d, text)
		if r := save(t, s, st); r.comments[0].Text != text {
			t.Errorf("%q was saved as %q", text, r.comments[0].Text)
		}
		save(t, a, st)
		save(t, b, st)
	}
}
