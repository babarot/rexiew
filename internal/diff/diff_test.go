package diff

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

// show writes rows as "-1 a", "+1 b" and "1:2 c", an ending other than "\n"
// after the text.
func show(d *Diff, start, end int) []string {
	var out []string
	for _, r := range d.Rows[start:end] {
		var s string
		switch r.Kind {
		case Same:
			s = fmt.Sprintf("%d:%d %s", r.Old, r.New, r.Text)
		case Deleted:
			s = fmt.Sprintf("-%d %s", r.Old, r.Text)
		case Added:
			s = fmt.Sprintf("+%d %s", r.New, r.Text)
		}
		switch r.End {
		case "\n":
		case "":
			s += " (none)"
		default:
			s += fmt.Sprintf(" (%q)", r.End)
		}
		out = append(out, s)
	}
	return out
}

func TestCompare(t *testing.T) {
	for _, tt := range []struct {
		name           string
		old, new       string
		added, deleted int
		want           string
	}{
		{"both empty", "", "", 0, 0, ""},
		{"same", "a\n", "a\n", 0, 0, "1:1 a"},
		{"new file", "", "a\nb\n", 2, 0, "+1 a|+2 b"},
		{"emptied", "a\nb\n", "", 0, 2, "-1 a|-2 b"},
		{"only a newline", "", "\n", 1, 0, "+1 "},
		{"one line", "a\nb\nc\n", "a\nx\nc\n", 1, 1, "1:1 a|-2 b|+2 x|3:3 c"},
		{"newline added at the end", "a\nb", "a\nb\n", 1, 1, "1:1 a|-2 b (none)|+2 b"},
		{"newline missing in both", "a\nb", "c\nb", 1, 1, "-1 a|+1 c|2:2 b (none)"},
		{"line added after one with no newline", "a", "a\nb", 2, 1, "-1 a (none)|+1 a|+2 b (none)"},
		{"CRLF to LF", "a\r\nb\r\n", "a\nb\n", 2, 2, `-1 a ("\r\n")|-2 b ("\r\n")|+1 a|+2 b`},
		{"CRLF in both", "a\r\n", "a\r\nb\r\n", 1, 0, `1:1 a ("\r\n")|+2 b ("\r\n")`},
		{"a lone CR ends no line", "a\rb\n", "a\rb\r", 1, 1, "-1 a\rb|+1 a\rb\r (none)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := Compare(tt.old, tt.new)
			if got := strings.Join(show(d, 0, len(d.Rows)), "|"); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
			if d.Added != tt.added || d.Deleted != tt.deleted {
				t.Errorf("+%d -%d, want +%d -%d", d.Added, d.Deleted, tt.added, tt.deleted)
			}
		})
	}
}

// A function added after another like it is shown whole, not from the
// closing brace of the first.
func TestCompareWholeBlocks(t *testing.T) {
	f := func(name string) string { return "func " + name + "() {\n\treturn\n}\n\n" }
	d := Compare(f("a")+f("c"), f("a")+f("b")+f("c"))
	i := slices.IndexFunc(d.Rows, func(r Row) bool { return r.Kind == Added })
	if got := d.Rows[i].Text; d.Added != 4 || got != "func b() {" {
		t.Errorf("+%d from %q", d.Added, got)
	}
}

// numbered is n numbered lines, those in changed written differently.
func numbered(n int, changed ...int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		word := "line"
		if slices.Contains(changed, i) {
			word = "LINE"
		}
		fmt.Fprintf(&b, "%s %d\n", word, i)
	}
	return b.String()
}

func TestHunks(t *testing.T) {
	for _, tt := range []struct {
		name     string
		old, new string
		context  int
		want     string // folded @@ line, for each hunk, and what is folded after
	}{
		{"nothing changed", numbered(9), numbered(9), 3, "9"},
		{"empty", "", "", 3, "0"},
		{"two", numbered(40), numbered(40, 10, 30), 3, "6 @@ -7,7 +7,7 @@|13 @@ -27,7 +27,7 @@|7"},
		{"near enough for one", numbered(40), numbered(40, 10, 17), 3, "6 @@ -7,14 +7,14 @@|20"},
		{"one line between is shown", numbered(40), numbered(40, 10, 18), 3, "6 @@ -7,15 +7,15 @@|19"},
		{"two lines between are folded", numbered(40), numbered(40, 10, 19), 3, "6 @@ -7,7 +7,7 @@|2 @@ -16,7 +16,7 @@|18"},
		{"one line at the top and the end is shown", numbered(9), numbered(9, 5), 3, "0 @@ -1,9 +1,9 @@|0"},
		{"added at the top", numbered(12), "new\n" + numbered(12), 3, "0 @@ -1,3 +1,4 @@|9"},
		{"new file", "", "a\nb\n", 3, "0 @@ -0,0 +1,2 @@|0"},
		{"deleted file", "a\nb\n", "", 3, "0 @@ -1,2 +0,0 @@|0"},
		{"no context", numbered(9), strings.Replace(numbered(9), "line 5\n", "", 1), 0, "4 @@ -5,1 +4,0 @@|4"},
		{"numbers part after a deletion", numbered(40), strings.Replace(numbered(40, 30), "line 5\n", "", 1), 3, "0 @@ -1,8 +1,7 @@|18 @@ -27,7 +26,7 @@|7"},
		{"more context than lines", numbered(9), numbered(9, 5), 1 << 62, "0 @@ -1,9 +1,9 @@|0"},
		{"negative context", numbered(9), numbered(9, 5), -1, "4 @@ -5,1 +5,1 @@|4"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := Compare(tt.old, tt.new)
			var got []string
			end := 0
			for _, h := range d.Hunks(tt.context) {
				got = append(got, fmt.Sprintf("%d @@ -%d,%d +%d,%d @@", h.Folded, h.OldStart, h.OldLines, h.NewStart, h.NewLines))
				end = h.End
			}
			got = append(got, fmt.Sprint(len(d.Rows)-end))
			if s := strings.Join(got, "|"); s != tt.want {
				t.Errorf("got  %s\nwant %s", s, tt.want)
			}
		})
	}
}

func TestPairs(t *testing.T) {
	d := Compare("a\nb\nc\nd\ne\nf\n", "a\nB\nd\nE1\nE2\nf\n")
	var got []string
	for _, p := range d.Pairs(0, len(d.Rows)) {
		side := func(i int) string {
			if i < 0 {
				return "."
			}
			return d.Rows[i].Text
		}
		got = append(got, side(p.Old)+"/"+side(p.New))
	}
	if want := "a/a b/B c/. d/d e/E1 ./E2 f/f"; strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Edits spread over a long file must not make the lines between them look
// changed, as a diff that gives up early does.
func TestCompareLongSpread(t *testing.T) {
	var o, n strings.Builder
	for i := range 50_000 {
		fmt.Fprintf(&o, "line %d\n", i)
		if i%50 == 25 {
			fmt.Fprintf(&n, "edited %d\n", i)
		} else {
			fmt.Fprintf(&n, "line %d\n", i)
		}
	}
	if d := Compare(o.String(), n.String()); d.Added != 1000 || d.Deleted != 1000 {
		t.Errorf("+%d -%d, want +1000 -1000", d.Added, d.Deleted)
	}
}

// longPairs are pairs of texts of n lines.
func longPairs(n int) map[string][2]string {
	r := rand.New(rand.NewSource(1))
	text := func(line func(i int) string) string {
		var b strings.Builder
		for i := range n {
			b.WriteString(line(i))
			b.WriteByte('\n')
		}
		return b.String()
	}
	base := func(i int) string { return fmt.Sprint("line ", i, " of the file") }
	order := r.Perm(n)
	few := func(int) string { return fmt.Sprint(r.Intn(50)) }
	return map[string][2]string{
		"similar": {text(base), text(func(i int) string {
			if r.Intn(100) == 0 {
				return "changed"
			}
			return base(i)
		})},
		"different":          {text(base), text(func(i int) string { return fmt.Sprint("other ", i) })},
		"shuffled":           {text(base), text(func(i int) string { return base(order[i]) })},
		"few distinct lines": {text(few), text(few)},
	}
}

// The limit is far above what it takes, to fail only when the time grows
// with the square of the length. Few distinct lines are the slowest, about a
// second for 50,000 and ten times that under the race detector, so there are
// fewer here; the benchmark has them all.
func TestCompareLongIsQuick(t *testing.T) {
	for name, p := range longPairs(10_000) {
		start := time.Now()
		Compare(p[0], p[1])
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("%s: %s", name, took)
		}
	}
}

func BenchmarkCompare(b *testing.B) {
	for name, p := range longPairs(50_000) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				Compare(p[0], p[1])
			}
		})
	}
}

func FuzzCompare(f *testing.F) {
	f.Add("", "", 3)
	f.Add("a\nb\nc\nd\n", "x\nb\ny\nz\nd\n", 0)
	f.Add("a\r\nb\r\n", "a\nb\r\n", 1)
	f.Add("x\ny\nz\n", "y\nx\nz", 3)
	f.Add("a\rb", "\n\n\n", 3)
	f.Add("}\n\n}\n\n}\n", "}\n\nx\n}\n\n}\n\n}\n", 1)
	f.Add("\x9b\xff\n", "\x00\n\xff", 2)
	f.Add(numbered(40), numbered(40, 3, 12, 30), 3)
	f.Fuzz(func(t *testing.T, old, new string, context int) {
		d := Compare(old, new)

		// The rows give both texts back, with numbers that count up.
		var o, n strings.Builder
		oldLine, newLine, added, deleted := 0, 0, 0, 0
		for i, r := range d.Rows {
			if r.Kind != Added {
				oldLine++
				o.WriteString(r.Text + r.End)
			}
			if r.Kind != Deleted {
				newLine++
				n.WriteString(r.Text + r.End)
			}
			want := Row{Kind: r.Kind, Old: oldLine, New: newLine, Text: r.Text, End: r.End}
			switch r.Kind {
			case Deleted:
				deleted++
				want.New = 0
				if i > 0 && d.Rows[i-1].Kind == Added {
					t.Errorf("row %d is deleted right after an added one", i)
				}
			case Added:
				added++
				want.Old = 0
			}
			if r != want {
				t.Fatalf("row %d = %+v, want %+v", i, r, want)
			}
		}
		if o.String() != old || n.String() != new {
			t.Fatalf("the rows give %q and %q, want %q and %q", o.String(), n.String(), old, new)
		}
		if d.Added != added || d.Deleted != deleted || (added+deleted == 0) != (old == new) {
			t.Errorf("+%d -%d, the rows have +%d -%d", d.Added, d.Deleted, added, deleted)
		}

		// Every change is in a hunk, and only same rows are folded.
		folded := func(start, end int) {
			for _, r := range d.Rows[start:end] {
				if r.Kind != Same {
					t.Errorf("%+v is folded", r)
				}
			}
			if end-start == 1 {
				t.Errorf("row %d is folded alone", start)
			}
		}
		end := 0
		for _, h := range d.Hunks(context) {
			if h.Start-end != h.Folded || h.Start >= h.End || end > 0 && h.Folded == 0 {
				t.Fatalf("hunk %+v after row %d", h, end)
			}
			folded(end, h.Start)
			end = h.End
		}
		if end > 0 {
			folded(end, len(d.Rows))
		}

		// Side by side, each side has all of its rows in order.
		var left, right []int
		for _, p := range d.Pairs(0, len(d.Rows)) {
			if p.Old >= 0 {
				left = append(left, d.Rows[p.Old].Old)
			}
			if p.New >= 0 {
				right = append(right, d.Rows[p.New].New)
			}
			if p.Old >= 0 && p.New >= 0 {
				inlineFits(t, d.Rows[p.Old].Text, d.Rows[p.New].Text)
			}
		}
		if len(left) != oldLine || len(right) != newLine || !slices.IsSorted(left) || !slices.IsSorted(right) || slices.Contains(left, 0) || slices.Contains(right, 0) {
			t.Errorf("pairs have %v and %v", left, right)
		}
	})
}

// inlineFits checks that what Inline leaves unmarked is the same in both.
func inlineFits(t *testing.T, old, new string) {
	t.Helper()
	a, b := Inline(old, new)
	if a == nil && b == nil {
		return
	}
	rest := func(s string, spans []Span) string {
		var out strings.Builder
		at := 0
		for _, sp := range spans {
			if sp.Start < at || sp.End <= sp.Start || sp.End > len(s) {
				t.Fatalf("spans %v of %q", spans, s)
			}
			out.WriteString(s[at:sp.Start])
			at = sp.End
		}
		return strings.Join(strings.Fields(out.String()+s[at:]), "")
	}
	if x, y := rest(old, a), rest(new, b); x != y {
		t.Errorf("%q and %q: unmarked %q and %q", old, new, x, y)
	}
}
