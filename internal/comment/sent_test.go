package comment

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// sendAll sends the comments of set as they are in f, into a Set of their own.
func sendAll(t *testing.T, set *Set, send string, at time.Time, f ...File) (*Set, []Comment) {
	t.Helper()
	follow(t, set, uncommitted, f...)
	out := NewSet(clock())
	cs := Records(set.List(nil), Sent{Send: send, At: at, To: "claude · cart"}, Now{View: uncommitted, Files: f})
	for _, c := range cs {
		out.Add(c)
	}
	return out, cs
}

func openSent(t *testing.T, dir string, now time.Time) (*Store, *Set) {
	t.Helper()
	st := OpenSent(dir, "/shop", func() time.Time { return now })
	return st, load(t, st)
}

var sentAt = time.Date(2026, 12, 23, 14, 20, 0, 0, time.UTC)

// The lines a comment is on are "\ttwo()" of a file as it was sent.
func TestChange(t *testing.T) {
	was := "package cart\n\nfunc a() {\n\tone()\n\ttwo()\n\tthree()\n}\n\nfunc b() {\n\tfour()\n}\n\nfunc c() {\n}\n"
	edit := func(old, new string) string {
		if !strings.Contains(was, old) {
			t.Fatalf("no %q", old)
		}
		return strings.Replace(was, old, new, 1)
	}
	for name, c := range map[string]struct {
		now  string
		want Change
	}{
		"as it was":            {was, Unchanged},
		"line endings":         {strings.ReplaceAll(was, "\n", "\r\n"), Unchanged},
		"rewritten":            {edit("two()", "two(2)"), Rewritten},
		"deleted":              {edit("\ttwo()\n", ""), Rewritten},
		"wrapped":              {edit("\ttwo()\n", "\tif x {\n\t\ttwo()\n\t}\n"), Rewritten},
		"guard above":          {edit("\ttwo()\n", "\tif x {\n\t\treturn\n\t}\n\ttwo()\n"), Nearby},
		"line below":           {edit("\ttwo()\n", "\ttwo()\n\tmore()\n"), Nearby},
		"another line near":    {edit("three()", "three(3)"), Nearby},
		"three below, deleted": {edit("func b() {\n\tfour()\n}\n\n", ""), Elsewhere},
		"far below":            {edit("func c() {\n", "func c() {\n\tx()\n"), Elsewhere},
		"moved down":           {"// Package cart.\n" + was, Elsewhere},
		"emptied":              {"", Rewritten},
	} {
		t.Run(name, func(t *testing.T) {
			f := File{Path: "cart.go", Old: Text("package cart\n"), New: Text(was)}
			set := NewSet(clock())
			rows := rowsOf(f)
			set.Save(Draft{Code: newCode(uncommitted, f, rows[4:5])}, "why?")
			sent, _ := sendAll(t, set, "s1", sentAt, f)
			f.New = Text(c.now)
			follow(t, sent, uncommitted, f)
			if got := sent.List(nil)[0].Place.Change; got != c.want {
				t.Errorf("got %d, want %d", got, c.want)
			}
		})
	}
}

// At the ends of a file there are no lines around, and a range has an inside.
func TestChangeAtTheEnds(t *testing.T) {
	for _, c := range []struct {
		from, to string
		l        Lines
		want     Change
	}{
		{"a\nb\n", "x\na\nb\n", Lines{1, 1}, Nearby},
		{"a\nb\n", "a\nb\nx\n", Lines{2, 2}, Nearby},
		{"a\nb\nc\n", "a\nx\nb\nc\n", Lines{1, 3}, Nearby},
		{"a\nb\nc\nd\ne\nf\n", "a\nb\nc\nd\ne\nf\nx\n", Lines{1, 1}, Elsewhere},
		{"a\nb\nc\nd\ne\n", "a\nb\nc\nd\n", Lines{1, 1}, Elsewhere},
		{"a\nb\nc\nd\n", "a\nb\nc\n", Lines{1, 1}, Nearby},
	} {
		if got := newTrack(c.from, c.to).change(c.l); got != c.want {
			t.Errorf("%q to %q, %v: got %d, want %d", c.from, c.to, c.l, got, c.want)
		}
	}
}

// What can be told is told whatever the edits are: no change only when the text
// is the same, and lines that are there as they were are never rewritten.
func TestChangeRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		var from, to []string
		for range 1 + r.IntN(12) {
			l := string(rune('a'+r.IntN(4))) + "\n"
			from = append(from, l)
			if r.IntN(6) > 0 {
				to = append(to, l)
			}
			if r.IntN(6) == 0 {
				to = append(to, "new\n")
			}
		}
		a, b := strings.Join(from, ""), strings.Join(to, "")
		start := 1 + r.IntN(len(from))
		l := Lines{start, start + r.IntN(len(from)-start+1)}
		tr := newTrack(a, b)
		got := tr.change(l)
		_, stale, ok := tr.lines(l)
		if (got == Unchanged) != (a == b) || (got == Rewritten) != (stale || !ok) || got == Unknown {
			t.Fatalf("%q to %q, %v: got %d", a, b, l, got)
		}
	}
}

// Nothing can be told of lines that are not those of a file as it is.
func TestChangeUnknown(t *testing.T) {
	f := shop("cart.go")
	set := NewSet(clock())
	for n, r := range rowsOf(f) {
		if r.New == 0 {
			set.Save(Draft{Code: newCode(uncommitted, f, rowsOf(f)[n:n+1])}, "deleted")
		}
	}
	set.Save(Draft{Code: newCode(commits, f, rowsOf(f)[:1])}, "of a commit")
	set.Save(Draft{Code: newCode(uncommitted, shop("gone.go"), rowsOf(f)[:1])}, "gone")
	sent, _ := sendAll(t, set, "s1", sentAt, f, shop("gone.go"))
	f.New = Text(shopNew + "// more\n")
	follow(t, sent, uncommitted, f, File{Path: "gone.go"})
	for _, i := range sent.List(nil) {
		if i.Place.Change != Unknown {
			t.Errorf("%s: got %d", i.Text, i.Place.Change)
		}
	}
}

// A record is of the lines as they were sent, not as the comment was written.
func TestRecords(t *testing.T) {
	set := NewSet(clock())
	it := add(set, "cart.go", 5, "two")
	f := shop("cart.go")
	f.New = Text("// new\n" + strings.Replace(shopNew, "two()", "two(2)", 1))
	sent, cs := sendAll(t, set, "s1", sentAt, f)
	c := cs[0]
	if r := c.Code.Range(); r.New != (Lines{6, 6}) || c.Code.Rows[0].Text != "\ttwo(2)" || c.Code.New != f.New.Text {
		t.Errorf("got lines %v, %q", r, c.Code.Rows[0].Text)
	}
	if c.ID == it.ID || c.Sent.Origin != it.ID || !c.Sent.Based || !set.Unsent(c) {
		t.Errorf("got %+v", c.Sent)
	}
	follow(t, sent, uncommitted, f)
	if p := sent.List(nil)[0].Place; p.Stale || p.Change != Unchanged {
		t.Errorf("got %+v", p)
	}
	d, _ := set.Edit(it.ID)
	set.Save(d, "another text")
	if set.Unsent(c) {
		t.Error("a comment that was rewritten counts as the one that was sent")
	}
}

func TestSentStore(t *testing.T) {
	dir := t.TempDir()
	st, set := start(t, dir)
	add(set, "cart.go", 5, "two")
	add(set, "cart.go", 9, "three")
	save(t, set, st)

	sent, cs := sendAll(t, set, "s1", sentAt, shop("cart.go"))
	first, _ := openSent(t, dir, sentAt)
	save(t, sent, first)
	// Another one reads it, adds to it and takes away.
	second, _ := openSent(t, dir, sentAt)
	more, _ := sendAll(t, set, "s2", sentAt.Add(time.Minute), shop("cart.go"))
	save(t, more, second)
	other := load(t, second)
	other.Delete(cs[0].ID)
	save(t, other, second)

	_, got := openSent(t, dir, sentAt)
	if got.Len() != 3 {
		t.Fatalf("got %d", got.Len())
	}
	for _, i := range got.List(nil) {
		if i.Code.New != shopNew || i.Sent == nil || !i.Sent.At.Equal(sentAt) && i.Sent.Send != "s2" || i.Sent.To != "claude · cart" {
			t.Errorf("got %+v", i.Sent)
		}
	}
	// The comments to be sent are apart, and as an older rexiew has them.
	if unsent := load(t, Open(dir, "/shop")); unsent.Len() != 2 {
		t.Errorf("%d unsent", unsent.Len())
	}
	b, err := os.ReadFile(st.path())
	if err != nil || !strings.Contains(string(b), `{"format":2,`) || strings.Contains(string(b), `"sent"`) {
		t.Errorf("the file of the unsent comments changed its form: %v", err)
	}
}

func TestSentExpire(t *testing.T) {
	dir := t.TempDir()
	set := NewSet(clock())
	add(set, "cart.go", 5, "two")
	st, _ := openSent(t, dir, sentAt)
	st.sync = func(*os.File) error { return nil }
	for n := range maxSent + 5 {
		sent, _ := sendAll(t, set, fmt.Sprint(n), sentAt.Add(time.Duration(n)*time.Minute), shop("cart.go"))
		c, _ := sent.Unsaved()
		if _, err := st.Save(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	_, got := openSent(t, dir, sentAt)
	if got.Len() != maxSent {
		t.Errorf("got %d", got.Len())
	}
	for _, i := range got.List(nil) {
		if i.Sent.At.Before(sentAt.Add(5 * time.Minute)) {
			t.Errorf("one of the oldest is there: %s", i.Sent.Send)
		}
	}
	if _, got := openSent(t, dir, sentAt.Add(keepFor+10*time.Minute)); got.Len() != maxSent-5 {
		t.Errorf("after thirty days: got %d", got.Len())
	}
}

// The file does not grow over what it is to hold, and the latest stay.
func TestSentFits(t *testing.T) {
	d := &document{}
	r := rand.New(rand.NewPCG(3, 4))
	for n := range 6 {
		var b strings.Builder
		for range 20_000 {
			fmt.Fprintf(&b, "%x\n", r.Uint64())
		}
		f := File{Path: "cart.go", New: Text(b.String())}
		set := NewSet(clock())
		set.Save(Draft{Code: newCode(uncommitted, f, rowsOf(f)[:1])}, "x")
		_, cs := sendAll(t, set, fmt.Sprint(n), sentAt.Add(time.Duration(n)*time.Minute), f)
		d.records = append(d.records, record{comment: cs[0]})
	}
	_, err := d.encode("/shop", formatSent)
	if err != nil {
		t.Fatal(err)
	}
	all, packed := d.records, d.texts
	slices.Reverse(all) // the latest first
	left := func(n, size int) int {
		d.records, d.texts = slices.Clone(all[:n]), packed
		d.fit(size, "/shop", formatSent)
		return len(d.records)
	}
	for n := 1; n <= len(all); n++ {
		d.records, d.texts = slices.Clone(all[:n]), packed
		b, err := d.encode("/shop", formatSent)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decode(b, nil, formatSent); err != nil {
			t.Error(err)
		}
		// It counts two commas that are not there, and the null of no comments.
		if fits, not := left(len(all), len(b)+4), left(len(all), len(b)-1); fits != n || not != n-1 {
			t.Errorf("%d take %d bytes: with four more %d fit, and with one less %d", n, len(b), fits, not)
		}
	}
	if n := left(len(all), 10); n != 0 {
		t.Errorf("%d records fit in no room", n)
	}
}

// The file as it is written, all of it, is no larger than it may be.
func TestSentFileFits(t *testing.T) {
	set := NewSet(clock())
	add(set, "cart.go", 5, "two")
	add(set, "cart.go", 9, "three")
	sent, _ := sendAll(t, set, "s1", sentAt, shop("cart.go"))
	c, _ := sent.Unsaved()
	size := func(most int) int {
		st, _ := openSent(t, t.TempDir(), sentAt)
		st.most, st.sync = most, func(*os.File) error { return nil }
		if _, err := st.Save(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(st.path())
		if err != nil {
			t.Fatal(err)
		}
		return int(fi.Size())
	}
	whole := size(maxSentBytes)
	for most := whole - 1; most > whole-200; most -= 10 {
		if got := size(most); got > most {
			t.Errorf("the file has %d bytes of %d", got, most)
		}
	}
}

func TestSentLogs(t *testing.T) {
	set := NewSet(clock())
	add(set, "cart.go", 5, "SECRET")
	_, cs := sendAll(t, set, "s1", sentAt, shop("cart.go"))
	if s := fmt.Sprintf("%v %+v", cs, cs[0].LogValue()); strings.Contains(s, "SECRET") {
		t.Error(s)
	}
}
