package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/release"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// newer has another pane have found a release, and this one get to know of it.
func (w *world) newer(version string) {
	w.t.Helper()
	w.shelf.known(version)
	w.send(tea.FocusMsg{})
}

// restart has another pane run a newer version, in the same way.
func (w *world) restart(version string) {
	w.t.Helper()
	w.shelf.installed(version)
	w.send(tea.FocusMsg{})
}

// flat is the screen as one line, without what is only drawn.
func (w *world) flat() string {
	return strings.Join(strings.FieldsFunc(w.text(), func(r rune) bool { return r == ' ' || r == '\n' || r == '│' }), " ")
}

func (w *world) wantFlat(texts ...string) {
	w.t.Helper()
	for _, s := range texts {
		if !strings.Contains(w.flat(), s) {
			w.t.Fatalf("no %q on the screen:\n%s", s, w.text())
		}
	}
}

var sizes = [][2]int{{170, 40}, {124, 40}, {50, 56}}

func forSizes(t *testing.T, change func(*Options), f func(w *world)) {
	t.Helper()
	for _, s := range sizes {
		in(t, s[0], s[1], change, func(w *world) {
			w.files(shop()...)
			f(w)
		})
	}
}

func TestWhatsNew(t *testing.T) {
	t.Parallel()
	forSizes(t, nil, func(w *world) {
		w.keys("w") // wraps in the pane
		w.wantNot("What's new")
		w.keys("?")
		w.want("rexiew v0.1.0", "w what's new")
		w.wantNot("is out")
		w.keys("j", "j")
		list := w.text()
		w.keys("w")
		w.want("What's new", "New Features", "(#58)", "v0.2.0  2026-12-20", "v0.1.0  2026-12-02  installed", "esc back")
		w.wantNot("this list", "z fold", "Reading")
		w.keys("z", "enter", "w", "c")
		w.want("What's new")
		w.keys("esc")
		if w.text() != list {
			w.t.Errorf("esc does not go back to where one was:\n%s", w.text())
		}
		for _, k := range []string{"q", "?"} {
			w.keys("w")
			w.want("What's new")
			w.keys(k)
			if w.m.over != nil {
				w.t.Errorf("%s leaves %T open", k, w.m.over)
			}
			w.keys("?")
		}
		w.keys("esc")
		w.keys("?")
		w.clickOn("what's new")
		w.want("What's new", "New Features")
		w.click(0, 0) // outside
		if w.m.over != nil || w.quit {
			w.t.Errorf("a press outside leaves %T open, quit %v", w.m.over, w.quit)
		}
	})
}

func TestWhatsNewScrolls(t *testing.T) {
	in(t, 100, 12, nil, func(w *world) {
		w.files(shop()...)
		w.keys("?", "w")
		first := func() string { return strings.Split(w.text(), "\n")[2] }
		was := first()
		w.keys("j", "k")
		if first() != was {
			t.Errorf("down and up is %q", first())
		}
		for _, k := range [][2]string{{"j", "k"}, {"space", "pgup"}, {"pgdown", "pgup"}, {"ctrl+d", "ctrl+u"}, {"down", "up"}} {
			w.keys(k[0])
			if first() == was {
				t.Errorf("%s does not scroll", k[0])
			}
			w.keys(k[1])
			if first() != was {
				t.Errorf("%s does not scroll back", k[1])
			}
		}
		w.send(tea.MouseWheelMsg{X: 40, Y: 5, Button: tea.MouseWheelDown})
		if first() == was {
			t.Error("the wheel does not scroll")
		}
		w.send(tea.MouseWheelMsg{X: 40, Y: 5, Button: tea.MouseWheelUp})
		// The scrollbar follows the mouse.
		bar := w.m.screen().places[slices.IndexFunc(w.m.screen().places, func(p draw.Place) bool { return p.W == 1 && p.H > 3 && p.X > 50 })]
		w.send(mouseDown(bar.X, bar.Y+1), mouseTo(bar.X, bar.Y+bar.H-2))
		w.want("Write comments in a box")
		w.send(mouseTo(bar.X, bar.Y+1), mouseUp(bar.X, bar.Y+1))
		if first() != was {
			t.Error("the scrollbar does not go back")
		}
	})
}

// TestReleaseMarks tells in the list of keys, in the notes and in the row of keys
// what is on this computer.
func TestReleaseMarks(t *testing.T) {
	t.Parallel()
	const available = "rexiew v0.2.0 is available · ? w what's new"
	const restart = "rexiew v0.2.0 is installed · restart to use it"
	forSizes(t, nil, func(w *world) { // out
		w.newer("0.2.0")
		w.pass(newsTime)
		if strings.Contains(w.text(), available) != (w.m.width == 170) {
			w.t.Errorf("a wide screen alone has room to say it always:\n%s", w.text())
		}
		w.keys("?")
		w.wantFlat("rexiew v0.1.0 v0.2.0 is out · update with Nix")
		w.wantNot("is available")
		w.keys("w")
		w.wantFlat("v0.2.0 2026-12-20 not installed · update with Nix", "v0.1.0 2026-12-02 installed")
		w.wantNot("2026-11-18  installed")
	})
	forSizes(t, nil, func(w *world) { // installed
		w.restart("0.2.0")
		w.pass(newsTime)
		if strings.Contains(w.text(), restart) != (w.m.width == 170) {
			w.t.Errorf("a wide screen alone has room to say it always:\n%s", w.text())
		}
		w.wantNot("is available")
		w.keys("?")
		w.wantFlat("rexiew v0.1.0 v0.2.0 is installed · restart to use it")
		w.keys("w")
		w.wantFlat("v0.2.0 2026-12-20 installed · restart to use it", "v0.1.0 2026-12-02 running")
		w.wantNot("not installed")
	})
	off := func(o *Options) { o.Settings.Release.Check = false }
	forSizes(t, off, func(w *world) { // out, and nobody looks
		w.newer("0.2.0")
		w.wantNot("v0.2.0")
		w.pass(newsTime)
		w.keys("?")
		w.wantNot("v0.2.0")
		w.keys("w")
		w.want("v0.2.0  2026-12-20")
		w.keys("esc", "esc")
		w.restart("0.2.0")
		w.wantFlat(restart)
		if w.shelf.looks != 0 {
			w.t.Errorf("it looked %d times", w.shelf.looks)
		}
	})
	// A build that is no release.
	forSizes(t, func(o *Options) {
		s, ok := o.Releases.(*shelf)
		if !ok {
			t.Fatal("no shelf")
		}
		s.runs("0.1.0", false)
		s.notes, s.err = release.Notes{}, release.ErrNoRelease
		o.Version = "v0.1.0 (80bb60c)"
	}, func(w *world) {
		w.newer("0.2.0")
		w.restart("0.2.0")
		w.wantNot("v0.2.0")
		w.keys("?")
		w.want("rexiew v0.1.0 (80bb60c)")
		w.wantNot("v0.2.0")
		w.keys("w")
		w.wantFlat("not built as a release")
		w.want("github.com/babarot/rexiew/releases")
		w.wantNot("v0.2.0", "installed", "running")
	})
}

// TestNotesFail has the notes be slow, fail and be read again.
func TestNotesFail(t *testing.T) {
	t.Parallel()
	forSizes(t, nil, func(w *world) {
		w.wait = 3 * time.Second
		w.shelf.set(func() { w.shelf.notes, w.shelf.err = release.Notes{}, errors.New("dial tcp: no such host") })
		w.keys("?", "w")
		w.want("Reading the release notes…")
		w.keys("esc", "w") // it is asked for once
		w.pass(3 * time.Second)
		w.want("could not be read", "github.com/babarot/rexiew/releases")
		w.wantNot("Reading", "no such host")
		if w.shelf.reads != 1 {
			w.t.Errorf("%d reads", w.shelf.reads)
		}
		w.clickOn("https://github.com/babarot")
		w.want("https://github.com/babarot/rexiew/releases")
		w.pass(doublePress)
		w.clickOn("https://github.com/babarot")
		w.want("opened the link in the browser")
		if got := w.hub.opened; !slices.Equal(got, []string{release.Page}) {
			w.t.Errorf("opened were %q", got)
		}

		// The next time it can be read, and what was read stays when a newer one
		// cannot be.
		w.shelf.set(func() { w.shelf.notes, w.shelf.err = someNotes(w.t), nil })
		w.keys("esc", "w")
		w.want("Reading")
		w.pass(3 * time.Second)
		w.want("v0.2.0  2026-12-20")
		w.wantNot("could not", "Reading")
		w.shelf.set(func() { w.shelf.err = errors.New("dial tcp: no such host") })
		w.keys("esc", "w")
		w.want("v0.2.0  2026-12-20")
		w.wantNot("Reading")
		w.pass(3 * time.Second)
		w.wantFlat("The notes of the newest release could not be read.")
		w.want("v0.2.0  2026-12-20", "github.com/babarot/rexiew/releases")

		w.shelf.set(func() { w.shelf.err = release.ErrNoRelease })
		w.m.news.notes = nil
		w.shelf.set(func() { w.shelf.notes = release.Notes{} })
		w.keys("esc", "w")
		w.pass(3 * time.Second)
		w.wantFlat("not built as a release")
		w.want("github.com/babarot/rexiew/releases")
	})
}

// TestNotesLinks opens a pull request with a second press, as every link.
func TestNotesLinks(t *testing.T) {
	t.Parallel()
	const url = "https://github.com/babarot/rexiew/pull/58"
	forSizes(t, nil, func(w *world) {
		w.keys("?", "w")
		w.clickOn("(#58)")
		w.want("again")
		if w.m.width == 50 {
			w.want("https://github.com/babarot/rexiew/p…")
		} else {
			w.want(url)
		}
		w.clickOn("(#58)")
		if len(w.hub.opened) != 0 {
			w.t.Fatal("a double click opens it")
		}
		w.pass(doublePress)
		w.clickOn("(#60)")
		w.want("again")
		w.pass(doublePress)
		w.clickOn("New Features")
		w.wantNot("again")
		w.pass(doublePress)
		// Another key, and a press outside, take it away.
		w.clickOn("(#58)")
		w.keys("j")
		w.keys("k")
		w.wantNot("again")
		w.clickOn("(#58)")
		w.click(0, 0)
		w.wantNot("again", "esc back")
		w.want("? ")
		w.pass(askTime)
		w.keys("?", "w")
		w.clickOn("(#58)")
		w.pass(doublePress)
		w.clickOn("(#58)")
		w.want("opened the link in the browser", "What's new")
		if !slices.Equal(w.hub.opened, []string{url}) {
			w.t.Errorf("opened were %q", w.hub.opened)
		}
	})
}

const isOut = "rexiew v0.2.0 is out · ? w what's new"

// TestReleaseIsTold tells of a new release once, for a while.
func TestReleaseIsTold(t *testing.T) {
	forSizes(t, nil, func(w *world) {
		w.newer("0.2.0")
		w.wantFlat(isOut)
		w.pass(newsTime - time.Second)
		w.wantFlat(isOut)
		w.pass(time.Second)
		if strings.Contains(w.flat(), isOut) {
			w.t.Error("it stays")
		}
		w.newer("0.2.0")
		w.pass(time.Minute)
		if strings.Contains(w.flat(), isOut) || w.shelf.told != 1 {
			w.t.Errorf("it is told again, or %d times", w.shelf.told)
		}
		w.newer("0.3.0")
		w.wantFlat("rexiew v0.3.0 is out · ? w what's new")
		w.keys("j")
		w.wantNot("v0.3.0 is out")
	})
	// Another pane was the first.
	in(t, 124, 40, nil, func(w *world) {
		w.files(shop()...)
		if mine, err := w.shelf.Claim(w.t.Context(), versionAt(t, "0.2.0")); !mine || err != nil {
			t.Fatal(mine, err)
		}
		w.newer("0.2.0")
		w.pass(time.Second)
		w.wantNot("v0.2.0")
	})
}

// TestReleaseWaits tells of a release only where nothing else is said or asked.
func TestReleaseWaits(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		begin func(w *world)
		asks  string // what is to stay in sight
		end   func(w *world)
	}{
		"writing":  {func(w *world) { w.keys("c"); w.types("words") }, "words", func(w *world) { w.keys("esc") }},
		"popup":    {func(w *world) { w.keys("?") }, "esc close", func(w *world) { w.keys("esc") }},
		"notes":    {func(w *world) { w.keys("?", "w") }, "esc back", func(w *world) { w.keys("q") }},
		"find":     {func(w *world) { w.keys("ctrl+f") }, "esc close", func(w *world) { w.keys("esc") }},
		"settings": {func(w *world) { w.keys(",") }, "esc close", func(w *world) { w.keys("esc") }},
		"message":  {func(w *world) { w.keys("N") }, "no comment above", func(w *world) { w.pass(messageTime) }},
		"sending":  {func(w *world) { w.comment("one"); w.clickOn("send to agent") }, "tap again to send 1", func(w *world) { w.pass(askTime) }},
		"dropping": {func(w *world) { w.comment("one"); w.keys("Q") }, "drop 1 comment and quit",
			func(w *world) { w.keys("esc") }},
		"deleting": {func(w *world) { w.comment("one"); w.keys("n", "d") }, "d delete", func(w *world) { w.keys("esc") }},
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 170, 40, nil, func(w *world) {
				w.files(shop()...)
				tt.begin(w)
				w.want(tt.asks)
				w.newer("0.2.0")
				w.want(tt.asks)
				w.wantNot("rexiew v0.2.0 is out", "is available")
				if w.shelf.told != 0 {
					t.Error("it counts as told")
				}
				tt.end(w)
				w.want(isOut)
			})
			// It gives way when it was there first.
			in(t, 170, 40, nil, func(w *world) {
				w.files(shop()...)
				w.newer("0.2.0")
				w.want(isOut)
				tt.begin(w)
				w.want(tt.asks)
				w.wantNot("rexiew v0.2.0 is out")
			})
		})
	}
	// One that comes while it is there: the button of a comment asks too.
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comment("one")
		w.keys("n")
		w.newer("0.2.0")
		w.want(isOut)
		w.clickOn("delete")
		w.wantNot("rexiew v0.2.0 is out")
		w.want("d delete")
	})
	in(t, 170, 40, nil, func(w *world) {
		pr := shopPR()
		pr.Body = messageOf("See [the plan](https://example.com/plan).\n")
		w.openPR(pr)
		w.newer("0.2.0")
		w.want(isOut)
		w.clickOn("the plan")
		w.want("click again to open")
	})
}

// TestReleaseIsLeftAlone has what belongs to another message not be put on that
// of a release, which can have come in its place.
func TestReleaseIsLeftAlone(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.newer("0.2.0")
		w.send(focusedMsg{errors.New("no luck")})
		w.want(isOut)
		w.wantNot("could not be focused")
		w.m.dropTyped()
		w.keys("?")
		w.want("this list")
	})
}

// comment writes one on the line of the cursor.
func (w *world) comment(s string) {
	w.t.Helper()
	w.keys("c")
	w.types(s)
	w.keys("enter")
	w.pass(messageTime)
}

// TestUpdateIsTold is the first start after an update, which comes before what is
// said of any newer release.
func TestUpdateIsTold(t *testing.T) {
	t.Parallel()
	updated := func(known string) func(*Options) {
		return func(o *Options) {
			s, ok := o.Releases.(*shelf)
			if !ok {
				t.Fatal("no shelf")
			}
			s.installed("0.0.9")
			s.write("known_settings", known)
			s.known("0.2.0")
		}
	}
	var all []string
	for _, s := range settingNames() {
		if s != "release.check" {
			all = append(all, s)
		}
	}
	forSizes(t, updated(strings.Join(all, "\n")), func(w *world) {
		w.wantFlat("updated to v0.1.0 · 1 new setting · ? w what's ")
		w.pass(newsTime)
		w.wantFlat(isOut)
		w.pass(newsTime)
		w.keys("?", "w")
		w.want("New settings in v0.1.0", "  release.check")
		w.wantFlat("rexiew config reference release.check tells what it does")
		w.want("New Features")
	})
	forSizes(t, updated(strings.Join(all[2:], "\n")), func(w *world) {
		w.wantFlat("updated to v0.1.0 · 3 new settings · ? w ")
		w.keys("?", "w")
		w.wantFlat("rexiew config reference tells what they do")
	})
	forSizes(t, updated(strings.Join(settingNames(), "\n")), func(w *world) {
		w.wantFlat("updated to v0.1.0 · ? w what's new")
		w.keys("?", "w")
		w.wantNot("New settings")
	})
	// The first start of all.
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.pass(time.Second)
		w.wantNot("updated to")
	})
}

// TestRestartIsTold tells it once in each pane, whichever other pane told it.
func TestRestartIsTold(t *testing.T) {
	const says = "rexiew v0.2.0 is installed · restart to use it"
	forSizes(t, nil, func(w *world) {
		w.newer("0.3.0")
		w.pass(newsTime)
		w.restart("0.2.0") // the nearer step
		w.wantFlat(says)
		if !w.m.message.news {
			w.t.Error("it is not said by itself")
		}
		w.pass(newsTime)
		w.send(tea.FocusMsg{})
		w.pass(time.Second)
		if w.m.message.shown() {
			w.t.Error("it is told again")
		}
	})
}

// TestLooks looks at the start and then each hour, and never makes anything wait.
func TestLooks(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		if w.shelf.looks != 1 {
			t.Errorf("%d looks at the start", w.shelf.looks)
		}
		w.shelf.set(func() { w.shelf.latest = "0.2.0" })
		w.pass(release.Every - time.Second)
		w.wantNot("v0.2.0")
		w.pass(time.Second)
		w.want(isOut)
		for range 3 {
			w.pass(release.Every)
		}
		if w.shelf.looks != 5 {
			t.Errorf("%d looks in four hours", w.shelf.looks)
		}
		// The setting can change while rexiew runs.
		w.config("[release]\ncheck = false\n")
		w.settle()
		w.wantNot("v0.2.0")
		for range 2 {
			w.pass(release.Every)
		}
		if w.shelf.looks != 5 {
			t.Errorf("%d looks, though the setting is off", w.shelf.looks)
		}
		w.config("")
		w.settle()
		w.want("rexiew v0.2.0 is available")
		if w.shelf.looks != 6 {
			t.Errorf("%d looks after the setting is on again", w.shelf.looks)
		}
	})
	in(t, 170, 40, func(o *Options) {
		if s, ok := o.Releases.(*shelf); ok {
			s.hangs = true
		}
	}, func(w *world) {
		w.files(shop()...)
		w.want("cart/cart.go")
		w.keys("?", "w")
		w.want("Reading the release notes…")
		w.keys("q", "q")
		if !w.quit {
			t.Fatal("it does not quit")
		}
		at := time.Now()
		w.m.jobs.stop()
		if d := time.Since(at); d > 0 {
			t.Errorf("the end waits %v", d)
		}
	})
}

// TestReleaseWithoutKey tells of no key when none goes to the notes, and of the
// one that does.
func TestReleaseWithoutKey(t *testing.T) {
	keys := func(names ...string) func(*Options) {
		return func(o *Options) {
			o.Settings.Keys, _ = keymap.Bind([]keymap.Binding{{Table: keymap.Keys, Name: "whats-new", Keys: names}})
		}
	}
	in(t, 170, 40, keys(), func(w *world) {
		w.files(shop()...)
		w.newer("0.2.0")
		w.want("rexiew v0.2.0 is out ")
		w.wantNot("what's new")
		w.pass(newsTime)
		w.want("rexiew v0.2.0 is available ")
		w.wantNot("what's new")
		w.keys("?")
		w.want("v0.2.0 is out · update with Nix")
		w.wantNot("what's new")
	})
	in(t, 170, 40, keys("N"), func(w *world) {
		w.files(shop()...)
		w.newer("0.2.0")
		w.want("is out · ? N what's new")
		w.pass(newsTime)
		w.want("is available · ? N what's new")
		w.clickOn("N what's new")
		w.want("What's new", "New Features")
		w.keys("esc")
		w.want("N what's new", "the diff pane")
	})
}

// TestReleaseLeavesTheRest keeps the marks and the hints as they are, with room
// for the release or without.
func TestReleaseLeavesTheRest(t *testing.T) {
	t.Parallel()
	row := func(w *world) string {
		rows := strings.Split(strings.TrimRight(w.text(), "\n"), "\n")
		return strings.TrimRight(rows[len(rows)-1], " ")
	}
	for width := narrowWidth; width < 200; width += 3 {
		in(t, width, 20, nil, func(w *world) {
			w.read.answers <- changes.Update{State: &changes.State{Files: shop()}, Changed: true}
			w.settle()
			before := row(w)
			w.newer("0.2.0")
			w.pass(newsTime)
			const says = "rexiew v0.2.0 is available · ? w what's new"
			after := row(w)
			if !strings.HasPrefix(after, before) {
				t.Errorf("at %d the row was %q and is %q", width, before, after)
			}
			room := width - w.m.pen.Width(text.Code(before))
			if there := strings.HasSuffix(after, says); !there && after != before || there != (room >= len([]rune(says))+1+4) {
				t.Errorf("at %d with %d cells left the row is %q", width, room, after)
			}
		})
	}
}

// TestReleaseAfterSettings has a setting that is not saved be told of in the row
// of keys, and a release beside it or after it is saved.
func TestReleaseAfterSettings(t *testing.T) {
	t.Parallel()
	const mark = "● 1 setting not saved"
	for width := 50; width < 200; width += 7 {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.keys(",", "l", "esc")
			w.newer("0.2.0")
			w.pass(time.Minute)
			w.want(mark)
			w.wantNot("v0.2.0 is out")
			if w.shelf.told != 0 {
				t.Error("it counts as told")
			}
			if width > 180 {
				w.want("rexiew v0.2.0 is available")
			}
			w.keys(",", "s")
			w.pass(messageTime)
			w.want("rexiew v0.2.0 is out")
			w.keys(",", "l", "esc") // it gives way
			w.want(mark)
			w.wantNot("v0.2.0 is out")
		})
	}
}

// TestReleaseCheck turns the look for releases on and off in the popup.
func TestReleaseCheck(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, func(o *Options) { o.Settings.Release.Check = false }, func(w *world) {
		w.files(shop()...)
		w.shelf.set(func() { w.shelf.latest = "0.2.0" })
		looks := w.shelf.looks
		last := append(strings.Split(","+strings.Repeat("j", 15), ""), "l")
		w.keys(last...)
		w.want("● release.check")
		w.settle()
		if w.shelf.looks != looks+1 {
			t.Errorf("%d looks once it is on", w.shelf.looks-looks)
		}
		w.wantNot("v0.2.0")
		w.keys("s")
		w.pass(messageTime)
		w.want(isOut)
		w.keys(append(last, "s")...)
		w.pass(messageTime + release.Every)
		w.wantNot("v0.2.0")
		if w.shelf.looks != looks+1 {
			t.Errorf("%d looks, though it is off", w.shelf.looks-looks)
		}
	})
}

// TestSettingsKeyInLists has the key of the settings do nothing in the list of
// keys and in the release notes, as every key that is for the screen behind.
func TestSettingsKeyInLists(t *testing.T) {
	t.Parallel()
	forSizes(t, nil, func(w *world) {
		w.keys("?", ",")
		w.want("this list")
		w.wantNot("theme.mode")
		w.keys("w", ",")
		w.want("What's new")
		w.wantNot("theme.mode")
		w.keys("esc", "esc", ",")
		w.want("theme.mode")
	})
}
