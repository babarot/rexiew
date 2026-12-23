package draw

import (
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
		if got := b.Press(tt.y); got != tt.want {
			t.Errorf("Press(%d) = %d, want %d", tt.y, got, tt.want)
		}
	}
	// The middle of the thumb goes to where the track is pressed.
	for y := 4; y < 18; y++ {
		from, size := Bar{b.Press(y), b.Room, b.Total}.thumb()
		if mid := 1 + from + size/2; mid != y {
			t.Errorf("Press(%d) puts the thumb at %d", y, mid)
		}
	}
	if got := (Bar{Top: 0, Room: 5, Total: 3}).Press(4); got != 0 {
		t.Errorf("a bar with nothing to scroll goes to %d", got)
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
		{"a bar", Bar{2, 3, 9}, 5, "bar", "2   ↑\na n…█\n4   ↓\n", Places{{0, 0, 4, 1, 2}, {0, 2, 4, 1, 4}, {4, 0, 1, 3, "bar"}}},
		{"none", Bar{2, 3, 9}, 5, nil, "2    \na no…\n4    \n", Places{{0, 0, 5, 1, 2}, {0, 2, 5, 1, 4}}},
		{"few rows", Bar{0, 3, 1}, 3, "bar", "0  \n   \n   \n", Places{{0, 0, 2, 1, 0}}},
		{"room for the bar only", Bar{0, 3, 9}, 1, "bar", "↑\n█\n↓\n", Places{{0, 0, 1, 3, "bar"}}},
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
		{0, 0, Hit{"pane", 0, 0}},
		{4, 2, Hit{"button", 0, 0}},
		{5, 2, Hit{"button", 1, 0}},
		{6, 2, Hit{"pane", 6, 2}},
		{4, 3, Hit{"pane", 4, 3}},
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
	if want := (Places{{0, 0, 11, 1, "add"}, {13, 0, 7, 1, "drop"}}); !slices.Equal(at, want) {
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
