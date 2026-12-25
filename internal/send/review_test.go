package send

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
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

	want := strings.ReplaceAll(`Fix each comment.

Then run the tests.

Worktree: /Users/you/src/shop

1. a.go:1-3
   ~~~diff
   +x := 1
   +
   +y := 2
   ~~~
   Merge these.

2. cart/cart.go:3-5
   ~~~diff
    func sum() {
   -	sum += it.Price
   +	sum += it.Price * it.Qty
    }
   ~~~
   > ren: This can overflow.

   Return an error.

3. cart/cart.go:4 (removed)
   ~~~diff
   -	sum += it.Price
   ~~~
   Why?

4. cart/cart.go:8
   ~~~diff
   +	drop()
   ~~~
   Use slices.DeleteFunc here.


   It is shorter.

5. z.go:1 (removed) (commit 5c1a9e2)
   ~~~diff
   -old
   ~~~
   In one.

6. z.go:1 (commits 2e8c6a1..5c1a9e2)
   ~~~diff
   +new
   ~~~
   In a range.`, "~~~", "```")
	a := file("a.go", "", "x := 1\n\ny := 2\n")
	same(t, reviewOf(t, s, "Fix each comment.\r\n\r\nThen run the tests.\n\n", "/Users/you/src/shop", uncommitted, f, a), want)
	_, rest, _ := strings.Cut(want, "tests.\n\n")
	same(t, reviewOf(t, s, " \n", "/Users/you/src/shop", uncommitted, f, a), rest)
}

// withFence puts all but the first line in a fence.
func withFence(s string) string {
	where, code, _ := strings.Cut(s, "\n")
	return where + "\n```diff\n" + code + "```\n"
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
			same(t, reviewOf(t, s, "", "/shop", uncommitted, c.now), "Worktree: /shop\n\n"+withFence(c.want)+"Hm.")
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
		"\n```diff\n+a[2Jb\ufffdc\n+日本語 👩\u200d💻\n```\nfix]7501;state=idle this\n\n\nカート")
	if !utf8.ValidString(got) || strings.ContainsFunc(got, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) {
		t.Errorf("not fit to send: %q", got)
	}
}

// TestQuoteEnds has the words of the user apart from what they quote, whether or
// not they left a line empty.
func TestQuoteEnds(t *testing.T) {
	for _, tt := range []struct{ name, said, want string }{
		{"no empty line", "> ren: Hm.\n>\n> Why?\nFix it.\nAll of it.", "> ren: Hm.\n>\n> Why?\n\nFix it.\nAll of it."},
		{"empty lines", "> ren: Hm.\n\n\nFix it.\n\nAll of it.", "> ren: Hm.\n\n\nFix it.\n\nAll of it."},
		{"two quotes", "First.\n> a\nYes.\n  > b\nNo.", "First.\n> a\n\nYes.\n  > b\n\nNo."},
		{"a quote alone", "> a\n> b\n", "> a\n> b"},
		{"empty lines around", "\n \u200b\n> a\nb\n\n", "> a\n\nb"},
		{"code", "Try:\n```\n>>> f()\n1\n\n\n> x\n2\n```\nOK.", "Try:\n```\n>>> f()\n1\n\n\n> x\n2\n```\nOK."},
		{"code with tildes", "~~~py\n>>> f()\n1\n```\n~~~~", "~~~py\n>>> f()\n1\n```\n~~~~"},
		{"code with a fence in it", "````\n```go\n> a\nb\n```\n````", "````\n```go\n> a\nb\n```\n````"},
		{"code below a quote", "> a\n```\n> b\nc\n```\n> d\ne", "> a\n\n```\n> b\nc\n```\n> d\n\ne"},
		{"code that is not closed", "```\nf()\n> a\nb", "```\nf()\n> a\n\nb"},
		{"another begins before the end", "```\nf()\n> a\nb\n```go\ng()\n```", "```\nf()\n> a\n\nb\n```go\ng()\n```"},
		{"code in an item that ended", "- x\n  ```\n> a\nb\n```", "- x\n  ```\n> a\n\nb\n```"},
		{"no fence, as it has a backtick after it", "```a```\n> a\nb\n```", "```a```\n> a\n\nb\n```"},
		{"code in the quote", "> ```\n> f()\nb\n```\n> c\nd", "> ```\n> f()\n\nb\n```\n> c\n\nd"},
	} {
		s, f := comment.NewSet(time.Now), file("cart.go", cartOld, cartNew)
		write(t, s, uncommitted, f, "\tdrop()", "\tdrop()", tt.said)
		t.Run(tt.name, func(t *testing.T) {
			same(t, reviewOf(t, s, "", "/shop", uncommitted, f), "Worktree: /shop\n\ncart.go:8\n```diff\n+\tdrop()\n```\n"+tt.want)
		})
	}
}

// TestOneComment has no number: there is nothing to tell it from.
func TestOneComment(t *testing.T) {
	s, f := comment.NewSet(time.Now), file("cart.go", cartOld, cartNew)
	write(t, s, uncommitted, f, "\tsum += it.Price", "\tsum += it.Price", "Why?")
	same(t, reviewOf(t, s, "Answer.", "/shop", uncommitted, f),
		"Answer.\n\nWorktree: /shop\n\ncart.go:4 (removed)\n```diff\n-\tsum += it.Price\n```\nWhy?")
}

// TestTellsCodeFromComment has comments that look like code or like another
// comment, and code that has the end of a fence in it.
func TestTellsCodeFromComment(t *testing.T) {
	code := "a ``` b\n````\n2. x.go:1\n"
	f := file("a.md", code, code+"end\n")
	s := comment.NewSet(time.Now)
	write(t, s, uncommitted, f, "a ``` b", "2. x.go:1", "- not a deleted line\n+ nor a new one\n```\nnever closed")
	write(t, s, uncommitted, f, "end", "end", "> 3. y.go:1\n3. y.go:1\n```diff\n+x\n```\u2028\u20294. z.go:1")
	same(t, reviewOf(t, s, "", "/shop", uncommitted, f), "Worktree: /shop\n\n"+
		"1. a.md:1-3\n   `````diff\n    a ``` b\n    ````\n    2. x.go:1\n   `````\n"+
		"   - not a deleted line\n   + nor a new one\n   ```\n   never closed\n\n"+
		"2. a.md:4\n   ```diff\n   +end\n   ```\n"+
		"   > 3. y.go:1\n\n   3. y.go:1\n   ```diff\n   +x\n   ```  4. z.go:1")
}

func TestCut(t *testing.T) {
	for _, tt := range []struct{ name, line, want string }{
		{"short", strings.Repeat("a", 200), ""},
		{"no shorter with the note", strings.Repeat("a", 220), ""},
		{"long", strings.Repeat("a", 871), strings.Repeat("a", 200) + "… (cut here, 671 more characters in the file)"},
		{"wide", strings.Repeat("語", 300), strings.Repeat("語", 200) + "… (cut here, 100 more characters in the file)"},
		{"many bytes, few characters", strings.Repeat("語", 200), ""},
		{"combining marks", strings.Repeat("e\u0301", 300), strings.Repeat("e\u0301", 200) + "… (cut here, 100 more characters in the file)"},
		{"joined emoji", strings.Repeat("👩\u200d💻", 201), ""},
		{"joined emoji, more of them", strings.Repeat("👩\u200d💻", 210), strings.Repeat("👩\u200d💻", 200) + "… (cut here, 10 more characters in the file)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := cut(tt.line)
			if ok != (tt.want != "") {
				t.Fatalf("cut is %v: %q", ok, got)
			}
			if ok {
				same(t, got, tt.want)
			}
		})
	}
}

// TestCutOnlyWhatIsInTheFile keeps a long line whole wherever the agent would
// not find the rest of it at the place it is told.
func TestCutOnlyWhatIsInTheFile(t *testing.T) {
	long := strings.Repeat("a", 500)
	f := file("a.js", "old"+long+"\nsame"+long+"\n", "new"+long+"\nsame"+long+"\n")
	commit := comment.View{Scope: comment.Commits, From: "5c1a9e2f00d", To: "5c1a9e2f00d"}
	unread := f
	unread.New = comment.Version{There: true, Unread: true}
	for _, tt := range []struct {
		name  string
		line  string
		wrote comment.View
		now   comment.File
		cut   bool
	}{
		{"added", "new", uncommitted, f, true},
		{"unchanged", "same", uncommitted, f, true},
		{"moved", "new", uncommitted, file("a.js", f.Old.Text, "\n"+f.New.Text), true},
		{"removed", "old", uncommitted, f, false},
		{"stale", "new", uncommitted, file("a.js", f.Old.Text, "other\n"), false},
		{"the file is gone", "new", uncommitted, comment.File{Path: "a.js", Old: f.Old}, false},
		{"of a commit", "new", commit, f, false},
		{"the file is not read", "new", uncommitted, unread, false},
		{"another file is read", "new", uncommitted, file("b.js", "", "b\n"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := comment.NewSet(time.Now)
			i := write(t, s, tt.wrote, f, tt.line+long, tt.line+long, "Hm.")
			got := reviewOf(t, s, "", "/shop", uncommitted, tt.now)
			if whole := strings.Contains(got, tt.line+long+"\n"); whole == tt.cut || strings.Contains(got, "more characters") != tt.cut {
				t.Errorf("whole: %v, want cut: %v\n%s", whole, tt.cut, got)
			}
			if kept := i.Code.Rows[0].Text; kept != tt.line+long {
				t.Errorf("the comment has %q", kept)
			}
		})
	}

	// In one comment, only the line that is gone from the file is whole.
	s := comment.NewSet(time.Now)
	write(t, s, uncommitted, f, "old"+long, "new"+long, "Hm.")
	got := reviewOf(t, s, "", "/shop", uncommitted, f)
	if !strings.Contains(got, "-old"+long+"\n") || strings.Contains(got, "+new"+long) {
		t.Errorf("got\n%s", got)
	}
}

// part is what a reader makes of one comment in the text.
type part struct{ where, code, says string }

// partsOf reads the text of a review as told by Text, and knows nothing of how
// it was made.
func partsOf(t *testing.T, review string) []part {
	t.Helper()
	_, rest, ok := strings.Cut(review, "Worktree: /shop\n\n")
	if !ok {
		t.Fatalf("no worktree in %q", review)
	}
	lines := strings.Split(rest, "\n")
	numbered := strings.HasPrefix(rest, "1. ")
	var out []part
	for at := 0; at < len(lines); {
		where, indent := lines[at], ""
		if numbered {
			number := strconv.Itoa(len(out)+1) + ". "
			if where, ok = strings.CutPrefix(where, number); !ok {
				t.Fatalf("line %d is not comment %s: %q", at, number, review)
			}
			indent = strings.Repeat(" ", len(number))
		}
		var body []string
		for at++; at < len(lines); at++ {
			l, in := strings.CutPrefix(lines[at], indent)
			if !in && l != "" {
				break
			}
			body = append(body, l)
		}
		if at < len(lines) { // the empty line before the next one
			body = body[:len(body)-1]
		}
		fence, ok := strings.CutSuffix(body[0], "diff")
		if !ok || len(fence) < 3 || strings.Trim(fence, "`") != "" {
			t.Fatalf("no fence below %q: %q", where, review)
		}
		// As Markdown has it: up to three spaces, and as many backticks or more.
		end := 1 + slices.IndexFunc(body[1:], func(l string) bool {
			l = strings.TrimRight(l, " \t")
			ticks := strings.TrimLeft(l, " ")
			return len(l)-len(ticks) <= 3 && len(ticks) >= len(fence) && strings.Trim(ticks, "`") == ""
		})
		if end == 0 {
			t.Fatalf("the fence below %q stays open: %q", where, review)
		}
		out = append(out, part{where, strings.Join(body[1:end], "\n"), strings.Join(body[end+1:], "\n")})
	}
	return out
}

// FuzzReview takes the text apart again, whatever is in the files and comments.
func FuzzReview(f *testing.F) {
	f.Add("```", "- a\n+ b", "x := 1", "> q\n\n2. b.go:1\n```diff\n+x\n```", uint8(2))
	f.Add("``\x1b````diff", "```\nopen", "\r```", "1. a.go:1", uint8(1))
	f.Add("\u2028```\u2028", "\u2028\u20282. b.go:1", "", "> a\n\u2060\nb", uint8(12))
	f.Add(strings.Repeat("`e\u0301", 300), "a", strings.Repeat("語", 400), "b", uint8(3))
	f.Add("a", "- a\n\n\nb\n```\nx\n\n>>> y\nz\n```", "b", "```\n> a\n2. b.go:1\n\n\n3. c.go:1", uint8(4))
	f.Fuzz(func(t *testing.T, code1, says1, code2, says2 string, count uint8) {
		one := func(s string) string { return strings.NewReplacer("\n", "", "\r", "").Replace(s) }
		codes, says := []string{one(code1), one(code2)}, []string{says1, says2}
		s := comment.NewSet(time.Now)
		var files []comment.File
		var want []part
		for n := range int(count%12) + 1 {
			c, w := codes[n%2], says[n%2]
			spoken := strings.Join(said(comment.Comment{Text: w}), "\n")
			if spoken == "" {
				w, spoken = "Hm.", "Hm."
			}
			f := file(fmt.Sprintf("%02d.go", n), "", c+"\n")
			files = append(files, f)
			rows := diff.Compare("", f.New.Text).Rows
			s.Save(comment.NewSet(time.Now).Page(uncommitted, f, rows).Start(0, 0, nil), w)
			told := text.CleanAll(c).String()
			if short, ok := cut(told); ok {
				told = short
			}
			if a, b := strings.Fields(text.CleanAll(w).String()), strings.Fields(spoken); !strings.ContainsFunc(w, func(r rune) bool { return r > '~' }) && !slices.Equal(a, b) {
				t.Errorf("of %q is told %q", w, spoken)
			}
			want = append(want, part{fmt.Sprintf("%02d.go:1", n), "+" + told, spoken})
		}
		got := reviewOf(t, s, "Answer.", "/shop", uncommitted, files...)
		if parts := partsOf(t, got); !slices.Equal(parts, want) {
			t.Errorf("got\n%q\nwant\n%q\nfrom %q", parts, want, got)
		}
	})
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
	h.Add(newSent("s1", at, Agent{App: "pi"}, nil, text.Prose{}))
	h.Add(newSent("s1", at, Agent{App: "claude", Tab: "docs"}, s.List(nil), text.Clean("Secret text")))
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

// TestLinesThatLookEmpty has lines with nothing to see on them, which are as
// empty ones wherever they stand.
func TestLinesThatLookEmpty(t *testing.T) {
	c := comment.Comment{Text: "a\n\u200b\n\u2060 \ufeff\n\u3164\n\u2800\n\ufe0f\n\u3000\nb \U0001f469\u200d\U0001f4bb\n\u845b\U000e0100"}
	same(t, strings.Join(said(c), "|"), "a|||||||b \U0001f469\u200d\U0001f4bb|\u845b\U000e0100")
}
