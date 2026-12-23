package field

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

const (
	family = "👨\u200d👩\u200d👧\u200d👦"
	accent = "e\u0301"
	flag   = "🇯🇵"
)

// marked is the text with "|" where the cursor is.
func marked(f *Field) string {
	at := f.stops[f.cursor].at
	return f.text[:at] + "|" + f.text[at:]
}

// from is a field with the text of s, and the cursor at the "|" in it.
func from(t testing.TB, s string, width, rows int) *Field {
	t.Helper()
	before, after, ok := strings.Cut(s, "|")
	if !ok {
		t.Fatalf("%q has no cursor", s)
	}
	f := New(1000)
	f.SetSize(width, rows)
	f.SetText(before + after)
	f.goTo(f.stopAt(len(before)))
	return f
}

// TestKeys presses keys one after another.
func TestKeys(t *testing.T) {
	for _, tt := range []struct{ name, start, keys, want string }{
		{"by character", "ab|c", "left left left", "|abc"},
		{"and on", "a|b", "right right ctrl+b", "a|b"},
		{"over an emoji of several parts", "a" + family + "|b", "left", "a|" + family + "b"},
		{"over an accent", accent + "|", "left", "|" + accent},
		{"over a flag", "|" + flag + flag, "right", flag + "|" + flag},
		{"over a wide character", "|日本", "right", "日|本"},
		{"over a newline", "a\n|b", "left", "a|\nb"},
		{"by word", "one two, three|", "alt+left alt+b", "one |two, three"},
		{"by word, on", "|one, two three", "alt+right ctrl+right", "one, two| three"},
		{"by word, over lines", "one\n\n  |two", "alt+left", "|one\n\n  two"},
		{"by word, over names", "|foo.Bar_9(x)", "alt+f alt+f", "foo.Bar_9|(x)"},
		{"by word where there are no spaces", "カートの中身を確認|", "alt+left alt+left alt+left", "カートの|中身を確認"},
		{"to the ends of the line", "a\nb|c\nd", "ctrl+a", "a\n|bc\nd"},
		{"to the ends of the line", "a\nb|c\nd", "end end", "a\nbc|\nd"},
		{"to the ends of the text", "a\nb|c\nd", "ctrl+home", "|a\nbc\nd"},
		{"to the ends of the text", "a\nb|c\nd", "alt+>", "a\nbc\nd|"},
		{"up and down keep the column", "long line\nx\nlonger li|ne", "up up", "long line|\nx\nlonger line"},
		{"down again", "long l|ine\nx\nlonger line", "down down", "long line\nx\nlonger| line"},
		{"up from the first row", "ab|c", "up", "|abc"},
		{"down from the last row", "ab|c", "down", "abc|"},
		{"up among wide characters", "日本語\nabcd|", "up", "日本|語\nabcd"},
		{"delete back", "日本|語", "backspace", "日|語"},
		{"delete an emoji", family + "|", "backspace", "|"},
		{"delete a letter with its accent", "x" + accent + "|y", "backspace", "x|y"},
		{"delete a newline", "a\n|b", "ctrl+h", "a|b"},
		{"delete on", "a|bc", "delete ctrl+d ctrl+d", "a|"},
		{"delete at the start", "|a", "backspace", "|a"},
		{"cut a word", "one two  |three", "ctrl+w", "one |three"},
		{"cut a word on", "one| two three", "alt+d", "one| three"},
		{"cut to the start of the line", "a\nbc|d", "ctrl+u", "a\n|d"},
		{"and the newline", "a\n|d", "ctrl+u", "a|d"},
		{"cut to the end of the line", "a|bc\nd", "ctrl+k", "a|\nd"},
		{"and the newline", "a|\nd", "ctrl+k", "a|d"},
		{"put it back", "one two|", "ctrl+w ctrl+y ctrl+y", "one twotwo|"},
		{"put back all that was cut in a row", "one two three|", "ctrl+w ctrl+w ctrl+y", "one two three|"},
		{"also when cut on", "|one two three", "alt+d alt+d end ctrl+y", " threeone two|"},
		{"only what was cut in a row", "one two|", "ctrl+w left ctrl+w ctrl+y", "one| "},
		{"what is deleted is not cut", "one two|", "ctrl+w backspace ctrl+y", "onetwo|"},
		{"a new line", "a|b", "ctrl+j alt+enter shift+enter", "a\n\n\n|b"},
	} {
		f := from(t, tt.start, 40, 0)
		for k := range strings.FieldsSeq(tt.keys) {
			if !f.Key(k) {
				t.Errorf("%s: %s does nothing", tt.name, k)
			}
		}
		if got := marked(f); got != tt.want {
			t.Errorf("%s: %q with %s is %q, want %q", tt.name, tt.start, tt.keys, got, tt.want)
		}
	}
	f := New(9)
	for _, k := range []string{"enter", "esc", "tab", "shift+tab", "ctrl+c", "a", "f1"} {
		if f.Key(k) {
			t.Errorf("the field takes %s", k)
		}
	}
}

// TestKeysOnce has no key for two things.
func TestKeysOnce(t *testing.T) {
	seen := map[string]string{}
	for _, k := range Keys() {
		for _, name := range k.Keys {
			if seen[name] != "" {
				t.Errorf("%s is for %q and for %q", name, seen[name], k.Does)
			}
			seen[name] = k.Does
		}
	}
}

// TestInsert has nothing in the text that a terminal or an agent takes for
// more than text.
func TestInsert(t *testing.T) {
	for _, tt := range []struct{ paste, want, line string }{
		{"a\r\nb\rc\n", "a\nb\nc\n", "a b c "},
		{"\x1b[31mred\x1b[0m\x00\a", "[31mred[0m", "[31mred[0m"},
		{"a\tb", "a\tb", "a b"},
		{"user\u202egnp.exe\u2066", "usergnp.exe", "usergnp.exe"},
		{"a\u2028b\u2029c\u0085d", "a\nb\nc\nd", "a b c d"},
		{"\xff\xe3\x81a", "\ufffd\ufffd\ufffda", "\ufffd\ufffd\ufffda"},
		{family + accent, family + accent, family + accent},
	} {
		f, l := New(1000), NewLine(1000)
		if !f.Insert(tt.paste) || !l.Insert(tt.paste) {
			t.Errorf("%q did not go in whole", tt.paste)
		}
		if f.Text() != tt.want || l.Text() != tt.line {
			t.Errorf("%q is %q, and %q in one line; want %q and %q", tt.paste, f.Text(), l.Text(), tt.want, tt.line)
		}
	}
	// A space alone is one in a line too.
	l := NewLine(10)
	l.Insert("a")
	l.Insert(" ")
	if l.Text() != "a " {
		t.Errorf("a space typed gives %q", l.Text())
	}
}

// TestInsertJoins has the cursor after what was typed where that joins with
// what is there.
func TestInsertJoins(t *testing.T) {
	for _, tt := range []struct{ start, typed, want string }{
		{"e|x", "\u0301", accent + "|x"},
		{"👨|👩", "\u200d", "👨\u200d👩|"},
		{"🇯|", "🇵", flag + "|"},
		{"|\u0301", "e", accent + "|"},
	} {
		f := from(t, tt.start, 20, 0)
		f.Insert(tt.typed)
		if got := marked(f); got != tt.want {
			t.Errorf("%q in %q is %q, want %q", tt.typed, tt.start, got, tt.want)
		}
	}
}

func TestLimit(t *testing.T) {
	f := New(10)
	if !f.Insert("12345678") || f.Insert("90ab") || f.Text() != "1234567890" {
		t.Errorf("the text is %q", f.Text())
	}
	if f.Insert("x") || f.Text() != "1234567890" {
		t.Errorf("more went into a full field: %q", f.Text())
	}
	// No half of a character goes in.
	f = New(10)
	if f.Insert("abc"+family) || f.Text() != "abc" {
		t.Errorf("the text is %q", f.Text())
	}
	// A text that was there already is not cut.
	f.SetText("longer than the limit")
	if f.Text() != "longer than the limit" || f.Insert("x") {
		t.Errorf("the text is %q", f.Text())
	}
	f.Key("backspace")
	if f.Text() != "longer than the limi" {
		t.Errorf("the text is %q", f.Text())
	}
}

func rows(f *Field) []string {
	out := make([]string, 0, f.Height())
	for _, l := range f.View(draw.Style{}) {
		out = append(out, l.Plain())
	}
	return out
}

// TestWrap has the rows of a text in 8 cells and one for the cursor, and
// where the terminal's cursor is.
func TestWrap(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		want       []string
		x, y       int
	}{
		{"empty", "|", []string{""}, 0, 0},
		{"a full row", "12345678|", []string{"12345678"}, 8, 0},
		{"between words", "one two three|", []string{"one two", "three"}, 5, 1},
		{"at the break", "one two| three", []string{"one two", "three"}, 7, 0},
		{"after it", "one two |three", []string{"one two", "three"}, 0, 1},
		{"a long word", "abcdefghijk|", []string{"abcdefgh", "ijk"}, 3, 1},
		{"where a word is broken", "abcdefgh|ijk", []string{"abcdefgh", "ijk"}, 0, 1},
		{"wide characters", "日本語の文字|", []string{"日本語の", "文字"}, 4, 1},
		{"an odd width", "a日本語の|", []string{"a日本語", "の"}, 2, 1},
		{"words and wide characters", "use 日本語 here|", []string{"use 日本", "語 here"}, 7, 1},
		{"not inside of a word beside them", "日本語 word|", []string{"日本語", "word"}, 4, 1},
		{"spaces that do not fit", "12345678    |", []string{"12345678"}, 8, 0},
		{"and text after them", "12345678    x|", []string{"12345678", "x"}, 1, 1},
		{"spaces at the start", "    abcdef|", []string{"    abcd", "ef"}, 2, 1},
		{"newlines", "a\n\nb\n|", []string{"a", "", "b", ""}, 0, 3},
		{"a tab", "\ta|", []string{"    a"}, 5, 0},
		{"an emoji of several parts", family + "|", []string{family}, 2, 0},
		{"accents", accent + accent + "|", []string{accent + accent}, 2, 0},
		{"what cannot be seen", "\u200b|", []string{"<U+200B>"}, 8, 0},
	} {
		f := from(t, tt.text, 9, 0)
		f.SetPen(draw.Pen{Widths: ansi.GraphemeWidth})
		got := rows(f)
		for i := range got {
			got[i] = strings.TrimRight(got[i], " ")
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
		if x, y := f.Cursor(); x != tt.x || y != tt.y {
			t.Errorf("%s: the cursor is at %d, %d, want %d, %d", tt.name, x, y, tt.x, tt.y)
		}
		wrapped := Wrap(f.pen, f.Text(), 8)
		for i, r := range wrapped {
			if s := strings.TrimRight(r.Text.String(), " "); s != tt.want[i] {
				t.Errorf("%s: a text that is only shown has %q in row %d, want %q", tt.name, s, i, tt.want[i])
			}
		}
	}
}

func TestScroll(t *testing.T) {
	f := from(t, "1\n2\n3\n4\n5\n6|", 9, 3)
	want := func(after string, y, above, below int) {
		t.Helper()
		_, at := f.Cursor()
		if a, b := f.More(); at != y || a != above || b != below || f.Height() != 3 {
			t.Errorf("after %s the cursor is in row %d of %d, with %d above and %d below; want row %d, %d and %d", after, at, f.Height(), a, b, y, above, below)
		}
	}
	want("opening", 2, 3, 0)
	f.Key("up")
	f.Key("up")
	want("up twice", 0, 3, 0)
	f.Key("up")
	want("up once more", 0, 2, 1)
	f.Key("pgup")
	want("a page up", 0, 0, 3)
	f.Key("pgdown")
	want("a page down", 2, 0, 3)
	f.Key("ctrl+end")
	want("the end", 2, 3, 0)
	f.Key("ctrl+u")
	f.Key("ctrl+u")
	want("a line less", 2, 2, 0)
	f.SetSize(9, 0)
	if a, b := f.More(); f.Height() != 5 || a != 0 || b != 0 {
		t.Errorf("without a limit there are %d rows in sight, %d above and %d below", f.Height(), a, b)
	}
}

func TestPress(t *testing.T) {
	f := from(t, "日本 word and more\nx|", 9, 3) // "日本", "word and", "more", "x"
	f.SetPen(draw.Pen{Widths: ansi.GraphemeWidth})
	f.Key("ctrl+home")
	for _, tt := range []struct {
		x, y int
		want string
	}{
		{0, 0, "|日本 word and more\nx"},
		{1, 0, "|日本 word and more\nx"}, // the other half of it
		{2, 0, "日|本 word and more\nx"},
		{8, 0, "日本| word and more\nx"},
		{5, 1, "日本 word |and more\nx"},
		{-3, 2, "日本 word and |more\nx"},
		{99, 2, "日本 word and more|\nx"},
		{0, 99, "日本 word and |more\nx"}, // the last row in sight
	} {
		f.Press(tt.x, tt.y)
		if got := marked(f); got != tt.want {
			t.Errorf("a press at %d, %d is %q, want %q", tt.x, tt.y, got, tt.want)
		}
	}
}

// TestLine scrolls one line sideways, with the cursor in sight.
func TestLine(t *testing.T) {
	f := NewLine(100)
	f.SetSize(6, 0)
	f.Insert("abcdef\nghij")
	if got := rows(f); got[0] != " ghij " || f.Text() != "abcdef ghij" {
		t.Errorf("the line shows %q of %q", got, f.Text())
	}
	if x, y := f.Cursor(); x != 5 || y != 0 {
		t.Errorf("the cursor is at %d, %d", x, y)
	}
	f.Press(0, 0)
	if got := marked(f); got != "abcdef| ghij" {
		t.Errorf("a press on the first cell is %q", got)
	}
	f.Key("ctrl+a")
	if got := rows(f); got[0] != "abcdef" {
		t.Errorf("at its start the line shows %q", got)
	}
	f.Key("end")
	f.Key("ctrl+w")
	if x, _ := f.Cursor(); x != 5 || rows(f)[0] != "cdef  " {
		t.Errorf("after a cut the line shows %q with the cursor at %d", rows(f), x)
	}
	for _, k := range []string{"up", "down", "ctrl+j", "shift+enter", "pgup"} {
		if f.Key(k) {
			t.Errorf("a field of one line takes %s", k)
		}
	}
	// Half of a wide character at the left is blank.
	f.SetText("日本語日本語")
	f.SetPen(draw.Pen{Widths: ansi.GraphemeWidth})
	f.SetSize(6, 0)
	f.Key("end")
	if got := rows(f); got[0] != " 本語 " {
		t.Errorf("the line shows %q", got)
	}
}

var pieces = []string{"a", "foo ", " ", "    ", "\n", "\t", "\r\n", "日本", "の", "カート", accent, "\u0301", "\u200d", "\ufe0f",
	family, "👩", flag, "🇯", "\u202e", "\x1b[31m", "\x00", "\xff", "\xe3\x81", "\u0e33", "स्ते", "\u200b", "\u2028", "enter", "."}

// exercise does things at random to a field, and checks after each that it is
// whole.
func exercise(t *testing.T, pick func(int) int, steps int) {
	limit := 1 + pick(400)
	f := New(limit)
	if pick(3) == 0 {
		f = NewLine(limit)
	}
	keys := Keys()
	for range steps {
		var did string
		switch pick(12) {
		case 0:
			w, h := pick(30), pick(6)
			did = fmt.Sprintf("size %d by %d", w, h)
			f.SetSize(w, h)
		case 1:
			f.SetPen(draw.Pen{Widths: ansi.Method(pick(2))})
			did = "another pen"
		case 2:
			x, y := pick(34)-2, pick(8)-1
			did = fmt.Sprintf("a press at %d, %d", x, y)
			f.Press(x, y)
			// What is drawn at a place is found there again.
			x, y = f.Cursor()
			f.Press(x, y)
			if x2, y2 := f.Cursor(); x2 != x || y2 != y {
				t.Fatalf("after %s the cursor is at %d, %d, and a press there puts it at %d, %d", did, x, y, x2, y2)
			}
		case 3, 4, 5, 6:
			s := pieces[pick(len(pieces))]
			if pick(6) == 0 {
				s = strings.Repeat(s, pick(40))
			}
			did = fmt.Sprintf("%q", s)
			f.Insert(s)
			if len(f.text) > limit {
				t.Fatalf("%d bytes in a field for %d", len(f.text), limit)
			}
		case 7:
			f.SetText(clean(f.text))
			did = "its own text"
		default:
			k := keys[pick(len(keys))]
			did = k.Keys[0]
			at, length := f.cursor, len(f.stops)
			f.Key(did)
			if k.op == right && f.cursor != min(at+1, length-1) || k.op == left && f.cursor != max(at-1, 0) {
				t.Fatalf("%s goes from stop %d to %d", did, at, f.cursor)
			}
		}
		check(t, f, did)
	}
}

func check(t *testing.T, f *Field, did string) {
	t.Helper()
	if !utf8.ValidString(f.text) || f.clean(f.text) != f.text {
		t.Fatalf("after %s the text is %q", did, f.text)
	}
	if f.cursor < 0 || f.cursor >= len(f.stops) {
		t.Fatalf("after %s the cursor is at stop %d of %d", did, f.cursor, len(f.stops))
	}
	lines := f.View(draw.Style{})
	if len(lines) != f.Height() || f.height > 0 && len(lines) > f.height {
		t.Fatalf("after %s there are %d rows, and %d are to be in sight of at most %d", did, len(lines), f.Height(), f.height)
	}
	for i, l := range lines {
		if got := f.pen.Widths.StringWidth(l.String()); got != f.width || l.Width() != f.width {
			t.Fatalf("after %s row %d is %d wide and says %d, in a field of %d: %q", did, i, got, l.Width(), f.width, l.Plain())
		}
		if strings.ContainsFunc(l.Plain(), func(r rune) bool { return r < ' ' || r == 0x7f || r == 0x202e }) {
			t.Fatalf("row %d has a character that is not to be drawn: %q", i, l.Plain())
		}
	}
	if x, y := f.Cursor(); x < 0 || x > max(f.width-1, 0) || y < 0 || y >= len(lines) {
		t.Fatalf("after %s the cursor is at %d, %d of %d by %d", did, x, y, f.width, len(lines))
	}
	// Nothing but spaces is left out of the rows.
	var all strings.Builder
	last := 0
	for _, r := range f.rows {
		if r.Line != last && r.Line != last+1 {
			t.Fatalf("a row of line %d after one of line %d", r.Line, last)
		}
		last = r.Line
		all.WriteString(r.Text.String())
	}
	bare := strings.NewReplacer(" ", "", "\n", "", "\t", "")
	want := text.Code(bare.Replace(f.text)).String()
	if got := bare.Replace(all.String()); got != want {
		t.Fatalf("after %s the rows hold %q, want %q", did, got, want)
	}
	for i := 1; i < len(f.stops); i++ {
		if f.stops[i].at <= f.stops[i-1].at {
			t.Fatalf("stop %d is at %d and the one before at %d", i, f.stops[i].at, f.stops[i-1].at)
		}
	}
}

func TestRandom(t *testing.T) {
	for seed := range int64(300) {
		exercise(t, rand.New(rand.NewSource(seed)).Intn, 100)
	}
}

func FuzzField(f *testing.F) {
	f.Add([]byte("a seed of no meaning"))
	f.Add([]byte{0, 1, 2, 3, 250, 17, 99, 4, 4, 4, 31, 200, 7, 8, 9, 5, 0, 0, 1})
	f.Fuzz(func(t *testing.T, b []byte) {
		n := 0
		pick := func(most int) int {
			if len(b) == 0 {
				return 0
			}
			v := int(b[n%len(b)])<<8 | int(b[(n*7+3)%len(b)])
			n++
			return (v + n/len(b)) % most
		}
		exercise(t, pick, min(len(b), 100))
	})
}

// FuzzPaste puts any bytes into a field, and takes them out one character
// after another.
func FuzzPaste(f *testing.F) {
	for _, p := range pieces {
		f.Add(p, 9)
	}
	f.Fuzz(func(t *testing.T, s string, width int) {
		if len(s) > 300 { // each step breaks all of it into rows
			s = s[:300]
		}
		in := New(1000)
		in.SetSize(width%100, 5)
		in.Insert(s)
		check(t, in, "a paste")
		for range len(s) + 1 {
			in.Key("backspace")
		}
		if in.Text() != "" {
			t.Fatalf("%q is left", in.Text())
		}
	})
}

func BenchmarkType(b *testing.B) {
	for name, s := range map[string]string{"short": "Use slices.DeleteFunc here.", "64KB": strings.Repeat("Use slices.DeleteFunc here. 日本語も。\n", 1500)} {
		b.Run(name, func(b *testing.B) {
			f := New(1 << 20)
			f.SetSize(120, 20)
			f.SetText(s)
			for b.Loop() {
				f.Insert("x")
				f.Key("backspace")
			}
		})
	}
}
