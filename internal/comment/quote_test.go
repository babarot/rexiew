package comment

import (
	"os"
	"strings"
	"testing"
)

// TestQuote is a comment that quotes something. It does not touch the one that
// is on the same lines, is found by what it quotes, and is still that after it
// was rewritten and read from the file.
func TestQuote(t *testing.T) {
	dir := t.TempDir()
	st, set := Open(dir, "/shop"), NewSet(clock())
	own := add(set, "cart.go", 2, "mine")
	f := shop("cart.go")
	page := set.Page(View{Scope: Uncommitted}, f, rowsOf(f))
	box := page.Boxes[0]
	d := page.Quote(box.From, box.To, "> ren: too long\n", "https://example.com/1")
	if d.ID != "" {
		t.Fatal("the quote rewrites the comment that is there")
	}
	i, did := set.Save(d, d.Text)
	if did != Added || i.Text != "> ren: too long" {
		t.Fatalf("saved as it was: %v, %q", did, i.Text)
	}
	if got, _ := set.Get(own.ID); got.Text != "mine" || set.Len() != 2 {
		t.Errorf("the comment that was there is %q now, of %d", got.Text, set.Len())
	}
	save(t, set, st)

	next := load(t, st)
	got, ok := next.Quoting("https://example.com/1")
	if !ok || got.ID != i.ID {
		t.Fatalf("not found by what it quotes: %v", ok)
	}
	if _, ok := next.Quoting(""); ok {
		t.Error("a comment that quotes nothing is found as a quote")
	}
	e, _ := next.Edit(got.ID)
	if e.Text != "> ren: too long\n\n" {
		t.Errorf("it is rewritten from %q: what is added would be in the quote", e.Text)
	}
	// It is not there again when it was sent meanwhile, and nothing was added.
	next.Delete(got.ID)
	if _, did := next.Save(e, e.Text); did != Nothing {
		t.Errorf("what was not changed is saved: %v", did)
	}
	next = load(t, st)
	e, _ = next.Edit(got.ID)
	next.Save(e, "> ren: too long\nSplit it.")
	if again, ok := next.Quoting("https://example.com/1"); !ok || !strings.HasSuffix(again.Text, "Split it.") {
		t.Errorf("rewritten, it is %q, %v", again.Text, ok)
	}
}

// TestReadsTheFormBefore reads a file from before there were quotes, and leaves
// one with a quote to those who know of them.
func TestReadsTheFormBefore(t *testing.T) {
	dir := t.TempDir()
	st, set := Open(dir, "/shop"), NewSet(clock())
	add(set, "cart.go", 1, "one")
	save(t, set, st)
	b := read(t, st.path())
	if !strings.Contains(b, `{"format":2,`) {
		t.Fatalf("the form is not told: %.40s", b)
	}
	write(t, st.path(), []byte(strings.Replace(b, `{"format":2,`, `{"format":1,`, 1)))
	if got := texts(load(t, Open(dir, "/shop")).List(nil)); got != "one" {
		t.Errorf("there is %q", got)
	}
}

func TestTrace(t *testing.T) {
	was := "a\nb\nc\nd\ne\n"
	for _, tt := range []struct {
		name, now string
		of, want  Lines
	}{
		{"the same", was, Lines{2, 3}, Lines{2, 3}},
		{"moved", "x\ny\n" + was, Lines{2, 3}, Lines{4, 5}},
		{"lines came between", "a\nb\nx\nc\nd\ne\n", Lines{2, 3}, Lines{2, 4}},
		{"rewritten", "a\nB\nc\nd\ne\n", Lines{2, 3}, Lines{}},
		{"gone", "a\nd\ne\n", Lines{2, 3}, Lines{}},
		{"all gone", "", Lines{2, 3}, Lines{}},
		{"the last one", "x\n" + was, Lines{5, 5}, Lines{6, 6}},
		{"past the end", was, Lines{5, 6}, Lines{}},
		{"none", was, Lines{}, Lines{}},
	} {
		got, ok := Trace(was, tt.now, tt.of)
		if got != tt.want || ok != (tt.want != Lines{}) {
			t.Errorf("%s: %v, %v, want %v", tt.name, got, ok, tt.want)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
