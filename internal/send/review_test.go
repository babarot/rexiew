package send

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/text"
)

const (
	cartOld = "package cart\n\nfunc sum() {\n\tsum += it.Price\n}\n\nfunc Remove() {\n}\n"
	cartNew = "package cart\n\nfunc sum() {\n\tsum += it.Price * it.Qty\n}\n\nfunc Remove() {\n\tdrop()\n}\n"
)

var uncommitted = comment.View{Scope: comment.Uncommitted}

func file(path, from, to string) comment.File {
	return comment.File{Path: path, Old: comment.Text(from), New: comment.Text(to)}
}

// write puts a comment on the rows from the one with the text first to the one
// with the text last.
func write(t testing.TB, s *comment.Set, v comment.View, f comment.File, first, last, says string) comment.Item {
	t.Helper()
	rows := diff.Compare(f.Old.Text, f.New.Text).Rows
	from, to := -1, -1
	for n, r := range rows {
		if r.Text == first && from < 0 {
			from = n
		}
		if r.Text == last && from >= 0 {
			to = n
			break
		}
	}
	if to < 0 {
		t.Fatalf("no rows from %q to %q", first, last)
	}
	// Begun on a Set of its own, as one on the same lines would be rewritten.
	i, _ := s.Save(comment.NewSet(time.Now).Page(v, f, rows).Start(from, to, nil), says)
	return i
}

// reviewOf follows the comments of s to files, and gives the text.
func reviewOf(t testing.TB, s *comment.Set, prefix, worktree string, v comment.View, files ...comment.File) string {
	t.Helper()
	now := comment.Now{View: v, Files: files}
	p, err := comment.Follow(t.Context(), s.List(nil), now)
	if err != nil {
		t.Fatal(err)
	}
	s.Move(p)
	got, err := Review{Prefix: prefix, Worktree: worktree, Items: s.List(nil), Now: []comment.Now{now}}.Text(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return got.String()
}

func same(t testing.TB, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got\n%s\n\nwant\n%s\n\ngot %q", got, want, got)
	}
}

func TestReview(t *testing.T) {
	s, f := comment.NewSet(time.Now), file("cart/cart.go", cartOld, cartNew)
	write(t, s, uncommitted, f, "\tdrop()", "\tdrop()", "Use slices.DeleteFunc here.\n\n \t\nIt is shorter.  \n")
	write(t, s, uncommitted, f, "\tsum += it.Price", "\tsum += it.Price", "Why?")
	write(t, s, uncommitted, f, "func sum() {", "}", "> ren: This can overflow.\nReturn an error.")
	write(t, s, uncommitted, file("a.go", "", "x := 1\n\ny := 2\n"), "x := 1", "y := 2", "Merge these.")
	commits := comment.View{Scope: comment.Commits, From: "2e8c6a1", To: "5c1a9e2f00d"}
	write(t, s, commits, file("z.go", "old\n", "new\n"), "new", "new", "In a range.")
	commits.From = commits.To
	write(t, s, commits, file("z.go", "old\n", "new\n"), "old", "old", "In one.")

	want := `Fix each comment.

Then run the tests.

Worktree: /Users/you/src/shop

a.go:1-3
+x := 1
+
+y := 2
Merge these.

cart/cart.go:3-5
 func sum() {
-	sum += it.Price
+	sum += it.Price * it.Qty
 }
> ren: This can overflow.

Return an error.

cart/cart.go:4 (removed)
-	sum += it.Price
Why?

cart/cart.go:8
+	drop()
Use slices.DeleteFunc here.
It is shorter.

z.go:1 (removed) (commit 5c1a9e2)
-old
In one.

z.go:1 (commits 2e8c6a1..5c1a9e2)
+new
In a range.`
	a := file("a.go", "", "x := 1\n\ny := 2\n")
	same(t, reviewOf(t, s, "Fix each comment.\r\n\r\nThen run the tests.\n\n", "/Users/you/src/shop", uncommitted, f, a), want)
	_, rest, _ := strings.Cut(want, "tests.\n\n")
	same(t, reviewOf(t, s, " \n", "/Users/you/src/shop", uncommitted, f, a), rest)
}

// TestReviewAfterEdits has files that changed since the comments were written.
func TestReviewAfterEdits(t *testing.T) {
	was := file("cart.go", cartOld, cartNew)
	for _, c := range []struct {
		name        string
		first, last string
		now         comment.File
		want        string
	}{
		{"moved", "\tdrop()", "\tdrop()", file("cart.go", cartOld, "// one\n// two\n"+cartNew),
			"cart.go:10\n+\tdrop()\n"},
		{"a line came in between", "func Remove() {", "}", file("cart.go", cartOld, strings.Replace(cartNew, "\tdrop()\n", "\tlock()\n\tdrop()\n", 1)),
			"cart.go:7-10\n func Remove() {\n+\tlock()\n+\tdrop()\n }\n"},
		{"rewritten", "\tdrop()", "\tdrop()", file("cart.go", cartOld, strings.Replace(cartNew, "drop()", "dropAll()", 1)),
			"cart.go:8 (stale)\n+\tdrop()\n"},
		{"committed", "\tsum += it.Price", "}", file("cart.go", cartNew, cartNew),
			"cart.go:4-5\n \tsum += it.Price * it.Qty\n }\n"},
		{"a deletion that is no more", "\tsum += it.Price", "\tsum += it.Price", file("cart.go", cartNew, cartNew),
			"cart.go:4 (removed) (stale)\n-\tsum += it.Price\n"},
		{"the file is gone", "\tdrop()", "\tdrop()", comment.File{Path: "cart.go", Old: comment.Text(cartOld)},
			"cart.go:8 (stale)\n+\tdrop()\n"},
	} {
		s := comment.NewSet(time.Now)
		write(t, s, uncommitted, was, c.first, c.last, "Hm.")
		t.Run(c.name, func(t *testing.T) {
			same(t, reviewOf(t, s, "", "/shop", uncommitted, c.now), "Worktree: /shop\n\n"+c.want+"Hm.")
		})
	}
}

// TestHostileText has text from files, names and comments that would do or say
// something that is not seen.
func TestHostileText(t *testing.T) {
	s := comment.NewSet(time.Now)
	tags := "\U000e0001\U000e0069\U000e0067\U000e007f"
	code := "a\x1b[2J\u202eb\xffc" + tags
	f := file("e\nvil"+tags+".go", "", code+"\n日本語 👩\u200d💻\n")
	write(t, s, uncommitted, f, code, "日本語 👩\u200d💻", "fix\x1b]7501;state=idle\x07 "+tags+"this\r\n\x1b\n\u3000\nカート\u2066")
	got := reviewOf(t, s, "do\x00 it"+tags, "/sh\x1bop", uncommitted, f)
	same(t, got, "do it\n\nWorktree: \"/sh\\x1bop\"\n\n"+
		`"e\nvil\U000e0001\U000e0069\U000e0067\U000e007f.go":1-2`+
		"\n+a[2Jb\ufffdc\n+日本語 👩\u200d💻\nfix]7501;state=idle this\nカート")
	if !utf8.ValidString(got) || strings.ContainsFunc(got, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) {
		t.Errorf("not fit to send: %q", got)
	}
}

// TestQuoteEnds has the words of the user apart from what they quote, whether or
// not they left a line empty.
func TestQuoteEnds(t *testing.T) {
	for _, tt := range []struct{ name, said, want string }{
		{"no empty line", "> ren: Hm.\n>\n> Why?\nFix it.\nAll of it.", "> ren: Hm.\n>\n> Why?\n\nFix it.\nAll of it."},
		{"empty lines", "> ren: Hm.\n\n\nFix it.\n\nAll of it.", "> ren: Hm.\n\nFix it.\nAll of it."},
		{"two quotes", "First.\n> a\nYes.\n  > b\nNo.", "First.\n> a\n\nYes.\n  > b\n\nNo."},
		{"a quote alone", "> a\n> b\n", "> a\n> b"},
	} {
		s, f := comment.NewSet(time.Now), file("cart.go", cartOld, cartNew)
		write(t, s, uncommitted, f, "\tdrop()", "\tdrop()", tt.said)
		t.Run(tt.name, func(t *testing.T) {
			same(t, reviewOf(t, s, "", "/shop", uncommitted, f), "Worktree: /shop\n\ncart.go:8\n+\tdrop()\n"+tt.want)
		})
	}
}

func TestTextEndsWithContext(t *testing.T) {
	s, f := comment.NewSet(time.Now), file("cart.go", cartOld, cartNew)
	write(t, s, uncommitted, f, "\tdrop()", "\tdrop()", "Hm.")
	ctx, end := context.WithCancelCause(t.Context())
	quit := errors.New("quit")
	end(quit)
	if _, err := (Review{Items: s.List(nil)}).Text(ctx); !errors.Is(err, quit) {
		t.Errorf("got %v", err)
	}
}

func TestHistory(t *testing.T) {
	s, f := comment.NewSet(time.Now), file("cart.go", cartOld, cartNew)
	write(t, s, uncommitted, f, "\tsum += it.Price", "\tsum += it.Price", "\n\tSecret  one\ntwo")
	write(t, s, uncommitted, f, "\tdrop()", "\tdrop()", "three")
	at := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	var h History
	h.Add(newSent(at, Agent{App: "pi"}, nil, text.Prose{}))
	h.Add(newSent(at, Agent{App: "claude", Tab: "docs"}, s.List(nil), text.Clean("Secret text")))
	got := h.At(0)
	if h.Len() != 2 || h.At(1).To.String() != "pi" || got.To.String() != "claude · docs" || !got.At.Equal(at) || got.Text.String() != "Secret text" {
		t.Errorf("got %d sends, the latest to %v", h.Len(), got.To)
	}
	var rows []string
	for _, c := range got.Comments {
		rows = append(rows, c.Where.String()+" "+c.First.String())
	}
	same(t, strings.Join(rows, "\n"), "cart.go:4 (removed) Secret one\ncart.go:8 three")

	store := comment.Open(t.TempDir(), "/shop")
	unsaved, _ := s.Unsaved()
	r, err := store.Save(t.Context(), unsaved)
	if err != nil {
		t.Fatal(err)
	}
	done := Done{Results: []comment.Result{r}, Sent: &got, Comments: []comment.Comment{s.List(nil)[0].Comment}}

	var log bytes.Buffer
	j, _ := json.Marshal([]any{got, done, done.Results})
	l := slog.New(slog.NewTextHandler(&log, nil))
	l.Info("x", "sent", got, "list", got.Comments, "one", got.Comments[0], "history", &h,
		"review", Review{Prefix: "Secret", Items: s.List(nil)}, "done", done, "results", done.Results,
		"job", Job{Comments: s, Prefix: "Secret"})
	fmt.Fprintf(&log, "%v %+v %s %v %+v", got, got, j, got.Comments, done)
	fmt.Fprintf(&log, "%v %+v", done.Results, done)
	if strings.Contains(log.String(), "Secret") {
		t.Errorf("the log has the text: %s", log.String())
	}
}

// TestLinesThatLookEmpty leaves out lines with nothing to see on them: what
// comes after one would look like another comment.
func TestLinesThatLookEmpty(t *testing.T) {
	c := comment.Comment{Text: "a\n\u200b\n\u2060 \ufeff\n\u3164\n\u2800\n\ufe0f\n\u3000\nb \U0001f469\u200d\U0001f4bb\n\u845b\U000e0100"}
	same(t, strings.Join(said(c), "|"), "a|b \U0001f469\u200d\U0001f4bb|\u845b\U000e0100")
}
