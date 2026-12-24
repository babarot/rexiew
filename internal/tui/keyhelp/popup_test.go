package keyhelp

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
	"github.com/babarot/rexiew/internal/tui/panetest"
	"github.com/babarot/rexiew/internal/tui/theme"
)

func every(keymap.Action) bool { return true }

// viewer are the actions of a rexiew that only shows changes.
func viewer(a keymap.Action) bool {
	return slices.Contains([]keymap.Action{
		keymap.Down, keymap.Up, keymap.NextFile, keymap.PrevFile, keymap.Split, keymap.Wrap, keymap.ListPosition, keymap.ListHide,
		keymap.PageUp, keymap.PageDown, keymap.HalfUp, keymap.HalfDown, keymap.Refresh, keymap.TabChanges,
		keymap.NextChange, keymap.PrevChange, keymap.ScrollLeft, keymap.ScrollRight, keymap.Fold, keymap.Unfold,
	}, a)
}

// keysOf are the keys and the mistakes of a config file.
func keysOf(src string) Keys {
	f := config.Parse([]byte(src))
	return Keys{Map: f.Settings.Keys, Problems: f.Problems, Exists: every, Version: "v0.1.0"}
}

func unfold(p *Popup) *Popup {
	for id := none + 1; id <= mouse; id++ {
		p.open[id] = true
	}
	p.build()
	return p
}

// whole is a popup high enough for everything in it.
func whole(t testing.TB, k Keys, w int) *Popup {
	t.Helper()
	p := unfold(New(panetest.Mocha(t), k))
	p.SetSize(w, 0)
	p.SetSize(w, len(p.lines))
	return p
}

// screen is what the popup shows, and checks that it is all there.
func screen(t testing.TB, p *Popup) []string {
	t.Helper()
	return panetest.Screen(t, p.View().Lines, p.pen, p.width, p.height)
}

func joined(t testing.TB, p *Popup) string {
	t.Helper()
	return strings.Join(screen(t, p), "\n")
}

// rowOf is the row with s in it.
func rowOf(t testing.TB, p *Popup, s string) int {
	t.Helper()
	for y, l := range screen(t, p) {
		if strings.Contains(l, s) {
			return y
		}
	}
	t.Fatalf("%q is not in sight:\n%s", s, joined(t, p))
	return 0
}

const changed = `
[keys]
next-file = ["n", "ctrl+n"]
prev-file = "N"
refresh = []
wrap = ["Q"]
quit = ["x"]
[keys.diff]
edit = ["c"]
scroll-left = ["ctl+h"]
coment = ["C"]
select = ["ctrl+space", "ctrl+shift+v", "alt+v"]
[keys.list]
fold = ["日"]
`

// TestScreens compares popups with those in testdata, in their frames.
func TestScreens(t *testing.T) {
	from := func(k Keys, in keymap.Place) Keys { k.From = in; return k }
	seen := keysOf("")
	seen.Exists = viewer
	narrow := func(k Keys) Keys { k.Narrow = true; return k }
	for _, tt := range []struct {
		name  string
		keys  Keys
		width int
		whole bool
	}{
		{"diff", keysOf(""), Width, false},
		{"list", from(keysOf(""), keymap.InList), Width, false},
		{"narrow", narrow(keysOf("")), 50, false},
		{"all", keysOf(""), Width, true},
		{"all-narrow", narrow(keysOf("")), 50, true},
		{"viewer", seen, Width, true},
		{"changed", keysOf(changed), Width, true},
		{"changed-list", from(keysOf(changed), keymap.InList), 50, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := New(panetest.Mocha(t), tt.keys)
			p.SetSize(tt.width-2, 28)
			if tt.whole {
				p = whole(t, tt.keys, tt.width-2)
			}
			screen(t, p)
			lines, _ := draw.Pen{}.Frame(draw.Frame{Title: p.Title()}, p.width+2, p.height+2, p.View().Lines)
			var b strings.Builder
			for _, l := range lines {
				b.WriteString(l.Plain() + "\n")
			}
			panetest.Golden(t, b.String())
		})
	}
}

// TestEveryActionIsTold finds the words of each action there is, and those of
// no other.
func TestEveryActionIsTold(t *testing.T) {
	for _, exists := range []func(keymap.Action) bool{every, viewer} {
		k := keysOf("")
		k.Exists = exists
		got := joined(t, whole(t, k, 100))
		for _, d := range keymap.Defs() {
			does := d.Does
			if strings.HasSuffix(does, " tab") && exists(keymap.TabPR) {
				does = "Changes, Files, PR tab"
			}
			if strings.Contains(got, " "+does) != exists(d.Action) {
				t.Errorf("%s (%q) is told: %v", d.Name(), does, !exists(d.Action))
			}
		}
	}
}

// TestNarrow tells of no key for what a narrow screen has not.
func TestNarrow(t *testing.T) {
	k := keysOf("")
	k.Narrow = true
	got := joined(t, whole(t, k, 48))
	if want := "open the file list"; !strings.Contains(got, want) {
		t.Errorf("%q is not told in %q", want, got)
	}
	for _, not := range []string{"hide the file list", "move the file list", "widen the", "narrow the file", "the other pane", "code: copy", "resize", "side by side", "a pane: focus"} {
		if strings.Contains(got, not) {
			t.Errorf("%q is told", not)
		}
	}
}

// TestPull has the pane of the information in the place of the list, which takes no
// keys. On a narrow screen it is the list again.
func TestPull(t *testing.T) {
	k := keysOf("")
	k.Pull = true
	got := joined(t, whole(t, k, 100))
	if !strings.Contains(got, "info pane") {
		t.Errorf("the pane is not told in %q", got)
	}
	for _, not := range []string{"the other pane", "hide the file list", "a pane: focus"} {
		if strings.Contains(got, not) {
			t.Errorf("%q is told", not)
		}
	}
	k.Narrow = true
	if got := joined(t, whole(t, k, 48)); !strings.Contains(got, "list of the PR") || strings.Contains(got, "info pane") {
		t.Errorf("on a narrow screen it is %q", got)
	}
}

// TestTabs has the keys of the tabs in one row only while it tells them right.
func TestTabs(t *testing.T) {
	for _, tt := range []struct{ src, want string }{
		{"", "1 2 3 Changes, Files, PR tab"},
		{"[keys]\ntab-changes=['x']\ntab-all-files=['Y']\ntab-pr=['Z']", "● x Y Z Changes, Files, PR tab"},
		{"[keys]\ntab-changes=['x']", "● x Changes tab|2 Files tab|3 PR tab"},
		{"[keys]\ntab-changes=[]", "2 3 Files, PR tab"},
		{"[keys.diff]\nfind=['2']", "1 Changes tab|— Files tab|2 here is find (the diff pane reads its own keys first)|3 PR tab"},
	} {
		p := whole(t, keysOf(tt.src), 100)
		var got []string
		for _, l := range screen(t, p)[rowOf(t, p, "k up")+1 : rowOf(t, p, "send the comments")] {
			got = append(got, strings.Join(strings.Fields(l), " "))
		}
		if s := strings.Join(got, "|"); s != tt.want {
			t.Errorf("with %q the tabs are %q, want %q", tt.src, s, tt.want)
		}
	}
}

func TestNotes(t *testing.T) {
	list := func(k Keys) Keys { k.From = keymap.InList; return k }
	for _, tt := range []struct {
		name string
		keys Keys
		want []string
		not  string
	}{
		{"a key a pane takes", keysOf("[keys]\nnext-file=['n']"), []string{"● — next file", "n here is next-comment (the diff pane reads its own keys first)"}, "config.toml"},
		{"the same from the other pane", list(keysOf("[keys]\nnext-file=['n']")), []string{"● n next file"}, "n here is"},
		{"one key of two", keysOf("[keys]\nnext-file=['n', 'x']"), []string{"● x next file", "n here is next-comment (the diff pane reads its own keys first)"}, "—"},
		{"a key the list takes", list(keysOf("[keys]\nwrap=['h']")), []string{"● — wrap long lines", "h here is fold (the file list reads its own keys first)"}, ""},
		{"a key that is taken", keysOf("[keys.diff]\nedit=['c']"),
			[]string{`config.toml: keys.diff.edit: its key is taken in the same table: "c" is also keys.diff.comment; e is used`}, "●"},
		{"a wrong key", keysOf("[keys.diff]\nscroll-left=['ctrl-h']"),
			[]string{`config.toml: keys.diff.scroll-left: "ctrl-h" is not how the key is written; h and left are used (did you mean "ctrl+h"?)`}, "●"},
		{"a wrong name", keysOf("[keys.diff]\ncoment=['x']"),
			[]string{"config.toml: keys.diff.coment: not an action; c is used (did you mean keys.diff.comment?)"}, "●"},
		{"a fixed key", keysOf("[keys]\nquit=['x']"),
			[]string{"q quit; unsent comments are kept", "config.toml: keys.quit: q quits, and cannot be changed; q is used"}, "●"},
		{"no key", keysOf("[keys]\ncopy=[]"), nil, "copy the comments"},
		{"another setting", keysOf("[diff]\nwrap=3"), nil, "config.toml"},
		// The screen keeps the keys it had when the file goes wrong later.
		{"no key and a mistake", Keys{Map: keysOf("[keys]\ncopy=[]").Map, Problems: keysOf("[keys]\ncopy=['']").Problems, Exists: every},
			[]string{"● — copy the comments", "config.toml: keys.copy: an empty key; it has no key"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var ls []string
			for _, l := range screen(t, whole(t, tt.keys, 200)) {
				ls = append(ls, strings.Join(strings.Fields(l), " "))
			}
			// They follow each other.
			if len(tt.want) > 0 && !strings.Contains("\n"+strings.Join(ls, "\n")+"\n", "\n"+strings.Join(tt.want, "\n")+"\n") {
				t.Errorf("%q is not in\n%s", tt.want, strings.Join(ls, "\n"))
			}
			if tt.not != "" && strings.Contains(strings.Join(ls, "\n"), tt.not) {
				t.Errorf("%q is in\n%s", tt.not, strings.Join(ls, "\n"))
			}
		})
	}
}

// TestAbout has the version at the top with what is newer, whole in every width,
// and the way to the release notes.
func TestAbout(t *testing.T) {
	k := keysOf("")
	k.News, k.How = text.Const("v0.2.0 is out"), text.Const("github.com/babarot/rexiew/releases")
	none := keysOf("[keys]\nwhats-new=[]")
	other := keysOf("[keys]\nwhats-new=['N']")
	for _, tt := range []struct {
		name string
		keys Keys
		w    int
		want string // the rows up to the empty one
	}{
		{"nothing newer", keysOf(""), 74, "rexiew v0.1.0 w what's new"},
		{"another key", other, 74, "rexiew v0.1.0 N what's new"},
		{"no key", none, 74, "rexiew v0.1.0"},
		{"newer", k, 100, "rexiew v0.1.0 v0.2.0 is out · github.com/babarot/rexiew/releases w what's new"},
		{"without room for the key", k, 74, "rexiew v0.1.0 v0.2.0 is out · github.com/babarot/rexiew/releases|w what's new"},
		{"narrow", k, 58, "rexiew v0.1.0|v0.2.0 is out · github.com/babarot/rexiew/releases|w what's new"},
		{"narrower", k, 40, "rexiew v0.1.0|v0.2.0 is out|github.com/babarot/rexiew/releases|w what's new"},
	} {
		p := whole(t, tt.keys, tt.w)
		var got []string
		for _, l := range screen(t, p) {
			if strings.TrimSpace(l) == "" {
				break
			}
			got = append(got, strings.Join(strings.Fields(l), " "))
		}
		if s := strings.Join(got, "|"); s != tt.want {
			t.Errorf("%s: the top is %q, want %q", tt.name, s, tt.want)
		}
		if tt.name == "no key" {
			continue
		}
		y := rowOf(t, p, " what's new ")
		x, _, _ := strings.Cut(screen(t, p)[y], " what's new ")
		if did := p.Press(p.View().Places.At(len([]rune(x)), y)); did != Asked {
			t.Errorf("%s: a press on what's new did %v", tt.name, did)
		}
	}
}

func TestFold(t *testing.T) {
	p := New(panetest.Mocha(t), keysOf(""))
	p.SetSize(74, 60)
	rowOf(t, p, "▾ the diff pane ─")
	rowOf(t, p, "▸ anywhere (")
	n := len(p.lines)
	p.Fold()
	rowOf(t, p, "▸ the diff pane (")
	p.Fold()
	if len(p.lines) != n {
		t.Errorf("%d lines after folding and unfolding, before %d", len(p.lines), n)
	}

	press := func(s string) Did { return p.Press(p.View().Places.At(30, rowOf(t, p, s))) }
	if press("anywhere") != Toggled {
		t.Error("a press on a heading did not toggle it")
	}
	rowOf(t, p, "▾ anywhere ─")
	if press("next file") != Nothing {
		t.Error("a press on a key did something")
	}
	// The first heading in sight, and not the first of all.
	p.SetSize(74, 20)
	p.Scroll(rowOf(t, p, "▾ the diff pane") + 1)
	p.Scroll(3)
	p.Fold()
	rowOf(t, p, "▾ the file list")
	// Without one in sight, the one of the rows.
	p.SetSize(74, 5)
	p.scrollTo(8)
	p.Fold()
	if y := rowOf(t, p, "▸ the diff pane"); y != 0 {
		t.Errorf("the heading is at row %d", y)
	}
}

// TestSetKeys keeps what is folded and scrolled when the config file changes.
func TestSetKeys(t *testing.T) {
	p := New(panetest.Mocha(t), keysOf(""))
	p.SetSize(74, 10)
	p.Scroll(4)
	p.SetKeys(keysOf("[keys.diff]\nfind=['x']"))
	if p.top != 4 {
		t.Errorf("it scrolled to %d", p.top)
	}
	rowOf(t, p, "● x")
	k := keysOf("")
	k.From = keymap.InList
	p.SetKeys(k)
	p.Scroll(-99)
	rowOf(t, p, "▸ the file list (")
}

func TestScroll(t *testing.T) {
	p := New(panetest.Mocha(t), keysOf(""))
	p.SetSize(74, 10)
	for _, tt := range []struct {
		what string
		do   func()
		want int
	}{
		{"a row", func() { p.Scroll(1) }, 1},
		{"a page", func() { p.Page(1) }, 11},
		{"half a page up", func() { p.HalfPage(-1) }, 6},
		{"up past the start", func() { p.Page(-1) }, 0},
		{"down past the end", func() { p.Page(9) }, len(p.lines) - 10},
		{"the arrow", func() { p.Press(p.View().Places.At(73, 0)) }, len(p.lines) - 11},
		{"the track", func() { p.Press(p.View().Places.At(73, 1)) }, 0},
	} {
		if tt.do(); p.top != tt.want {
			t.Errorf("after %s the top is %d, want %d", tt.what, p.top, tt.want)
		}
	}
}

func TestColors(t *testing.T) {
	p := whole(t, keysOf("[keys]\nnext-file=['n']"), 100)
	in := p.theme.Plain
	for _, tt := range []struct {
		row, s string
		want   draw.Style
	}{
		{"v0.1.0", "rexiew", draw.Style{Ink: in.Faint}},
		{"the diff pane ─", "▾", draw.Style{Ink: in.Heading}},
		{"the diff pane ─", "the diff", draw.Style{Ink: in.Heading, Bold: true}},
		{"the diff pane ─", "─", draw.Style{Ink: p.theme.Border}},
		{"find in this file", "ctrl+f", draw.Style{Ink: in.Text, Bold: true}},
		{"find in this file", "find", draw.Style{Ink: in.Faint}},
		{"the file list ·", "the file list", draw.Style{Ink: in.Faint, Bold: true}},
		{"the file list ·", "not in", draw.Style{Ink: in.Faint, Italic: true}},
		{"unfold the folder", "l right", draw.Style{Ink: in.Faint}},
		{"next file", "●", draw.Style{Ink: in.Modified}},
		{"n here is", "n here", draw.Style{Ink: in.Faint, Italic: true}},
	} {
		found := false
		for _, r := range p.View().Lines[rowOf(t, p, tt.row)].Runs() {
			if strings.Contains(r.Text.String(), tt.s) {
				found = true
				if r.Style != tt.want {
					t.Errorf("%q is %v, want %v", tt.s, r.Style, tt.want)
				}
			}
		}
		if !found {
			t.Errorf("%q is not in the row of %q", tt.s, tt.row)
		}
	}

	light, err := theme.Choose(theme.Light, "latte", "mocha", theme.Terminal{SchemeKnown: true, SchemeDark: true})
	if err != nil {
		t.Fatal(err)
	}
	p.SetTheme(&light)
	p.SetSize(60, 100)
	for i, l := range p.View().Lines {
		for _, r := range l.Runs() {
			if r.Ground == nil {
				t.Fatalf("line %d has %q on the terminal's own background", i, r.Text)
			}
		}
	}
}

func TestRandom(t *testing.T) {
	srcs := []string{"", changed, "[keys]\nup='👩\u200d💻'\ndown='日'\nsend=['\\u001b[31m\\u202e']", "[keys]\ncopy='" + strings.Repeat("x日", 90) + "'"}
	for seed := range int64(25) {
		pick := panetest.Seeded(seed)
		p := New(panetest.Mocha(t), keysOf(""))
		for range 40 {
			switch pick(9) {
			case 0:
				p.SetSize(pick(120), pick(50))
			case 1:
				p.SetSize(pick(30), pick(5))
			case 2:
				k := keysOf(srcs[pick(len(srcs))])
				if pick(2) == 0 {
					k.News, k.How = text.Const("v0.2.0 is out"), text.Const("update with Nix")
				}
				k.From, k.Narrow = keymap.Place(pick(2)), pick(3) == 0
				if pick(2) == 0 {
					k.Exists = viewer
				}
				p.SetKeys(k)
			case 3:
				p.SetPen(draw.Pen{Widths: ansi.Method(pick(2))})
			case 4:
				p.Fold()
			case 5, 6:
				if hits := p.View().Places; len(hits) > 0 {
					at := hits[pick(len(hits))]
					if h := hits.At(at.X+pick(max(at.W, 1)), at.Y+pick(at.H)); p.Press(h) == Nothing && at.W > 0 {
						t.Fatalf("a press on %#v did nothing", h.Target)
					}
				}
			default:
				p.Scroll(pick(60) - 30)
			}
			for i, l := range screen(t, p) {
				if strings.ContainsFunc(l, func(r rune) bool { return r < ' ' || r == 0x7f || r == 0x202e }) {
					t.Fatalf("line %d has a character that is not to be drawn: %q", i, l)
				}
			}
			for _, pl := range p.View().Places {
				if pl.X < 0 || pl.Y < 0 || pl.X+pl.W > p.width || pl.Y+pl.H > p.height {
					t.Fatalf("%+v is outside of a popup of %d by %d", pl, p.width, p.height)
				}
			}
			if p.top < 0 || p.top > max(len(p.lines)-p.height, 0) {
				t.Fatalf("the top is %d of %d lines, %d in sight", p.top, len(p.lines), p.height)
			}
		}
	}
}

func BenchmarkFoldAndView(b *testing.B) {
	p := New(panetest.Mocha(b), keysOf(changed))
	p.SetSize(74, 40)
	for b.Loop() {
		p.Fold()
		p.View()
	}
}
