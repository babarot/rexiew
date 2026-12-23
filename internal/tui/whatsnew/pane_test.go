package whatsnew

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/release"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/panetest"
)

func version(t testing.TB, s string) release.Version {
	t.Helper()
	v, err := release.ParseVersion(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// one is a release with these changes, each with a number from 1.
func one(t testing.TB, v string, titles ...string) release.Release {
	g := release.Group{Name: text.Const("New Features")}
	for i, s := range titles {
		g.Changes = append(g.Changes, release.Change{Title: text.Clean(s).Line(), Number: i + 1})
	}
	return release.Release{Version: version(t, v), Date: text.Const("2026-12-20"), Groups: []release.Group{g}}
}

func ready(t testing.TB, rs ...release.Release) *Ready {
	t.Helper()
	r, err := Read(t.Context(), release.Notes{Releases: rs})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// whole is a pane of w cells, high enough for everything in it.
func whole(t testing.TB, n News, w int) *Pane {
	p := New(panetest.Mocha(t), draw.Pen{}, n)
	p.SetSize(w, 0)
	p.SetSize(w, len(p.lines))
	return p
}

func screen(t testing.TB, p *Pane) string {
	t.Helper()
	var b strings.Builder
	for _, l := range panetest.Screen(t, p.View().Lines, p.pen, p.width, p.height) {
		b.WriteString(strings.TrimRight(l, " ") + "\n")
	}
	return b.String()
}

// links are the places of the links with the text that stands there.
func links(p *Pane) (out []string) {
	v := p.View()
	for _, at := range v.Places {
		if to, ok := at.Target.(linkTarget); ok {
			part := p.pen.Part(text.Code(v.Lines[at.Y].Plain()), at.X, at.X+at.W)
			out = append(out, text.Code(v.Lines[at.Y].Plain()).Slice(part.Start, part.End).String()+" "+to.url)
		}
	}
	return out
}

const pulls = "https://github.com/babarot/rexiew/pull/"

// TestNumbers has the number of each pull request be a link that leads to it,
// whatever the titles are, and nothing else be one.
func TestNumbers(t *testing.T) {
	titles := []string{
		"Plain", "日本語の題 and `code`", "`code`", "With a number (#99) in it", "A [link](https://example.com) and https://example.com",
		"# heading", "- item", "1. item", "> quote", "```", "| a |", "<details>", "***", "[x] done", "&nbsp;", strings.Repeat("long ", 30),
	}
	var want []string
	for i := range titles {
		want = append(want, fmt.Sprintf("(#%d) %s%d", i+1, pulls, i+1))
	}
	r := one(t, "0.5.0", titles...)
	r.Groups = append([]release.Group{{Name: text.Clean("# *A* group").Line(), Changes: []release.Change{{Title: text.Const("Without one")}}}}, r.Groups...)
	for _, w := range []int{200, 71, 40, 24} {
		p := whole(t, News{Notes: ready(t, r)}, w)
		if got := links(p); !slices.Equal(got, want) {
			t.Errorf("at %d the links are\n%s\nwant\n%s\nin\n%s", w, strings.Join(got, "\n"), strings.Join(want, "\n"), screen(t, p))
		}
	}
	p := whole(t, News{Notes: ready(t, r)}, 200)
	if s := screen(t, p); !strings.Contains(s, "• A [link](https://example.com) and https://example.com (#5)") || !strings.Contains(s, "# *A* group") {
		t.Errorf("the titles are not as they are written:\n%s", s)
	}
	for _, at := range p.View().Places {
		if link, bar := p.Press(p.View().Places.At(at.X, at.Y)); !strings.HasPrefix(link, pulls) || bar {
			t.Errorf("a press at %+v gives %q, %v", at, link, bar)
		}
	}
	if link, bar := p.Press(p.View().Places.At(3, 0)); link != "" || bar {
		t.Errorf("a press on a version gives %q, %v", link, bar)
	}
}

func TestSays(t *testing.T) {
	notes := ready(t, one(t, "0.5.0", "One"))
	failed := errors.New("no luck")
	for _, tt := range []struct {
		name string
		news News
		want string
	}{
		{"reading", News{}, " Reading the release notes…\n"},
		{"nothing", News{Notes: ready(t)}, ""},
		{"failed", News{Err: failed}, " The release notes could not be read.\n The releases are at\n " + release.Page + "\n"},
		{"no release", News{Err: fmt.Errorf("notes: %w", release.ErrNoRelease)}, " This rexiew was not built as a release, so it has no notes to show.\n The releases are at\n " + release.Page + "\n"},
		{"older ones", News{Err: failed, Notes: notes}, " The notes of the newest release could not be read.\n The releases are at\n " + release.Page + "\n\n v0.5.0  2026-12-20\n   New Features\n   • One (#1)\n"},
		{"settings", News{Notes: ready(t), Updated: release.Updated{To: version(t, "0.5.0"), Settings: []string{"diff.scrolloff", "b"}}},
			" New settings in v0.5.0\n   diff.scrolloff\n   b\n   rexiew config reference tells what they do\n\n"},
		{"one setting", News{Updated: release.Updated{To: version(t, "0.5.0"), Settings: []string{"diff.scrolloff"}}},
			" New settings in v0.5.0\n   diff.scrolloff\n   rexiew config reference diff.scrolloff tells what it does\n\n Reading the release notes…\n"},
	} {
		if got := screen(t, whole(t, tt.news, 100)); got != tt.want {
			t.Errorf("%s: it says\n%q, want\n%q", tt.name, got, tt.want)
		}
	}
	// A narrow one cuts nothing.
	p := whole(t, News{Err: failed}, 30)
	if got := links(p); len(got) != 2 || strings.Join(strings.Fields(strings.ReplaceAll(strings.Join(got, ""), " "+release.Page, "")), "") != release.Page {
		t.Errorf("the links are %q", got)
	}
}

func TestLongRelease(t *testing.T) {
	titles := slices.Repeat([]string{strings.Repeat("word ", 20)}, 1000)
	p := whole(t, News{Notes: ready(t, one(t, "0.5.0", titles...), one(t, "0.4.0", "The one before"))}, 200)
	if s := screen(t, p); !strings.Contains(s, "\n   …\n\n v0.4.0") {
		t.Error("it is not told that a release is cut")
	}
}

// TestRandom has the rows fit in every size, with every news.
func TestRandom(t *testing.T) {
	light := panetest.Mocha(t)
	all := []News{{}, {Err: errors.New("no luck")},
		{Notes: ready(t, one(t, "0.5.0", "日本語の題がここに", "👩\u200d💻 and `code`"), one(t, "0.4.0", strings.Repeat("a long title ", 9))), How: text.Const("update with Nix"),
			Updated: release.Updated{To: version(t, "0.5.0"), Settings: []string{"diff.scrolloff"}}}}
	for seed := range int64(25) {
		pick := panetest.Seeded(seed)
		p := New(light, draw.Pen{}, all[0])
		for range 40 {
			switch pick(7) {
			case 0:
				p.SetSize(pick(120), pick(50))
			case 1:
				p.SetSize(pick(30), pick(6))
			case 2, 3:
				p.SetNews(all[pick(len(all))])
			case 4:
				p.SetPen(draw.Pen{Widths: ansi.Method(pick(2))})
			case 5:
				if at := p.View().Places; len(at) > 0 {
					one := at[pick(len(at))]
					if link, bar := p.Press(at.At(one.X+pick(one.W), one.Y+pick(one.H))); link == "" && !bar {
						t.Fatalf("a press on %+v does nothing", one)
					}
				}
			default:
				p.Scroll(pick(60) - 30)
			}
			screen(t, p)
			for _, at := range p.View().Places {
				if at.X < 0 || at.Y < 0 || at.W < 1 || at.X+at.W > p.width || at.Y+at.H > p.height {
					t.Fatalf("%+v is outside of a pane of %d by %d", at, p.width, p.height)
				}
			}
			if p.top < 0 || p.top > max(len(p.lines)-p.height, 0) {
				t.Fatalf("the top is %d of %d lines, %d in sight", p.top, len(p.lines), p.height)
			}
		}
	}
}

func TestColors(t *testing.T) {
	dir := t.TempDir()
	c := release.New(release.Options{Dir: dir, Running: "0.4.0", Released: true})
	next := release.New(release.Options{Dir: dir, Running: "0.5.0", Released: true})
	styleOf := func(p *Pane, row, s string) draw.Style {
		t.Helper()
		for _, l := range p.View().Lines {
			if strings.Contains(l.Plain(), row) {
				for _, r := range l.Runs() {
					if strings.Contains(r.Text.String(), s) {
						return r.Style
					}
				}
			}
		}
		t.Fatalf("no %q in a row with %q:\n%s", s, row, screen(t, p))
		return draw.Style{}
	}
	if _, err := next.Started(t.Context(), nil); err != nil { // another pane has a newer version
		t.Fatal(err)
	}
	s, err := c.Status(true)
	if err != nil {
		t.Fatal(err)
	}
	p := whole(t, News{Status: s, How: text.Const("update with Nix"), Notes: ready(t, one(t, "0.6.0", "Six"), one(t, "0.5.0", "Five"), one(t, "0.4.0", "Four"))}, 80)
	in := p.theme.Plain
	for _, tt := range []struct {
		row, s string
		want   draw.Style
	}{
		{"v0.6.0  2026-12-20  not installed · update with Nix", "v0.6.0", draw.Style{Ink: in.Heading, Bold: true}},
		{"v0.6.0", "2026", draw.Style{Ink: in.Faint}},
		{"v0.6.0", "not installed", draw.Style{Ink: in.Added}},
		{"v0.6.0", "update with Nix", draw.Style{Ink: in.Faint}},
		{"v0.5.0  2026-12-20  installed · restart to use it", "installed", draw.Style{Ink: in.Added}},
		{"v0.4.0  2026-12-20  running", "running", draw.Style{Ink: in.Faint}},
		{"New Features", "New Features", draw.Style{Ink: in.Text, Bold: true}},
		{"Six", "Six", draw.Style{Ink: in.Text}},
		{"Six", "(#1)", draw.Style{Ink: in.Faint}},
	} {
		tt.want.Ground = in.Ground
		if got := styleOf(p, tt.row, tt.s); got != tt.want {
			t.Errorf("%q is %v, want %v", tt.s, got, tt.want)
		}
	}
}
