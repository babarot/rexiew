package draw

import (
	"fmt"
	"image/color"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/theme"
)

var red = color.RGBA{0xff, 0, 0, 0xff}

func mocha(t testing.TB) *theme.Theme {
	t.Helper()
	th, err := theme.Choose(theme.Dark, "latte", "mocha", theme.Terminal{})
	if err != nil {
		t.Fatal(err)
	}
	return &th
}

func plain(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Plain() + "\n")
	}
	return b.String()
}

func TestWidth(t *testing.T) {
	for _, tt := range []struct {
		s             string
		apart, joined int // by character, and by what is seen as one
	}{
		{"", 0, 0},
		{"abc", 3, 3},
		{"日本語", 6, 6},
		{"e\u0301x", 2, 2},
		{"\u0301", 0, 0},
		{"👩\u200d💻", 4, 2},
	} {
		if got := (Pen{}).Width(text.Code(tt.s)); got != tt.apart {
			t.Errorf("Width(%q) = %d, want %d", tt.s, got, tt.apart)
		}
		if got := (Pen{ansi.GraphemeWidth}).Width(text.Code(tt.s)); got != tt.joined {
			t.Errorf("Width(%q) by graphemes = %d, want %d", tt.s, got, tt.joined)
		}
	}
}

func TestPart(t *testing.T) {
	for _, tt := range []struct {
		s        string
		from, to int
		want     string
		lead     int
	}{
		{"abcdef", 0, 3, "abc", 0},
		{"abcdef", 2, 4, "cd", 0},
		{"abcdef", 4, 20, "ef", 0},
		{"abcdef", 9, 20, "", 0},
		{"abcdef", 3, 3, "", 0},
		{"日本語", 0, 3, "日", 0},              // the second is cut in half, so left out
		{"日本語", 1, 4, "本", 1},              // the first is
		{"日本語", 1, 2, "", 1},               // half of one, and nothing else
		{"日本語", 3, 5, "", 1},               // two halves
		{"ae\u0301b", 0, 2, "ae\u0301", 0}, // an accent stays with its letter
	} {
		p := Pen{}.Part(text.Code(tt.s), tt.from, tt.to)
		got := text.Code(tt.s).Slice(p.Start, p.End)
		if got.String() != tt.want || p.Lead != tt.lead || p.Width != (Pen{}).Width(got) {
			t.Errorf("Part(%q, %d, %d) = %q %+v, want %q after %d", tt.s, tt.from, tt.to, got, p, tt.want, tt.lead)
		}
	}
}

func TestWrap(t *testing.T) {
	for _, tt := range []struct {
		s    string
		w    int
		want []string
	}{
		{"", 5, []string{""}},
		{"abc", 5, []string{"abc"}},
		{"abcde", 5, []string{"abcde"}},
		{"abcdefg", 5, []string{"abcde", "fg"}},
		{"return sum, nil", 12, []string{"return sum, ", "nil"}},
		{"call(first, second)", 14, []string{"call(first, ", "second)"}},
		{"a bcdefghijk", 8, []string{"a bcdefg", "hijk"}}, // the space is too far back
		{"日本語です", 5, []string{"日本", "語で", "す"}},
		{"日本", 1, []string{"日", "本"}},
		{"    ", 2, []string{"  ", "  "}},
	} {
		starts := Pen{}.Wrap(text.Code(tt.s), tt.w)
		var got []string
		for i, at := range starts {
			end := len(tt.s)
			if i+1 < len(starts) {
				end = starts[i+1]
			}
			got = append(got, tt.s[at:end])
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("Wrap(%q, %d) = %q, want %q", tt.s, tt.w, got, tt.want)
		}
	}
}

func TestWrapWords(t *testing.T) {
	for _, tt := range []struct {
		s    string
		w    int
		want []string
	}{
		{"", 5, []string{""}},
		{"hello world", 5, []string{"hello", "world"}},
		{"hello  world", 6, []string{"hello", "world"}},
		{"up to 50,000 lines", 9, []string{"up to", "50,000", "lines"}},
		{"abcdefgh ij", 4, []string{"abcd", "efgh", "ij"}},
		{"長い文です", 4, []string{"長い", "文で", "す"}},
	} {
		var got []string
		for _, l := range (Pen{}).WrapWords(text.Code(tt.s), tt.w) {
			got = append(got, l.String())
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("WrapWords(%q, %d) = %q, want %q", tt.s, tt.w, got, tt.want)
		}
	}
}

func TestFit(t *testing.T) {
	line := Pen{}.Line(Run{text.Code("ab"), Style{}}, Run{text.Code("日本"), Style{Ink: red, Bold: true}})
	for w, want := range []string{"", "…", "a…", "ab…", "ab… ", "ab日…", "ab日本", "ab日本 "} {
		got := Pen{}.Fit(line, w, nil)
		if got.Plain() != want || got.Width() != w {
			t.Errorf("Fit to %d = %q, %d wide, want %q", w, got.Plain(), got.Width(), want)
		}
	}
	// The mark of a cut is in the color of what is cut.
	runs := Pen{}.Fit(line, 5, nil).Runs()
	if last := runs[len(runs)-1]; last.Text.String() != "…" || last.Ink != red {
		t.Errorf("the cut ends with %+v", last)
	}
}

func TestLineString(t *testing.T) {
	l := Pen{}.Line(
		Run{text.Code("a"), Style{}},
		Run{text.Code("b"), Style{Ink: ansi.Red, Ground: red, Bold: true, Italic: true}},
		Run{text.Code("c"), Style{Ink: red}},
		Run{text.Code(""), Style{Ink: red}},
		Run{text.Code("d"), Style{}},
	)
	want := "a\x1b[1;3;31;48;2;255;0;0mb\x1b[m\x1b[38;2;255;0;0mc\x1b[md"
	if got := l.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestFrame(t *testing.T) {
	title := []Run{{Text: text.Code("cart/cart.go")}, {Text: text.Code("  +14")}}
	right := []Label{{Run{Text: text.Code("edit")}, 1}, {Run{Text: text.Code(" · ")}, nil}, {Run{Text: text.Code("delete")}, 2}}
	inside := []Line{Pen{}.Line(Run{Text: text.Code("日本語日本語日本語日本語日本語日本語日本語日本語")}), {}, {}, Pen{}.Line(Run{Text: text.Code("not seen")})}
	for _, tt := range []struct {
		name string
		f    Frame
		w    int
		want string
	}{
		{"title", Frame{Title: title}, 24, `
╭ cart/cart.go  +14 ───╮
│日本語日本語日本語日… │
│                      │
╰──────────────────────╯
`},
		{"square, no title", Frame{Shape: Square}, 8, `
┌──────┐
│日本… │
│      │
└──────┘
`},
		{"buttons", Frame{Title: title, Right: right}, 40, `
╭ cart/cart.go  +14 ─── edit · delete ─╮
`},
		{"the title is cut first", Frame{Title: title, Right: right}, 26, `
╭ cart/…─ edit · delete ─╮
`},
		{"no room for buttons", Frame{Title: title, Right: right}, 16, `
╭ cart/cart.g…─╮
`},
	} {
		h := strings.Count(tt.want, "\n") - 1
		lines, at := Pen{}.Frame(tt.f, tt.w, max(h, 2), inside)
		got := "\n" + plain(lines[:h])
		if got != tt.want {
			t.Errorf("%s:%s\nwant:%s", tt.name, got, tt.want)
		}
		for _, p := range at {
			word := map[any]string{1: "edit", 2: "delete"}[p.Target]
			if s := cells(lines[0], p.X, p.W); s != word {
				t.Errorf("%s: the place of %s is on %q", tt.name, word, s)
			}
		}
		if want := strings.Contains(tt.want, "edit"); want != (len(at) == 2) {
			t.Errorf("%s: %d places", tt.name, len(at))
		}
	}
	for w := range 12 {
		for h := range 5 {
			lines, _ := Pen{}.Frame(Frame{Title: title, Right: right}, w, h, inside)
			if w > 0 && len(lines) != h {
				t.Errorf("%dx%d has %d lines", w, h, len(lines))
			}
			for _, l := range lines {
				if l.Width() != w {
					t.Errorf("%dx%d has a line %d wide: %q", w, h, l.Width(), l.Plain())
				}
			}
		}
	}
}

func cells(l Line, x, w int) string {
	t := text.Code(l.Plain())
	p := Pen{}.Part(t, x, x+w)
	return t.Slice(p.Start, p.End).String()
}

func TestQuiet(t *testing.T) {
	got := Quiet([]Run{{text.Code("a"), Style{Ink: red, Bold: true}}}, ansi.Blue)
	if want := []Run{{text.Code("a"), Style{Ink: ansi.Blue}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Quiet = %+v, want %+v", got, want)
	}
}

func TestBar(t *testing.T) {
	th := mocha(t)
	draw := func(b Bar) string {
		var s strings.Builder
		for y := range b.Room {
			s.WriteString(b.Cell(y, th).Plain())
		}
		return s.String()
	}
	for _, tt := range []struct {
		b    Bar
		want string
	}{
		{Bar{0, 6, 6}, "      "},
		{Bar{0, 6, 0}, "      "},
		{Bar{0, 2, 9}, "  "}, // no room for the arrows and a thumb
		{Bar{0, 3, 9}, "↑█↓"},
		{Bar{0, 7, 14}, "↑███││↓"},
		{Bar{7, 7, 14}, "↑││███↓"},
		{Bar{0, 10, 1000}, "↑█│││││││↓"},
		{Bar{1, 10, 1000}, "↑│█││││││↓"}, // not at the start any more
		{Bar{989, 10, 1000}, "↑││││││█│↓"},
		{Bar{990, 10, 1000}, "↑│││││││█↓"},
	} {
		if got := draw(tt.b); got != tt.want {
			t.Errorf("%+v = %q, want %q", tt.b, got, tt.want)
		}
	}
	// An arrow is lit while there is more on its side.
	for _, tt := range []struct {
		top      int
		up, down color.Color
	}{{0, th.Plain.Faint, th.Arrow}, {3, th.Arrow, th.Arrow}, {7, th.Arrow, th.Plain.Faint}} {
		b := Bar{tt.top, 7, 14}
		if up, down := b.Cell(0, th).Runs()[0].Ink, b.Cell(6, th).Runs()[0].Ink; up != tt.up || down != tt.down {
			t.Errorf("at %d the arrows are %v and %v", tt.top, up, down)
		}
	}
}

func TestBarPress(t *testing.T) {
	b := Bar{Top: 40, Room: 22, Total: 122} // the thumb takes 4 of 20
	for _, tt := range []struct{ y, want int }{
		{0, 39}, {21, 41}, {1, 0}, {20, 100}, {-5, 39}, {99, 41},
	} {
		if got := b.Press(Hit{Y: tt.y}); got != tt.want {
			t.Errorf("Press(%d) = %d, want %d", tt.y, got, tt.want)
		}
	}
	// The middle of the thumb goes to where the track is pressed, and the thumb
	// itself stays where it is.
	at, _ := b.thumb()
	for y := 4; y < 18; y++ {
		from, size := Bar{b.Press(Hit{Y: y}), b.Room, b.Total}.thumb()
		want := y - size/2 - 1
		if y-1 >= at && y-1 < at+size {
			want = at
		}
		if from != want {
			t.Errorf("Press(%d) has the thumb begin at %d, want %d", y, from, want)
		}
	}
	if got := (Bar{Top: 0, Room: 5, Total: 3}).Press(Hit{Y: 4}); got != 0 {
		t.Errorf("a bar with nothing to scroll goes to %d", got)
	}
}

// TestGrip drags the thumb by each part of it, of bars of every kind.
func TestGrip(t *testing.T) {
	for _, total := range []int{4, 5, 7, 12, 40, 1_000, 200_000} {
		for room := 3; room < min(total, 40); room++ {
			last := total - room
			for _, top := range []int{0, 1, last / 3, last - 1, last} {
				b := Bar{Top: top, Room: room, Total: total}
				from, size := b.thumb()
				span := room - 2 - size
				for part := range size {
					grip := &Grip{}
					press := func(y int) int {
						b.Top = b.Press(Hit{Y: y, Grip: grip})
						return b.Top
					}
					y := 1 + from + part
					if got := press(y); got != top || !grip.Held() {
						t.Fatalf("%+v pressed on the thumb goes to %d, held %v", b, got, grip.Held())
					}
					before := -1
					for to := y - from - 3; to <= y+span-from+3; to++ {
						got := press(to)
						if got < before || got > last {
							t.Fatalf("%+v dragged from %d to %d is at %d, after %d", b, y, to, got, before)
						}
						before = got
						now, _ := b.thumb()
						if want := from + to - y; want > 0 && want < span && now != want {
							t.Fatalf("%+v dragged from %d to %d has the thumb at %d, not %d", b, y, to, now, want)
						}
					}
					if before != last {
						t.Errorf("%+v dragged down ends at %d", b, before)
					}
					if got := press(-1_000); got != 0 {
						t.Errorf("%+v dragged up ends at %d", b, got)
					}
					if got := press(y); got != top {
						t.Errorf("%+v is at %d back where it was pressed at %d", b, got, top)
					}
				}
			}
		}
	}
	// The arrows and a bar with nothing to scroll give nothing to hold.
	for _, tt := range []struct {
		b Bar
		y int
	}{{Bar{3, 10, 40}, 0}, {Bar{3, 10, 40}, 9}, {Bar{0, 10, 10}, 4}} {
		grip := &Grip{}
		if tt.b.Press(Hit{Y: tt.y, Grip: grip}); grip.Held() {
			t.Errorf("%+v is held at %d", tt.b, tt.y)
		}
	}
	// On the track the thumb comes to the mouse, and is held there.
	b, grip := Bar{Top: 40, Room: 22, Total: 122}, &Grip{}
	b.Top = b.Press(Hit{Y: 12, Grip: grip})
	was, _ := b.thumb()
	b.Top = b.Press(Hit{Y: 14, Grip: grip})
	if now, _ := b.thumb(); now != was+2 {
		t.Errorf("two rows down the thumb went from %d to %d", was, now)
	}
	// What is behind it can have become shorter meanwhile.
	b.Total = 30
	if got := b.Press(Hit{Y: 14, Grip: grip}); got < 0 || got > 8 {
		t.Errorf("in a shorter text it goes to %d", got)
	}
}

// TestReach tells whose each cell of a row is: that of a button, by its letter,
// or of the row itself.
func TestReach(t *testing.T) {
	for _, tt := range []struct{ name, row, buttons, want string }{
		{"up to three to each side", "     a     ", "a", "  aaaaaaa  "},
		{"the edge of the screen", " a ", "a", "aaa"},
		{"the nearer of two", "a  b", "ab", "aabb"},
		{"the middle to the left", "a   b", "ab", "aaabb"},
		{"one blank to the left", "a b", "ab", "aab"},
		{"no blank between", "ab", "ab", "ab"},
		{"far apart", "a         b", "ab", "aaaa   bbbb"},
		{"the dot between hints", "aa · bb", "ab", "aaaabbb"},
		{"not over words", "  x a x  a", "a", "   aaa aaa"},
		{"not over a frame", "│  a ─╯", "a", " aaaa  "},
		{"wide characters", "日 a 本", "a", "  aaa  "},
	} {
		line := Pen{}.Line(Run{Text: text.Code(tt.row)})
		width := line.Width()
		places := Places{{W: width, H: 1, Target: " "}}
		x := 0
		for _, r := range tt.row {
			w := Pen{}.Width(text.Code(string(r)))
			if strings.ContainsRune(tt.buttons, r) {
				places = append(places, Place{X: x, W: w, H: 1, Target: string(r), Small: true})
			}
			x += w
		}
		slices.Reverse(places[1:]) // whatever order they are in
		got := ""
		for x := range width {
			got += fmt.Sprint(Pen{}.Reach([]Line{line}, places, 3).At(x, 0).Target)
		}
		if got != tt.want {
			t.Errorf("%s: %q has the buttons\n%q, want\n%q", tt.name, tt.row, got, tt.want)
		}
	}
	// A place that is no button stays, and so does what is out of sight.
	at := Places{{X: 2, W: 1, H: 1, Target: "row"}, {X: 2, Y: 5, W: 1, H: 1, Small: true}, {X: 2, Y: -1, W: 1, H: 1, Small: true}, {X: 90, W: 2, H: 1, Small: true}}
	if got := (Pen{}).Reach([]Line{Blank(9, nil)}, at, 3); !slices.Equal(got, at) {
		t.Errorf("Reach = %+v, want %+v", got, at)
	}
}

func TestBarReach(t *testing.T) {
	for _, tt := range []struct {
		b         Bar
		row, want int
	}{
		{Bar{10, 5, 40}, 12, 10}, // in sight already
		{Bar{10, 5, 40}, 9, 9},
		{Bar{10, 5, 40}, 15, 11},
		{Bar{10, 5, 40}, 39, 35},
		{Bar{38, 5, 40}, 39, 35}, // no empty rows at the end
		{Bar{3, 5, 4}, 3, 0},
		{Bar{0, 5, 0}, 0, 0},
	} {
		if got := tt.b.Reach(tt.row); got != tt.want {
			t.Errorf("%+v reaches %d from %d, want %d", tt.b, tt.row, got, tt.want)
		}
	}
}

func TestRows(t *testing.T) {
	th := mocha(t)
	row := func(n, w int) (Line, any) {
		if n == 3 {
			return Pen{}.Line(Run{Text: text.Const("a note too long")}), nil
		}
		return Pen{}.Line(Run{Text: text.Int(n)}), n
	}
	for _, tt := range []struct {
		name   string
		b      Bar
		w      int
		onBar  any
		want   string
		places Places
	}{
		{"a bar", Bar{2, 3, 9}, 5, "bar", "2   ↑\na n…█\n4   ↓\n", Places{{0, 0, 4, 1, 2, false}, {0, 2, 4, 1, 4, false}, {4, 0, 1, 3, "bar", false}}},
		{"none", Bar{2, 3, 9}, 5, nil, "2    \na no…\n4    \n", Places{{0, 0, 5, 1, 2, false}, {0, 2, 5, 1, 4, false}}},
		{"few rows", Bar{0, 3, 1}, 3, "bar", "0  \n   \n   \n", Places{{0, 0, 2, 1, 0, false}}},
		{"room for the bar only", Bar{0, 3, 9}, 1, "bar", "↑\n█\n↓\n", Places{{0, 0, 1, 3, "bar", false}}},
		{"no width", Bar{0, 2, 9}, 0, "bar", "\n\n", nil},
	} {
		v := Pen{}.Rows(tt.b, tt.w, th, tt.onBar, row)
		if got := plain(v.Lines); got != tt.want || !reflect.DeepEqual(v.Places, tt.places) {
			t.Errorf("%s: got %q and %+v, want %q and %+v", tt.name, got, v.Places, tt.want, tt.places)
		}
	}
}

func TestCutStart(t *testing.T) {
	for _, tt := range []struct {
		w    int
		want string
	}{{9, "cart/日本"}, {8, "…rt/日本"}, {7, "…t/日本"}, {4, "…本"}, {3, "…本"}, {2, "…"}, {1, ""}, {0, ""}} {
		if got := (Pen{}).CutStart(text.Name("cart/日本"), tt.w).String(); got != tt.want {
			t.Errorf("in %d cells it is %q, want %q", tt.w, got, tt.want)
		}
	}
}

func TestPlaces(t *testing.T) {
	inner := Places{{X: 1, Y: 0, W: 2, H: 1, Target: "button"}}
	ps := append(Places{{W: 10, H: 5, Target: "pane"}}, inner.Move(3, 2)...)
	for _, tt := range []struct {
		x, y int
		want Hit
	}{
		{0, 0, Hit{Target: "pane", X: 0, Y: 0}},
		{4, 2, Hit{Target: "button", X: 0, Y: 0}},
		{5, 2, Hit{Target: "button", X: 1, Y: 0}},
		{6, 2, Hit{Target: "pane", X: 6, Y: 2}},
		{4, 3, Hit{Target: "pane", X: 4, Y: 3}},
		{10, 0, Hit{}},
		{0, -1, Hit{}},
	} {
		if got := ps.At(tt.x, tt.y); got != tt.want {
			t.Errorf("At(%d, %d) = %v, want %v", tt.x, tt.y, got, tt.want)
		}
	}
	if inner[0].X != 1 {
		t.Error("Move changed what it was given")
	}
}

func TestButton(t *testing.T) {
	th := mocha(t)
	l, at := Pen{}.Labels(Button(text.Const("+ comment"), th.Button, "add"), Label{Run: Run{Text: text.Const("  ")}},
		Button(text.Const("clear"), th.ButtonFaint, "drop"))
	if got := l.Plain(); got != " + comment    clear " {
		t.Errorf("drawn as %q", got)
	}
	if want := (Places{{0, 0, 11, 1, "add", true}, {13, 0, 7, 1, "drop", true}}); !slices.Equal(at, want) {
		t.Errorf("places = %v, want %v", at, want)
	}
	if got := l.Runs()[0]; got.Ink != th.Button.Text || got.Ground != th.Button.Ground {
		t.Errorf("the button is %+v", got)
	}
}

// TestRandomText cuts and wraps made-up text of odd characters, and measures
// the result as the terminal would.
func TestRandomText(t *testing.T) {
	odd := []string{"a", " ", "(", ",", "\t", "日", "e\u0301", "\u0301", "\u200d", "\ufe0f", "👩\u200d💻", "👨\u200d👩\u200d👧\u200d👦",
		"🇯🇵", "🇯", "\u202e", "\x1b[31m", "\xff", "\u0e33", "स्ते", "\u0d4e", "각", "#\ufe0f\u20e3", "\u00ad", "\ufdfd"}
	r := rand.New(rand.NewSource(1))
	for range 2000 {
		p := Pen{ansi.Method(r.Intn(2))}
		var runs []Run
		for range r.Intn(4) {
			var s strings.Builder
			for range r.Intn(8) {
				s.WriteString(odd[r.Intn(len(odd))])
			}
			style := Style{}
			if r.Intn(2) == 0 {
				style.Ink = red
			}
			runs = append(runs, Run{text.Code(s.String()), style})
		}
		l := p.Line(runs...)
		w := r.Intn(14)
		fit := p.Fit(l, w, nil)
		if got := p.Widths.StringWidth(fit.String()); got != w || fit.Width() != w {
			t.Fatalf("%q fit to %d is %d wide and says %d: %q", l.Plain(), w, got, fit.Width(), fit.String())
		}
		for _, run := range runs {
			w := max(w, 1)
			starts := p.Wrap(run.Text, w)
			for i, at := range starts {
				end := len(run.Text.String())
				if i+1 < len(starts) {
					end = starts[i+1]
				}
				row := run.Text.Slice(at, end)
				if n, _ := p.next(row.String() + " "); p.Width(row) > w && n < len(row.String()) {
					t.Fatalf("Wrap(%q, %d) has the row %q", run.Text, w, row)
				}
			}
			for _, row := range p.WrapWords(run.Text, w) {
				if n, _ := p.next(row.String() + " "); p.Width(row) > w && n < len(row.String()) {
					t.Fatalf("WrapWords(%q, %d) has the row %q", run.Text, w, row)
				}
			}
		}
	}
}

func TestGrouped(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 20431: "20,431", 1234567: "1,234,567", -100: "-100", -1000: "-1,000"} {
		if got := Grouped(n).String(); got != want {
			t.Errorf("Grouped(%d) = %q, want %q", n, got, want)
		}
	}
}
