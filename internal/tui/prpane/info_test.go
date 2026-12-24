package prpane

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

func person(name string) forge.Person {
	return forge.Person{Name: text.Clean(name).Line(), URL: forge.ParseLink("https://x.test/people/" + name)}
}

// infoOf is one with something of everything, all by the same name.
func infoOf(name string) forge.Info {
	one := text.Clean(name).Line()
	who := forge.Person{Name: one, URL: forge.ParseLink("https://x.test/one")}
	return forge.Info{Updated: noon.Add(-30 * time.Minute),
		Reviewers: []forge.Reviewer{{Person: who, Says: forge.ChangesRequested}, {Person: who, Says: forge.Approved}, {Person: who}, {Person: who, Waiting: true}},
		Assignees: []forge.Person{who},
		Labels:    []forge.Label{{Name: one, Color: color.RGBA{0xa2, 0xee, 0xef, 0xff}}, {Name: one}, {Name: text.Const("cart"), Color: color.RGBA{0x70, 0x57, 0xff, 0xff}}},
		Milestone: forge.Milestone{Title: one, Due: time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC), URL: who.URL},
		Closes:    []forge.Issue{{Name: text.Const("#38"), Title: one, URL: who.URL}},
		Size:      forge.Size{Files: 5, Added: 1084, Deleted: 12, Commits: 1},
	}
}

func rowsOf(v draw.View) []string {
	return strings.Split(strings.TrimRight(shown(v), "\n"), "\n")
}

// TestInfo has all of it in order, and what is always there says so when there is
// none, or when that is not known.
func TestInfo(t *testing.T) {
	p := pane(t, &forge.PR{Info: infoOf("mika")}, 100, 40)
	p.SetInfoSize(30, 40)
	is := func(p *Pane, want ...string) {
		t.Helper()
		if got := rowsOf(p.InfoView()); !slices.Equal(got, want) {
			t.Errorf("it is\n%s\nand not\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	is(p, " Reviewers",
		" ✗ mika               changes", " ✓ mika              approved", " ◌ mika             commented", " ● mika               waiting", "",
		" Assignees", " mika", "",
		" Labels", "  mika   mika   cart", "",
		" Milestone", " mika         due Jan 9, 2027", "",
		" Closes", " #38 mika", "",
		" Changes", " 5 files  +1,084 -12", " 1 commit", " updated 30m ago")
	p = pane(t, &forge.PR{}, 100, 40)
	is(p, " Reviewers", " none", "", " Assignees", " none", "", " Labels", " none")
	p = pane(t, &forge.PR{Unread: []forge.Part{forge.PartInfo}}, 100, 40)
	is(p, " Reviewers", " not read", "", " Assignees", " not read", "", " Labels", " not read", "", " Changes", " not read")
	p.Set(nil)
	is(p, "")
	if p.PressInfo(p.InfoView().Places.At(2, 1)) != Nothing {
		t.Error("something is pressed where nothing is")
	}
	p = pane(t, &forge.PR{Info: infoOf("mika")}, 100, 40)
	p.SetInfoSize(120, 40)
	want(t, shown(p.InfoView()), " ✗ mika"+strings.Repeat(" ", 27)+"changes\n")
	// A name as long as can be leaves how it stands to be read.
	p = pane(t, &forge.PR{Info: infoOf(strings.Repeat("長い", 50))}, 100, 40)
	p.SetInfoSize(30, 40)
	want(t, shown(p.InfoView()), "…  changes\n", "… approved\n", "due Jan 9, 2027\n")
}

// TestReviewers has one who is asked again keep the last answer, and nobody be waited
// for when it is over.
func TestReviewers(t *testing.T) {
	again := func(name string) *forge.PR {
		return &forge.PR{Info: forge.Info{Reviewers: []forge.Reviewer{
			{Person: person(name), Says: forge.Approved, Waiting: true}, {Person: person(name), Says: forge.ChangesRequested, Waiting: true}, {Person: person(name), Waiting: true}}}}
	}
	for _, c := range []struct {
		name  string
		state forge.State
		want  []string
	}{
		{"mika", forge.Open, []string{" ● mika     approved, waiting", " ● mika      changes, waiting", " ● mika               waiting"}},
		{"mika-the-long", forge.Open, []string{" ● mika-the-long     approved", " ● mika-the-long      changes", " ● mika-the-long      waiting"}},
		{"mika", forge.Merged, []string{" ✓ mika              approved", " ✗ mika               changes", " - mika             no review"}},
		{"mika", forge.Closed, []string{" ✓ mika              approved", " ✗ mika               changes", " - mika             no review"}},
	} {
		pr := again(c.name)
		pr.State = c.state
		p := pane(t, pr, 100, 40)
		p.SetInfoSize(30, 40)
		if got := rowsOf(p.InfoView())[1:4]; !slices.Equal(got, c.want) {
			t.Errorf("%s, %s:\n%s\nand not\n%s", c.name, c.state, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
		want(t, shown(narrow(t, pr, 50, 40).BodyView()), "✗1 ✓1\n")
	}
}

// TestInfoPartly shows what could be read, and tells that it may not be all.
func TestInfoPartly(t *testing.T) {
	pr := &forge.PR{Unread: []forge.Part{forge.PartInfo}, Info: forge.Info{Assignees: []forge.Person{person("ken")}}}
	p := pane(t, pr, 100, 40)
	if got, want := rowsOf(p.InfoView()), []string{" Reviewers", " not read", "", " Assignees", " ken", "", " Labels", " not read", "", " Changes", " not read", "", " Not read", " some of this"}; !slices.Equal(got, want) {
		t.Errorf("it is\n%s", strings.Join(got, "\n"))
	}
	p = narrow(t, pr, 50, 60)
	want(t, shown(p.BodyView()), "not all read")
	tap(t, p, "Info")
	want(t, shown(p.BodyView()), " assignees  ken\n", " not read   some of this\n")
}

// TestDueIsADay has the day of the forge west of it too.
func TestDueIsADay(t *testing.T) {
	west := time.FixedZone("west", -8*3600)
	pr := &forge.PR{Info: forge.Info{Milestone: forge.Milestone{Title: text.Const("v1"), Due: time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC).In(west)}}}
	want(t, shown(pane(t, pr, 100, 40).InfoView()), "due Jan 9")
}

// TestNoneIsNotAName tells the words of rexiew from the same ones of others.
func TestNoneIsNotAName(t *testing.T) {
	look := func(info forge.Info, row int) draw.Style {
		p := pane(t, &forge.PR{Info: info}, 100, 40)
		for _, r := range p.InfoView().Lines[row].Runs() {
			if strings.Contains(r.Text.String(), "none") {
				return r.Style
			}
		}
		t.Fatalf("no none in row %d:\n%s", row, shown(p.InfoView()))
		return draw.Style{}
	}
	ours := look(forge.Info{}, 7)
	if !ours.Italic {
		t.Error("it is not in italics")
	}
	for _, l := range []forge.Label{{Name: text.Const("none")}, {Name: text.Const("none"), Color: color.RGBA{0x1e, 0x1e, 0x2e, 0xff}}} {
		if theirs := look(forge.Info{Labels: []forge.Label{l}}, 7); theirs.Italic || theirs.Ink == ours.Ink {
			t.Errorf("a label called none looks as no label does: %+v", theirs)
		}
	}
	if theirs := look(forge.Info{Assignees: []forge.Person{person("none")}}, 4); theirs == ours {
		t.Error("one who is called none looks as nobody does")
	}
}

func TestInfoPresses(t *testing.T) {
	p := pane(t, &forge.PR{Info: infoOf("mika")}, 100, 40)
	at := func(s string) draw.Hit {
		t.Helper()
		v := p.InfoView()
		y := slices.IndexFunc(rowsOf(v), func(l string) bool { return strings.Contains(l, s) })
		if y < 0 {
			t.Fatalf("no %q in:\n%s", s, shown(v))
		}
		return v.Places.At(3, y)
	}
	for s, did := range map[string]Did{"✗ mika": Leads, "due": Leads, "#38": Leads, " Changes": Compares, "5 files": Compares, "1 commit": Compares, "updated": Nothing, "cart": Nothing, "Reviewers": Nothing} {
		h := at(s)
		if got := p.PressInfo(h); got != did {
			t.Errorf("%s does %v, want %v", s, got, did)
		}
		if url, what := Leading(h); (did == Leads) != (url == forge.ParseLink("https://x.test/one") && what != text.Line{}) {
			t.Errorf("%s leads to %q, %q", s, url, what)
		}
	}
	// One without an address leads nowhere.
	p = pane(t, &forge.PR{Info: forge.Info{Assignees: []forge.Person{{Name: text.Const("mika")}}}}, 100, 40)
	if got := p.PressInfo(at("mika")); got != Nothing {
		t.Errorf("without an address it does %v", got)
	}
}

func TestInfoScrolls(t *testing.T) {
	p := pane(t, &forge.PR{Number: 1, Info: infoOf("mika")}, 100, 40)
	p.SetInfoSize(30, 8)
	want(t, shown(p.InfoView()), "Reviewers", "↓")
	p.ScrollInfo(3)
	if got := rowsOf(p.InfoView())[0]; !strings.HasPrefix(got, " ◌ mika") {
		t.Errorf("the first row is %q", got)
	}
	p.ScrollInfo(100)
	want(t, shown(p.InfoView()), "updated 30m ago")
	p.ScrollInfo(-1)
	wantNot(t, shown(p.InfoView()), "updated")
	p.ScrollInfo(100)
	// Read again there is less of it, and then it is another pull request.
	p.Set(ready(t, &forge.PR{Number: 1}, p.ready))
	want(t, shown(p.InfoView()), "none")
	p.Set(ready(t, &forge.PR{Number: 2, Info: infoOf("ren")}, nil))
	want(t, shown(p.InfoView()), "Reviewers")
	if did := p.PressInfo(p.InfoView().Places.At(29, 7)); did != Scrolled {
		t.Errorf("a press on the scrollbar does %v", did)
	}
	want(t, shown(p.InfoView()), "✗ ren")
	wantNot(t, shown(p.InfoView()), "Reviewers")
}

// TestInfoBand has the same in the text of a narrow screen, folded at first.
func TestInfoBand(t *testing.T) {
	pr := many()
	pr.Info = infoOf("mika")
	p := narrow(t, pr, 50, 300)
	all := shown(p.BodyView())
	want(t, all, "▸ Info                           ✗1 ✓1 3 labels")
	if strings.Index(all, "Info") > strings.Index(all, "Description") || strings.Index(all, "Info") < strings.Index(all, "A title") {
		t.Errorf("it is not below the title:\n%s", all)
	}
	wantNot(t, all, "mika")
	if did, _ := tap(t, p, "Info"); did != Toggled {
		t.Errorf("a tap on it did %v", did)
	}
	want(t, shown(p.BodyView()), "▾ Info", " reviewers  ✗ mika changes\n", "            ✓ mika approved\n", " assignees  mika\n", " labels      mika   mika   cart\n",
		" milestone  mika due Jan 9, 2027\n", " closes     #38 mika\n", " changes    5 files  +1,084 -12\n")
	for s, did := range map[string]Did{"#38": Leads, "5 files": Compares, "assignees": Nothing, "cart": Nothing} {
		if got, _ := tap(t, p, s); got != did {
			t.Errorf("a tap on %s did %v, want %v", s, got, did)
		}
		chosen(t, p, "description")
	}
	// It is not there where it has a pane, and is as it was after that.
	p.SetBodySize(100, 300, false)
	wantNot(t, shown(p.BodyView()), "Info", "mika")
	p.SetBodySize(50, 300, true)
	want(t, shown(p.BodyView()), "▾ Info")
	tap(t, p, "Info")
	if got := shown(p.BodyView()); got != all {
		t.Errorf("folded again it is\n%s", got)
	}
	want(t, shown(narrow(t, &forge.PR{Unread: []forge.Part{forge.PartInfo}}, 50, 30).BodyView()), "▸ Info                                 not read")
}
