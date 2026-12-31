package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
)

func TestPRScreens(t *testing.T) {
	for _, tt := range []struct {
		name string
		w, h int
		keys []string
	}{
		{"pr-wide", 170, 40, nil},
		{"pr-middle", 124, 40, nil},
		{"pr-narrow", 50, 56, nil},
		{"pr-thread-wide", 170, 40, []string{"n", "n"}},
		{"pr-thread-middle", 124, 40, []string{"n", "n"}},
		{"pr-thread-narrow", 50, 40, []string{"n", "n"}},
		{"pr-check", 124, 30, []string{"f"}},
		{"pr-no-info", 124, 30, []string{"z"}},
		{"pr-end", 124, 30, []string{"n", "n", "n", "n", "n"}},
		{"pr-list-narrow", 50, 40, []string{"z"}},
		{"pr-info-below", 124, 40, []string{"p"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in(t, tt.w, tt.h, nil, func(w *world) {
				w.openPR(shopPR())
				w.keys(tt.keys...)
				golden(t, tt.name, w.text())
			})
		})
	}
}

// TestPRInfoScreens has the information unfolded on a narrow screen, and what is
// told when there is none of it, or when it could not be read.
func TestPRInfoScreens(t *testing.T) {
	for name, change := range map[string]func(*forge.PR){
		"some":   func(*forge.PR) {},
		"none":   func(pr *forge.PR) { pr.Info = forge.Info{Updated: pr.Info.Updated, Size: pr.Info.Size} },
		"unread": func(pr *forge.PR) { pr.Info, pr.Unread = forge.Info{}, []forge.Part{forge.PartInfo} },
		"partly": func(pr *forge.PR) { pr.Info.Reviewers, pr.Unread = nil, []forge.Part{forge.PartInfo} },
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 50, 30, nil, func(w *world) {
				pr := shopPR() // here, for the clock of the test
				change(pr)
				w.openPR(pr)
				w.clickOn("▸ Info")
				folded := w.text()
				w.send(tea.WindowSizeMsg{Width: 124, Height: 30})
				golden(t, "pr-info-"+name, folded+w.text())
			})
		})
	}
}

// TestPRInfoPlaces has the pane on each side with each frame, and drags the gap.
func TestPRInfoPlaces(t *testing.T) {
	for _, frame := range []string{"none", "rounded", "square"} {
		in(t, 124, 40, func(o *Options) { o.Settings.Panes.Frame = frame }, func(w *world) {
			w.openPR(shopPR())
			seen := map[string]bool{}
			for range 4 {
				w.want("Reviewers", "Add Remove to the cart")
				w.clickOn("✓ sora")
				x, y := w.at("Reviewers")
				tx, ty := w.at("▾ Description")
				seen[fmt.Sprint(x, y, tx, ty)] = true
				if h := strings.Count(w.text(), "\n"); h != 40 && h != 39 {
					t.Errorf("%s: %d rows", frame, h)
				}
				w.keys("p")
				w.settle()
			}
			if len(w.hub.opened) != 4 || len(seen) != 4 {
				t.Errorf("%s: opened %d times, at %v", frame, len(w.hub.opened), seen)
			}
		})
	}
	in(t, 124, 40, nil, func(w *world) {
		w.openPR(shopPR())
		x, y := w.at("⋮")
		was, _ := w.at("Reviewers")
		w.press(x, y)
		w.dragTo(x-10, y)
		w.send(tea.MouseReleaseMsg{X: x - 10, Y: y, Button: tea.MouseLeft})
		if now, _ := w.at("Reviewers"); now != was-10 {
			t.Errorf("the pane went from %d to %d", was, now)
		}
	})
}

// TestPRInfoSide has the info pane and the list of files each on a side of its
// own, by the settings and by the key.
func TestPRInfoSide(t *testing.T) {
	in(t, 124, 40, func(o *Options) {
		o.Settings.FileList.Position, o.Settings.PRInfo.Position = config.PositionBottom, config.PositionLeft
	}, func(w *world) {
		w.files(shop()...)
		sides := func(list, info string) {
			t.Helper()
			w.keys("1")
			if got := *w.m.side(); got != list {
				t.Errorf("the list is at the %s, want %s", got, list)
			}
			w.keys("3")
			if got := *w.m.side(); got != info {
				t.Errorf("the info pane is at the %s, want %s", got, info)
			}
		}
		w.openPR(shopPR())
		if x, _ := w.at("Reviewers"); x > 5 {
			t.Errorf("the info pane begins at column %d", x)
		}
		sides(config.PositionBottom, config.PositionLeft)
		w.keys("p")
		sides(config.PositionBottom, config.PositionTop)
		w.keys("1", "p")
		sides(config.PositionLeft, config.PositionTop)
		w.config("[file_list]\nposition = \"bottom\"\n[pr_info]\nposition = \"bottom\"\n")
		sides(config.PositionLeft, config.PositionBottom)
		w.config("[file_list]\nposition = \"top\"\n[pr_info]\nposition = \"bottom\"\n")
		sides(config.PositionTop, config.PositionBottom)
	})
}

// TestPRStates tells why there is no pull request, each in its words. That there
// is none is said only when it is known.
func TestPRStates(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		place error
		err   error
		want  []string
	}{
		{"none", nil, &forge.NoPRError{Branch: text.Const("feat"), Repositories: []text.Line{text.Const("o/shop"), text.Const("ken/shop")}}, []string{"No pull request for feat", "  Refresh  ", "r refresh", "Looked in o/shop and ken/shop."}},
		{"no-forge", forge.ErrNoForge, nil, []string{"The PR tab needs a GitHub or GitLab remote"}},
		{"no-branch", forge.ErrNoBranch, nil, []string{"No branch is checked out"}},
		{"too-many", nil, forge.ErrTooMany, []string{"Too many pull requests", "There may be one of this branch."}},
		{"not-installed", nil, &forge.ProgramError{Program: "gh"}, []string{"The PR tab needs gh", "It is not installed."}},
		{"signed-out", nil, &forge.ProgramError{Program: "glab", Fix: text.Const("glab auth login")}, []string{"The PR tab needs glab", "Run glab auth login in a shell."}},
		{"failed", nil, errors.New("gh: HTTP 502\x1b[31m"), []string{"Could not read the pull request", "HTTP 502", "rexiew keeps trying by itself."}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, width := range []int{170, 50} {
				in(t, width, 30, nil, func(w *world) {
					w.files(shop()...)
					w.hub.has(shopPR())
					w.hub.set(true, func() { w.hub.placeErr, w.hub.err = tt.place, tt.err })
					w.settle()
					w.keys("3")
					for _, s := range tt.want {
						w.want(s)
					}
					w.want("PR")
					w.wantNot("Add Remove", "Loading", "\x1b")
					if tt.name != "none" {
						w.want("try again")
						w.wantNot("No pull request", "Refresh")
					}
					w.keys("c", "enter", "n", "f", "z", "j", "l", "tab") // nothing to act on
					w.want(tt.want[0])

					w.hub.set(false, func() { w.hub.placeErr, w.hub.err = nil, nil })
					w.keys("r")
					w.want("Add Remove")
				})
			}
		})
	}
}

// TestPRRefresh presses the button that is there when the branch has no pull
// request, and is told what comes of it.
func TestPRRefresh(t *testing.T) {
	answered := func(w *world) { // git and the forge, one after the other
		for range 25 {
			w.pass(100 * time.Millisecond)
		}
	}
	for _, width := range []int{124, 50} {
		in(t, width, 30, nil, func(w *world) {
			w.files(shop()...)
			w.hub.has(shopPR())
			w.hub.set(true, func() { w.hub.err = &forge.NoPRError{Branch: text.Clean(strings.Repeat("long-", 20)).Line()} })
			w.settle()
			w.keys("3")
			w.wantNot("Looking", "still no")
			w.wait = time.Second
			w.clickOn("Refresh")
			w.want("Refresh") // it does not flicker when the answer comes at once
			w.pass(patience)
			w.want("⠋ Looking…")
			w.wantNot("Refresh")
			answered(w)
			w.want("still no pull request", "Refresh")
			w.wantNot("Looking")

			w.hub.set(false, func() { w.hub.err = nil })
			w.clickOn("Refresh")
			answered(w)
			w.want("Add Remove to the cart")
			w.wantNot("Looking", "Refresh")
		})
	}
}

// TestPRAfterPush has a pull request made a moment after the push, which leaves no
// trace here.
func TestPRAfterPush(t *testing.T) {
	in(t, 124, 30, nil, func(w *world) {
		w.files(shop()...)
		w.hub.has(shopPR())
		w.hub.set(true, func() { w.hub.err = forge.ErrNoPR })
		w.keys("3")
		w.settle()
		w.hub.set(true, func() { w.hub.at.Branch = text.Const("pushed") })
		w.settle()
		w.hub.set(false, func() { w.hub.err = nil })
		w.want("No pull request")
		w.pass(soonest)
		w.want("Add Remove to the cart")
		w.wantNot("read the PR again") // nobody asked
	})
}

// soonest is how long it takes at most to see it.
const soonest = 10 * time.Second

func TestPRLoading(t *testing.T) {
	in(t, 124, 30, func(o *Options) {
		h := newHub(func() time.Duration { return time.Second })
		h.has(shopPR())
		o.PRs = h
	}, func(w *world) {
		w.files(shop()...)
		w.keys("3")
		w.wantNot("Loading")
		w.pass(patience)
		w.want("⠋ Loading the pull request…")
		w.wantNot("try again", "No pull request")
		w.pass(spinnerGap)
		w.want("⠙ Loading the pull request…")
		for range 20 {
			w.pass(100 * time.Millisecond)
		}
		w.want("Add Remove to the cart")
		w.wantNot("Loading")
	})
}

// TestPRReads is about when the pull request is read: once at the start, when a
// ref changed or the user asks, and every minute only while it is looked at.
func TestPRReads(t *testing.T) {
	in(t, 124, 30, nil, func(w *world) {
		reads := func(what string, want int) {
			t.Helper()
			if w.hub.reads != want {
				t.Fatalf("%s it was read %d times, want %d", what, w.hub.reads, want)
			}
		}
		w.files(shop()...)
		w.hub.has(shopPR())
		w.settle()
		reads("at the start", 1)
		w.pass(10 * time.Minute)
		reads("out of sight", 1)
		w.keys("3")
		reads("on the screen", 2)
		w.pass(59 * time.Second)
		reads("before a minute", 2)
		w.pass(time.Second)
		reads("after a minute", 3)
		w.wantNot("read the PR again") // nobody asked
		w.keys("r")
		reads("when asked", 4)
		w.want("read the PR again")
		w.hub.set(true, func() {})
		w.settle()
		reads("at the same place", 4)
		w.keys("1")
		w.pass(10 * time.Minute)
		reads("out of sight again", 4)

		// Only one goes on at a time, also when it is slow and asked for often.
		w.keys("3")
		w.wait = 5 * time.Second
		w.keys("r", "r", "r")
		w.pass(time.Minute)
		if w.hub.most != 1 {
			t.Errorf("%d readings went on at a time", w.hub.most)
		}
	})
}

// TestPREnds has rexiew end while the pull request is read, and while a line is
// looked for: both are stopped, and waited for.
func TestPREnds(t *testing.T) {
	for name, keys := range map[string][]string{"reading": {"r"}, "looking for a line": {"n", "n", "enter"}} {
		in(t, 124, 30, nil, func(w *world) {
			w.openPR(shopPR())
			placed := false
			w.hub.wait = func() time.Duration {
				if name == "reading" && !placed {
					placed = true
					return 0
				}
				return time.Hour
			}
			reads := w.hub.reads
			w.keys(keys...)
			w.pass(time.Second)
			if w.hub.reads == reads && w.m.trip.visit == nil {
				t.Fatalf("%s: nothing goes on", name)
			}
			began := time.Now()
			w.m.jobs.stop()
			if d := time.Since(began); d > time.Second || w.hub.now != 0 {
				t.Errorf("%s: it took %v to end, and %d readings go on", name, d, w.hub.now)
			}
		})
	}
}

// TestPRStays keeps the last pull request when it cannot be read any more, and
// says so for as long as that is so.
func TestPRStays(t *testing.T) {
	for _, width := range []int{170, 50} {
		in(t, width, 50, nil, func(w *world) {
			w.openPR(shopPR())
			w.hub.set(false, func() { w.hub.err = errors.New("no network") })
			w.pass(time.Minute)
			w.want("Add Remove to the cart", "refresh failed: no network")
			w.pass(messageTime)
			w.wantNot("refresh failed")
			w.want("not up to date: no network", "● not up to date")
			w.keys("1")
			w.wantNot("● not up to date")
			w.keys("3")

			// A rebase leaves the branch for a while.
			w.hub.set(true, func() { w.hub.placeErr = forge.ErrNoBranch })
			w.settle()
			w.want("Add Remove to the cart", "no branch is checked out")

			w.hub.set(true, func() { w.hub.placeErr, w.hub.err = nil, nil })
			w.pass(time.Minute)
			w.want("Add Remove to the cart")
			w.wantNot("not up to date")

			// Another branch has another one, or none.
			w.hub.set(true, func() { w.hub.at.Branch, w.hub.err = text.Const("fix"), forge.ErrNoPR })
			w.settle()
			w.want("No pull request for this branch")
			w.wantNot("Add Remove")
		})
	}
}

// toThread chooses the one that is on this place.
func (w *world) toThread(name string) {
	w.t.Helper()
	for range 20 {
		if strings.Contains(w.prName(), name) {
			return
		}
		w.keys("f")
	}
	w.t.Fatalf("no item %q:\n%s", name, w.text())
}

const quoted = "> ren: This can overflow.\n>\n>   Use a wider type?\n> mika: I agree.\n\n"

func (w *world) onlyComment() comment.Item {
	w.t.Helper()
	all := w.m.set.List(nil)
	if len(all) != 1 {
		w.t.Fatalf("%d comments", len(all))
	}
	return all[0]
}

func TestQuote(t *testing.T) {
	for _, width := range []int{170, 124, 50} {
		in(t, width, 56, nil, func(w *world) {
			w.openPR(shopPR())
			w.toThread("cart.go:31")
			w.keys("c")
			w.want("> ren: This can overflow.", "> mika: I agree.", "sum += it.Price * it.Qty")
			if w.m.pr.open || w.m.tab != changesTab || !w.m.writing() {
				t.Fatalf("the comment is not begun:\n%s", w.text())
			}
			w.keys("h", "m")
			if width != 170 {
				golden(t, fmt.Sprintf("pr-quote-%d", width), w.text())
			}
			w.keys("enter")
			i := w.onlyComment()
			if i.Text != quoted+"hm" || i.Place.New != (comment.Lines{Start: 31, End: 31}) || i.Place.Path != "cart/cart.go" {
				t.Fatalf("got %q on %+v", i.Text, i.Place)
			}

			// The pull request is as it was left, and tells of the quote.
			w.keys("3")
			w.want("I agree.", "edit quote")
			if width > 80 {
				w.want("cart/cart.go:31 ─", "● 40m")
			}
			w.keys("c")
			if d, ok := w.m.diff.Writing(); !ok || d.Text != quoted+"hm" {
				t.Fatalf("it is not the same comment that is opened: %v %q", ok, d.Text)
			}
			w.keys("esc")

			// It stays when what it quotes changes or goes.
			w.hub.set(false, func() { w.hub.pr.Threads = nil })
			w.keys("3", "r")
			w.wantNot("I agree.")
			if got := w.onlyComment(); got.Text != i.Text {
				t.Errorf("the comment became %q", got.Text)
			}
		})
	}
}

// TestQuoteAlone saves a quote with nothing added to it, and drops one with esc.
func TestQuoteAlone(t *testing.T) {
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.keys("c", "esc")
		if n := w.m.set.Len(); n != 0 {
			t.Fatalf("%d comments after esc", n)
		}
		w.keys("3", "c", "enter")
		if i := w.onlyComment(); i.Text != strings.TrimRight(quoted, "\n") {
			t.Errorf("saved %q", i.Text)
		}
		// Its words go below the quote as well when they come later.
		for _, open := range []func(){func() { w.keys("3", "c") }, func() { w.keys("C", "e") }} {
			open()
			if d, ok := w.m.diff.Writing(); !ok || d.Text != quoted {
				t.Fatalf("it opens as %q", d.Text)
			}
			w.keys("enter")
			if i := w.onlyComment(); i.Text != strings.TrimRight(quoted, "\n") {
				t.Errorf("not changed, it is %q", i.Text)
			}
		}
		w.keys("3", "c", "o", "k", "enter", "3", "c")
		if d, _ := w.m.diff.Writing(); d.Text != quoted+"ok" {
			t.Errorf("with words of the user it opens as %q", d.Text)
		}
	})
}

// TestQuoteFindsTheLine is for files that were written to since the push.
func TestQuoteFindsTheLine(t *testing.T) {
	above := "// new\n// lines\n" + newCart
	change := func(w *world, now string) {
		w.tree.mu.Lock()
		w.tree.files["cart/cart.go"] = now
		w.tree.mu.Unlock()
		w.files(changed("cart/cart.go", oldCart, now))
	}
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		change(w, above)
		w.toThread("cart.go:31")
		w.keys("c", "enter")
		if i := w.onlyComment(); i.Place.New.Start != 33 {
			t.Errorf("the comment is on line %d", i.Place.New.Start)
		}
	})
	rewritten := strings.Replace(newCart, "it.Price * it.Qty", "mul(it)", 1)
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		change(w, rewritten)
		w.toThread("cart.go:31")
		w.keys("c")
		w.want("only a comment that is on a line now can be taken to the agent", "I agree.")
		if w.m.writing() || w.m.set.Len() > 0 {
			t.Error("it is on a line that is not there any more")
		}
		w.keys("enter")
		w.want("outdated: the line has changed since, so only the file is shown", "mul(it)")
	})
	// It is written to while the line is looked for, before the screen knows.
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.tree.files["cart/cart.go"] = above
		w.keys("c", "enter")
		if i := w.onlyComment(); i.Place.New.Start != 31 {
			t.Errorf("the comment is on line %d of what was on the screen", i.Place.New.Start)
		}
	})
}

// TestQuoteHoldsWhatIsTyped has the words typed too early be a part of the
// comment, and no commands when none is begun.
func TestQuoteHoldsWhatIsTyped(t *testing.T) {
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.wait = 300 * time.Millisecond
		w.keys("c", "s", "q", "1", "3", "d")
		w.pass(5 * time.Second)
		if d, ok := w.m.diff.Writing(); !ok || d.Text != quoted+"sq13d" {
			t.Fatalf("got %q", d.Text)
		}
		w.keys("esc", "3")
		w.tree.files["cart/cart.go"] = "package cart\n"
		w.keys("c", "q", "1", "y")
		w.pass(5 * time.Second)
		w.want("I agree.")
		if w.quit || len(w.copied) > 0 || !w.m.pr.open {
			t.Error("what was typed for the comment was done as commands")
		}
	})
}

// TestQuoteNeverRuns has what is typed after c do nothing when no comment comes
// of it, wherever it ends.
func TestQuoteNeverRuns(t *testing.T) {
	typed := []string{"q", "d", "d", "s", "1", "y", "S"}
	quiet := func(w *world, name string, comments int) {
		w.t.Helper()
		for range 100 { // one answer is asked for after another
			w.pass(200 * time.Millisecond)
		}
		if w.quit || len(w.copied) > 0 || len(w.rex.got()) > 0 || w.m.set.Len() != comments || w.m.over != nil || len(w.m.held) > 0 || w.m.writing() {
			t.Errorf("%s: what was typed was done: quit %v, %d comments, over %T, held %v\n%s", name, w.quit, w.m.set.Len(), w.m.over, w.m.held, w.text())
		}
	}
	rewritten := strings.Replace(newCart, "it.Price * it.Qty", "mul(it)", 1)
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.keys("1")
		w.writes("Total()", "mine")
		// The file has the line, and the screen a version that does not.
		w.files(changed("cart/cart.go", oldCart, rewritten))
		w.keys("3")
		w.toThread("cart.go:31")
		w.wait = 300 * time.Millisecond
		w.keys(append([]string{"c"}, typed...)...)
		quiet(w, "lost on the second look", 1)
		w.want("mul(it)")
	})
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.keys("c", "enter")
		w.writes("Total()", "mine")
		w.clickOn("branch")
		w.keys("3")
		w.keys(append([]string{"c"}, typed...)...)
		for _, i := range w.m.set.List(nil) {
			if i.Quote != "" {
				w.m.set.Delete(i.ID)
			}
		}
		w.files(shop()...)
		quiet(w, "deleted before it opened again", 1)
	})
	// The changes never come: the keys work again after a while.
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.keys("c", "enter")
		w.clickOn("branch")
		w.keys("3")
		w.keys(append([]string{"c"}, typed...)...)
		w.pass(visitLimit)
		w.want("the lines of this comment could not be shown in time")
		quiet(w, "never shown", 1)
	})
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.keys("c", "enter")
		w.clickOn("branch")
		w.keys("3")
		w.keys(append([]string{"c"}, typed...)...)
		if !w.m.trip.typed {
			t.Fatal("it is not waited for")
		}
		w.files(shop()...)
		if d, ok := w.m.diff.Writing(); !ok || d.Text != quoted+strings.Join(typed, "") {
			t.Errorf("opened again it is %q, %v:\n%s", d.Text, ok, w.text())
		}
	})
}

// TestQuoteOpensInFiles has a comment opened again whose file has no changes any
// more. What was typed goes along to the Files tab.
func TestQuoteOpensInFiles(t *testing.T) {
	in(t, 124, 50, nil, func(w *world) {
		w.whole(shop()...)
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.keys("c", "enter")
		w.clickOn("branch")
		w.keys("3", "c", "q", "1", "d")
		w.files(changed("go.mod", "a\n", "b\n"))
		for range 20 {
			w.pass(200 * time.Millisecond)
		}
		if d, ok := w.m.diff.Writing(); !ok || d.Text != quoted+"q1d" || w.m.tab != filesTab {
			t.Errorf("it is open: %v, with %q\n%s", ok, d.Text, w.text())
		}
	})
}

// TestQuoteWithOtherLineEnds has a working tree with \r\n, as Git writes it on
// some systems, and a commit without.
func TestQuoteWithOtherLineEnds(t *testing.T) {
	for _, screen := range []string{newCart, strings.ReplaceAll(newCart, "\n", "\r\n")} {
		in(t, 124, 50, nil, func(w *world) {
			w.openPR(shopPR())
			w.tree.mu.Lock()
			w.tree.files["cart/cart.go"] = strings.ReplaceAll(newCart, "\n", "\r\n")
			w.tree.mu.Unlock()
			w.files(changed("cart/cart.go", oldCart, screen))
			w.toThread("cart.go:31")
			w.keys("c")
			if d, ok := w.m.diff.Writing(); !ok || d.Text != quoted {
				t.Fatalf("no comment is begun:\n%s", w.text())
			}
			w.keys("enter")
			if i := w.onlyComment(); i.Place.New != (comment.Lines{Start: 31, End: 31}) {
				t.Errorf("it is on %+v", i.Place)
			}
		})
	}
}

// TestJump goes from threads to their lines.
func TestJump(t *testing.T) {
	thread := func(path string, line int, change func(*forge.Thread)) *forge.PR {
		pr := shopPR()
		th := forge.Thread{Path: forge.ParsePath(path), Start: line, Line: line, Comments: []forge.Comment{saidBy("ren", 1, "Look here.", "#x")}}
		if change != nil {
			change(&th)
		}
		pr.Threads = []forge.Thread{th}
		return pr
	}
	for _, tt := range []struct {
		name       string
		pr         func() *forge.PR
		tab        tab
		open       bool // the PR stays
		cursor     string
		say, quote string
	}{
		{"changed", func() *forge.PR { return thread("cart/cart.go", 31, nil) }, changesTab, false, "sum += it.Price * it.Qty", "", ""},
		{"not changed", func() *forge.PR { return thread("plain.txt", 4, nil) }, filesTab, false, "plain 4", "", ""},
		{"whole file", func() *forge.PR { return thread("cart/cart.go", 0, nil) }, changesTab, false, "", "the comment is on the whole file", "only a comment that is on a line now"},
		{"outdated", func() *forge.PR {
			return thread("cart/cart.go", 9, func(t *forge.Thread) { t.Outdated = true })
		}, changesTab, false, "", "outdated: the line has changed since", "only a comment that is on a line now"},
		{"removed", func() *forge.PR {
			return thread("cart/cart.go", 9, func(t *forge.Thread) { t.Removed = true })
		}, changesTab, false, "", "on a removed line, so only the file is shown", "only a comment that is on a line now"},
		{"gone", func() *forge.PR { return thread("gone.txt", 2, nil) }, changesTab, true, "", "gone.txt is not there any more", "gone.txt is not there any more"},
		{"out of the repository", func() *forge.PR { return thread("../../etc/passwd", 2, nil) }, changesTab, true, "", "not one of this repository", "only a comment that is on a line now"},
		{"not fetched", func() *forge.PR {
			pr := thread("cart/cart.go", 31, nil)
			pr.HeadHere = false
			return pr
		}, changesTab, false, "sum += it.Price * it.Qty", "the line may be off", "fetch them"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in(t, 170, 50, nil, func(w *world) {
				w.openPR(tt.pr())
				w.keys("n")
				w.want("Look here.")
				if tt.quote != "" {
					w.keys("c")
					w.want(tt.quote)
					if w.m.writing() || !w.m.pr.open {
						t.Fatal("it is quoted")
					}
				}
				w.keys("enter")
				if w.m.pr.open != tt.open || w.m.tab != tt.tab {
					t.Fatalf("PR %v, tab %v:\n%s", w.m.pr.open, w.m.tab, w.text())
				}
				if tt.say != "" {
					w.want(tt.say)
				}
				if tt.cursor != "" && !strings.Contains(w.cursorLine(), tt.cursor) {
					t.Errorf("the cursor is on %q:\n%s", w.cursorLine(), w.text())
				}
				w.keys("3")
				w.want("Look here.")
			})
		})
	}
}

// TestJumpToAFileWithNoLines is for one that is binary now.
func TestJumpToAFileWithNoLines(t *testing.T) {
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.tree.skip = func(string, string) git.Skip { return git.Binary }
		w.toThread("cart.go:31")
		w.keys("c")
		w.want("only a comment that is on a line now")
		w.keys("enter")
		w.want("the line cannot be told, so only the file is shown")
	})
}

// TestPRKeepsTheOtherTabs goes over the PR from one tab to another, with the line
// as without it.
func TestPRKeepsTheOtherTabs(t *testing.T) {
	in(t, 170, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.keys("1", "f", "j", "j", "j")
		at := w.m.here()
		w.keys("3", "j", "tab", "j", "2")
		w.settle()
		if got := w.m.here(); got != at || w.m.tab != filesTab {
			t.Errorf("Files is at %+v, and Changes was at %+v", got, at)
		}
		w.keys("3", "1")
		if got := w.m.here(); got != at || w.m.tab != changesTab {
			t.Errorf("Changes is at %+v, and was at %+v", got, at)
		}
	})
}

func TestPRKeys(t *testing.T) {
	in(t, 170, 50, nil, func(w *world) {
		w.openPR(shopPR())
		for k, says := range map[string]string{
			"e": "that key is for the lines", "d": "that key is for the lines", "]": "that key is for the lines", "v": "that key is for the lines",
			"|": "that key is for the lines", "w": "that key is for the lines", "m": "that key is for the lines",
			"shift+tab": "the PR sets what it compares with", "B": "the PR sets what it compares with", "G": "the PR sets its commits",
			"ctrl+f": "nothing to find here", ":": "no lines here", "F": "the first one", "N": "no comment above",
			"c": "only a comment that is on a line now", "C": "no comments yet",
		} {
			w.keys("tab", k) // which goes nowhere
			w.want(says)
			if !w.m.pr.open {
				t.Fatalf("%s leaves the PR", k)
			}
		}
		w.pass(messageTime) // some of the words drop what is typed while they are there
		for range 12 {
			w.keys("n")
		}
		w.want("no comment below", "Is this file still true?")
		w.keys("f", "f")
		w.want("the last one", "2 resolved"[1:])
	})
}

func TestPRBrowser(t *testing.T) {
	in(t, 170, 50, nil, func(w *world) {
		w.files(shop()...)
		w.keys("o")
		w.want("no PR to open: The PR tab needs a GitHub")
		w.openPR(shopPR())
		w.keys("o", "f", "o", "n", "n", "o")
		w.clickOn("#42 Add")
		w.keys("1", "o")
		want := []string{"", "/checks/lint", "#r1", "", ""}
		if len(w.hub.opened) != len(want) {
			t.Fatalf("opened %q", w.hub.opened)
		}
		for i, u := range w.hub.opened {
			if u != "https://github.com/o/shop/pull/42"+want[i] {
				t.Errorf("opened %q, want %q", u, want[i])
			}
		}
		w.want("opened the PR in the browser")
		w.hub.fails = errors.New("xdg-open is not installed")
		w.keys("o")
		w.want("could not open the browser: xdg-open is not installed")
	})
}

func TestPRMouse(t *testing.T) {
	in(t, 170, 60, nil, func(w *world) {
		w.openPR(shopPR())
		w.clickOn("1 resolved")
		w.want("cart_test.go:3-5")
		w.clickOn("Checks (5)")
		w.wantNot("e2e")
		w.m.pr.pane.Body().Down(-1000)
		w.clickOn("How it was tested")
		w.want("By hand, with an empty cart.")
		w.clickOn("How it was tested")
		w.wantNot("By hand, with an empty cart.")

		// The second press on a comment goes to its line, when it comes soon.
		x, y := w.at("Is this file still true?")
		w.click(x, y)
		w.pass(time.Second)
		w.click(x, y)
		if !w.m.pr.open || w.prName() != "README.md" {
			t.Fatalf("PR %v, and %s is chosen", w.m.pr.open, w.prName())
		}
		w.click(x, y)
		if w.m.pr.open || !strings.Contains(w.m.shown.Path, "README.md") {
			t.Errorf("a double click does not go to the file:\n%s", w.text())
		}
		w.keys("3")
		w.want("Is this file still true?")
		w.clickOn("jump")
		w.atLine("cart/cart.go", 31)
	})
	// On a narrow screen the list is a popup, where the second tap chooses.
	in(t, 50, 40, nil, func(w *world) {
		w.openPR(shopPR())
		w.clickOn("PR    ›") // goes to the next tab
		w.want("‹ 1/3 Changes ›")
		w.keys("3", "z")
		w.want("PR #42")
		w.clickOn("aoi")
		w.want("tap again to open")
		w.pass(tapTime)
		w.wantNot("tap again")
		w.clickOn("aoi")
		w.clickOn("aoi")
		w.want("日本語でもよいですか。")
		w.wantNot("PR #42")

		// The text is that of the whole.
		w.m.pr.pane.Body().Down(-1000)
		w.want("Add Remove to the cart", "▾ Comments (6)")
		w.m.pr.pane.Body().Down(4)
		w.clickOn("quote")
		if w.m.pr.open {
			t.Errorf("quote stays in the PR:\n%s", w.text())
		}
		w.want("> ren: This can overflow.")
		w.keys("esc", "3")
		w.clickOn("browser")
		w.clickOn("jump")
		if w.m.pr.open || len(w.hub.opened) != 1 || w.hub.opened[0] != "https://github.com/o/shop/pull/42#review" {
			t.Errorf("opened %q:\n%s", w.hub.opened, w.text())
		}
	})
}

// TestPRInfo has the pane beside the text take presses and no keys.
func TestPRInfo(t *testing.T) {
	in(t, 124, 40, nil, func(w *world) {
		scoped(w)
		w.openPR(shopPR())
		w.want("╭ info ─", "Reviewers", "shop/web", "needs docs", "due ", "#38 Items cannot", "5 files  +84 -12", "z info pane")
		w.wantNot("tab ")
		before := w.text()
		w.keys("tab")
		if w.text() != before {
			t.Errorf("tab does something:\n%s", w.text())
		}
		for _, s := range []string{"✓ sora", "v1.2", "#38 Items"} {
			w.clickOn(s)
		}
		want := []string{"https://github.com/sora", "https://github.com/o/shop/milestone/3", "https://github.com/o/shop/issues/38"}
		if !slices.Equal(w.hub.opened, want) {
			t.Errorf("opened %q", w.hub.opened)
		}
		w.want("opened the issue in the browser")
		w.clickOn("updated 30m ago")
		w.clickOn("feature")
		if len(w.hub.opened) != 3 || !w.m.pr.open {
			t.Errorf("opened %q, PR %v", w.hub.opened, w.m.pr.open)
		}

		w.keys("n", "n")
		w.keys("z")
		w.wantNot("Reviewers")
		w.want("I agree.")
		w.keys("z")
		w.want("Reviewers")

		// How much is changed is to be seen in Changes, whatever was there before.
		for _, below := range []string{"1", "2"} {
			w.keys(below, "3")
			w.clickOn("5 files")
			if w.m.pr.open || w.m.tab != changesTab || w.m.view.Scope != comment.Branch {
				t.Fatalf("over %s it goes to tab %v, scope %v, PR %v", below, w.m.tab, w.m.view.Scope, w.m.pr.open)
			}
			w.keys("shift+tab", "shift+tab")
		}
	})
	// The same is in the text of a narrow screen, folded.
	in(t, 50, 40, nil, func(w *world) {
		w.openPR(shopPR())
		w.want("✗1 ✓1 3 labels")
		w.wantNot("sora")
		w.clickOn("▸ Info")
		w.want("reviewers  ✗ mika changes", "changes    5 files  +84 -12")
		w.clickOn("#38")
		if !slices.Equal(w.hub.opened, []string{"https://github.com/o/shop/issues/38"}) {
			t.Errorf("opened %q", w.hub.opened)
		}
		w.clickOn("5 files")
		if w.m.pr.open || w.m.view.Scope != comment.Branch && !w.m.toBranch {
			t.Errorf("it goes to scope %v, PR %v", w.m.view.Scope, w.m.pr.open)
		}
	})
}

// TestPRCopies drags over the text of a comment, with the wheel and over its edge.
func TestPRCopies(t *testing.T) {
	in(t, 124, 40, nil, func(w *world) {
		w.openPR(shopPR())
		x, y := w.at("This can overflow.")
		w.press(x+5, y)
		w.dragTo(x+7, y)
		w.send(tea.MouseReleaseMsg{X: x + 7, Y: y, Button: tea.MouseLeft})
		if len(w.copied) != 1 || w.copied[0] != "can" {
			t.Fatalf("copied %q", w.copied)
		}
		w.want("copied 3 chars", "This can overflow.")
		if w.prName() != "cart.go:31" {
			t.Errorf("%s is chosen", w.prName())
		}

		// A click copies nothing, and the second one shows the rest of a long one.
		pr := shopPR()
		pr.Comments[0].Body = messageOf(strings.ReplaceAll(numbered("word", 30), "\n", "\n\n"))
		w.hub.set(false, func() { w.hub.pr = pr })
		w.keys("r")
		w.toThread("aoi")
		w.pass(time.Second)
		w.clickOn("word 1")
		w.want("word 9")
		if len(w.copied) != 1 {
			t.Errorf("copied %q", w.copied)
		}

		// What was chosen goes on when the text is scrolled under the mouse.
		x, y = w.at("word 1")
		w.press(x, y)
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
		w.dragTo(x+5, y)
		w.send(tea.MouseReleaseMsg{X: x + 5, Y: y, Button: tea.MouseLeft})
		if len(w.copied) != 2 || !strings.HasPrefix(w.copied[1], "word 1\n") || !strings.Contains(w.copied[1], "word 2") {
			t.Errorf("copied %q", w.copied)
		}
	})
}

// TestKeysApart has a rule above the rows of keys on a narrow screen, in every tab
// and also below a message, and none on a wide or a low one. They are on the same
// ground as the rest.
func TestKeysApart(t *testing.T) {
	for _, at := range []struct {
		width, height int
		ruled         bool
	}{{50, 40, true}, {50, leastRuled, true}, {50, leastRuled - 1, false}, {124, 40, false}} {
		in(t, at.width, at.height, nil, func(w *world) {
			w.openPR(shopPR())
			joint := strings.NewReplacer("┴", "─")                     // of the file bar above it
			for _, key := range []string{"1", "2", "3", "shift+tab"} { // the last one only has a message
				w.keys(key)
				l, lines := w.m.layout(), w.m.screen().lines
				keys := lines[len(lines)-l.keys:]
				if ruled := joint.Replace(keys[0].Plain()) == strings.Repeat("─", at.width); ruled != at.ruled {
					t.Errorf("%dx%d after %s: ruled is %v:\n%s", at.width, at.height, key, ruled, w.text())
				}
				for _, row := range keys {
					for _, r := range row.Runs() {
						if r.Ground != w.m.theme.Plain.Ground {
							t.Errorf("%q after %s has a ground of its own", r.Text, key)
						}
					}
				}
			}
		})
	}
}

func TestPRWheel(t *testing.T) {
	in(t, 124, 20, nil, func(w *world) {
		pr := shopPR()
		pr.Body = messageOf(strings.ReplaceAll(numbered("word", 60), "\n", "\n\n"))
		w.openPR(pr)
		w.send(tea.MouseWheelMsg{X: 20, Y: 10, Button: tea.MouseWheelDown}, tea.MouseWheelMsg{X: 20, Y: 10, Button: tea.MouseWheelDown})
		w.wantNot("● open  feat")
		w.want("Reviewers")
		x, y := w.at("│ word")
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
		before := w.text()
		_, y = w.at("│ word")

		// It stays there when the pull request is read again, with one line more
		// above what is read.
		w.hub.set(false, func() { pr.Merge = forge.MergeClean })
		w.pass(time.Minute)
		_, now := w.at("│ word")
		if now != y || strings.Split(before, "\n")[y][:80] != strings.Split(w.text(), "\n")[y][:80] {
			t.Errorf("the text moved:\n%s\n%s", before, w.text())
		}
	})
}

// TestPRSizes draws the tab at every small size, and some large ones.
func TestPRSizes(t *testing.T) {
	for _, frame := range []string{config.FrameRounded, config.FrameNone} {
		for _, position := range []string{config.PositionRight, config.PositionLeft, config.PositionTop, config.PositionBottom} {
			t.Run(frame+" "+position, func(t *testing.T) {
				t.Parallel()
				in(t, 1, 1, func(o *Options) { o.Settings.Panes.Frame, o.Settings.PRInfo.Position = frame, position }, func(w *world) {
					w.openPR(shopPR())
					for _, width := range []int{1, 2, 4, 20, 50, 71, 72, 80, 170} {
						for _, height := range []int{0, 1, 2, 3, 4, 6, 9, 24} {
							w.send(tea.WindowSizeMsg{Width: width, Height: height})
							w.keys("f", "tab", "j", "l", "z", "j", "z", "tab", "p", "k", "enter", "3")
						}
					}
				})
			})
		}
	}
}

// TestPRWithoutChanges has the tab work when there is nothing else.
func TestPRWithoutChanges(t *testing.T) {
	in(t, 124, 40, nil, func(w *world) {
		w.hub.has(shopPR())
		w.settle()
		w.keys("3") // while the changes are read
		w.want("Add Remove to the cart")
		w.keys("f")
		w.want("✗ lint in ci")
		if w.prName() != "lint" {
			t.Errorf("%s is chosen", w.prName())
		}
		w.keys("F")
		w.read.answers <- changes.Update{State: &changes.State{}, Changed: true}
		w.settle()
		w.want("Add Remove to the cart")
		w.keys("1")
		w.want("No uncommitted changes")
		w.keys("3", "2", "3")
		w.want("Add Remove to the cart")
	})
}

// TestPRFoldsByKeys reads what is folded from the start without the mouse. What
// the chosen item has folded opens first.
func TestPRFoldsByKeys(t *testing.T) {
	t.Parallel()
	in(t, 170, 60, nil, func(w *world) {
		w.openPR(shopPR())
		w.wantNot("✓ build", "By hand,")
		w.keys("l")
		w.want("By hand,")
		w.wantNot("✓ build")
		w.keys("l")
		w.want("✓ build", "all folds are open")
		w.keys("N", "n", "n", "n", "n", "n", "n", "n")
		w.want("Name the cases.")
		w.keys("h")
		w.want("▸ 1 resolved", "folded again")
		w.wantNot("Name the cases.")
	})
}

// TestNarrowHeader has a blank between the scope and the name of the tab as long
// as there is room for it, and the name in one place in every scope.
func TestNarrowHeader(t *testing.T) {
	for width := 20; width <= 50; width++ {
		in(t, width, 30, nil, func(w *world) {
			w.files(shop()...)
			row := func() (string, int) {
				l := w.m.screen().lines[0].Plain()
				before, _, ok := strings.Cut(l, "‹ 1/3 Changes ›")
				if !ok {
					t.Fatalf("%d: %q", width, l)
				}
				return l, utf8.RuneCountInString(before)
			}
			first, at := row()
			if width >= 28 && !strings.Contains(first, " uncommitted ") {
				t.Errorf("%d: %q", width, first)
			}
			w.keys("shift+tab")
			if l, now := row(); now != at {
				t.Errorf("%d: the name goes from %q to %q", width, first, l)
			}
		})
	}
}
