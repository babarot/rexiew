package release

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/text"
)

const pull = " by @someone in https://github.com/babarot/rexiew/pull/"

const changelog = "# Changelog\n\n" +
	"## [v0.6.0](https://github.com/babarot/rexiew/compare/v0.5.0...v0.6.0) - 2026-12-20\n\n" +
	"### New Features\n" +
	"- Keep lines in sight with `diff.scroll_off`" + pull + "61\n" +
	"* Read [the notes](javascript:alert) <b>here</b>" + pull + "58\n" +
	"### Bug fixes\n" +
	"- Keep the box on the screen by @renovate[bot] in https://github.com/babarot/rexiew/pull/60\r\n" +
	"### New Contributors\n" +
	"- @someone made their first contribution in https://github.com/babarot/rexiew/pull/58\n\n" +
	"## [v0.6.0-rc.1](https://github.com/babarot/rexiew/compare/v0.5.0...v0.6.0-rc.1) - 2026-12-18\n" +
	"- Of a pre-release" + pull + "57\n" +
	"## [v0.4.1](https://github.com/babarot/rexiew/compare/v0.4.0...v0.4.1) - 2026-12-05\n" +
	"- An old fix" + pull + "52\n" +
	"## [v0.5.0](https://github.com/babarot/rexiew/compare/v0.4.0...v0.5.0) - 2026-12-02\n" +
	"### Empty\n### Improvements\n" +
	"- Written by hand\n" +
	"- From elsewhere by @x in https://github.com/x/y/pull/9\n" +
	"\nSome words\n  - and more\n" +
	"## [v0.1.0](https://github.com/babarot/rexiew/commits/v0.1.0)\n"

func notes(src string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(src)) }
}

// told is the releases as short text.
func told(rs []Release) string {
	var b strings.Builder
	for _, r := range rs {
		fmt.Fprintf(&b, "%s %s\n", r.Version, r.Date)
		for _, g := range r.Groups {
			fmt.Fprintf(&b, "  %s\n", g.Name)
			for _, c := range g.Changes {
				fmt.Fprintf(&b, "    %s|%d\n", c.Title, c.Number)
			}
		}
	}
	return b.String()
}

func TestNotes(t *testing.T) {
	dir := t.TempDir()
	h := newHub(t, notes(changelog))
	write(t, dir, recordFile, `{"checked_at":"2026-12-23T11:00:00Z","latest":"0.6.0"}`)
	// The user asks for them, so no setting stops it.
	p := open(dir, h, "0.5.0", func(o *Options) { o.Env = append(o.Env, noCheck+"=1") })
	n, err := p.Notes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const want = `v0.6.0 2026-12-20
  New Features
    Keep lines in sight with ` + "`diff.scroll_off`" + `|61
    Read [the notes](javascript:alert) <b>here</b>|58
  Bug fixes
    Keep the box on the screen|60
v0.5.0 2026-12-02
  Improvements
    Written by hand|0
    From elsewhere|0
v0.4.1 2026-12-05
  Changes
    An old fix|52
v0.1.0 
`
	if got := told(n.Releases); got != want || n.At != v(6) {
		t.Errorf("at %v:\n%s", n.At, got)
	}
	c := n.Releases[0].Groups[0].Changes[0]
	if got := c.URL(); got != "https://github.com/babarot/rexiew/pull/61" || (Change{}).URL() != "" {
		t.Errorf("the address is %q", got)
	}
	if h.last.URL.Path != "/files/v0.6.0/CHANGELOG.md" {
		t.Errorf("read %s", h.last.URL)
	}

	// They are kept while rexiew runs, until a newer release is known.
	if _, err := p.Notes(t.Context()); err != nil || h.asked.Load() != 1 {
		t.Errorf("read %d times, %v", h.asked.Load(), err)
	}
	write(t, dir, lastFile, "0.7.0")
	h.say(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	if n, err := p.Notes(t.Context()); err == nil || n.At != v(6) || len(n.Releases) != 4 {
		t.Errorf("when it fails: %+v, %v; want those from before", n, err)
	}
	h.say(notes("## v0.7.0 - 2026-12-22\n- More" + pull + "70\n" + changelog))
	if n, err := p.Notes(t.Context()); err != nil || n.At != v(7) || len(n.Releases) != 5 {
		t.Errorf("%+v, %v", n, err)
	}
}

func TestNotesFail(t *testing.T) {
	elsewhere := newHub(t, notes(changelog))
	for name, answer := range map[string]http.HandlerFunc{
		"not found":    func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
		"another host": leads(elsewhere.URL + "/files/v0.5.0/CHANGELOG.md"),
		"a web page":   notes("<!doctype html><title>Sign in</title>"),
		"empty":        notes(""),
		"too large, with nothing in it": func(w http.ResponseWriter, _ *http.Request) {
			for range 64 {
				_, _ = w.Write(make([]byte, maxNotes/8))
			}
		},
		"slow": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(changelog))
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := open(t.TempDir(), newHub(t, answer), "0.5.0")
			if name == "slow" {
				p.notesTime = 50 * time.Millisecond
			}
			if n, err := p.Notes(t.Context()); err == nil || len(n.Releases) != 0 {
				t.Errorf("got %+v, %v", n, err)
			}
		})
	}
	if n := elsewhere.asked.Load(); n != 0 {
		t.Errorf("the other host was asked %d times", n)
	}
}

// TestNoNotes has builds that are no release ask nobody, whatever their version
// is and whatever releases ran here before.
func TestNoNotes(t *testing.T) {
	h := newHub(t, notes(changelog))
	dir := t.TempDir()
	write(t, dir, lastFile, "0.6.0")
	write(t, dir, recordFile, `{"checked_at":"2026-12-23T11:00:00Z","latest":"0.6.0"}`)
	for _, running := range []string{"0.0.0", "0.5.0", "0.7.0"} {
		for _, released := range []bool{false, true} {
			if released && running != "0.0.0" {
				continue
			}
			p := open(dir, h, running, func(o *Options) { o.Released = released })
			if n, err := p.Notes(t.Context()); !errors.Is(err, ErrNoRelease) || len(n.Releases) != 0 || h.asked.Load() != 0 {
				t.Errorf("%s, released %v: %+v, %v after %d requests", running, released, n, err, h.asked.Load())
			}
		}
	}
}

// A long file is read from its start, up to a whole line.
func TestLongNotes(t *testing.T) {
	var b strings.Builder
	b.WriteString("## v0.5.0 - 2026-12-20\n- " + strings.Repeat("長", 2*maxTitle) + pull + "1\n")
	for b.Len() < 2*maxNotes {
		b.WriteString("- Do one more thing" + pull + "2\n")
	}
	n, err := open(t.TempDir(), newHub(t, notes(b.String())), "0.5.0").Notes(t.Context())
	if err != nil || len(n.Releases) != 1 {
		t.Fatalf("%d releases, %v", len(n.Releases), err)
	}
	all := n.Releases[0].Groups[0].Changes
	if got := all[0].Title.String(); got != strings.Repeat("長", maxTitle-1)+"…" {
		t.Errorf("the title is %q", got)
	}
	for _, c := range all[1:] {
		if c.Title.String() != "Do one more thing" || c.Number != 2 {
			t.Fatalf("half a line is there: %+v", c)
		}
	}
	if len(all) < 1000 {
		t.Errorf("only %d changes are left", len(all))
	}
}

// Whatever a title has in it, the Markdown shows it as it is, and nothing in it
// is a link or makes a block of its own.
func TestNotesAsMarkdown(t *testing.T) {
	for _, title := range []string{
		"Read [the notes](javascript:alert) and ![one](file:///etc/passwd)",
		"See https://example.com/a_b_c, www.example.com, ftp://example.com and me@example.com",
		"<https://example.com> <a href='x'>y</a> <!-- z --> &lt;b&gt; &#91;",
		"[x] done", "# no heading", "> no quote", "1. no item", "- no item", "+ no item", "---", "===", "| a | b |",
		`a \ b \* c *d* __e__ ~~f~~ [^1] [g]: h`,
		"one ` alone", "``two`` of them", "an empty `` one", "```go",
		"日本語の *題* と 🎉",
	} {
		r := parseNotes("## v0.5.0\n### Bug *fixes*\n- " + title + pull + "7\n")
		if len(r) != 1 || len(r[0].Groups) != 1 {
			t.Fatalf("%q: %+v", title, r)
		}
		texts, styles := render(t, r[0])
		if want := "Bug *fixes*\n" + title + " (#7)\n"; texts != want {
			t.Errorf("%q is shown as\n%s", title, texts)
		}
		if styles[markdown.Link] || styles[markdown.CodeSpan] {
			t.Errorf("%q has the styles %v", title, styles)
		}
	}
	r := parseNotes("## v0.5.0\n### Bug fixes\n- Read `diff.scroll_off` and `[a](b)`" + pull + "7\n")
	if texts, styles := render(t, r[0]); texts != "Bug fixes\nRead diff.scroll_off and [a](b) (#7)\n" || !styles[markdown.CodeSpan] || styles[markdown.Link] {
		t.Errorf("code is shown as %q in %v", texts, styles)
	}
	// What a terminal would obey is gone, and what turns the text around.
	r = parseNotes("## v0.5.0\n### A\x1b[31m\n- b\x1b]8;;http://x\x07\u202ec" + pull + "7\n")
	if got := r[0].Markdown().String(); strings.ContainsAny(got, "\x1b\x07\u202e") {
		t.Errorf("got %q", got)
	}
}

// pen counts each byte as a cell: the rows are wide enough for any text here.
type pen struct{}

func (pen) Next(text.Line, int) (size, cells int) { return 1, 1 }

// render is the text of r on the screen without the marks before it, and which
// kinds of text are in it.
func render(t *testing.T, r Release) (string, map[markdown.Kind]bool) {
	t.Helper()
	doc, err := markdown.ParseMessage(t.Context(), r.Markdown())
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	kinds := map[markdown.Kind]bool{}
	for i := range doc.Blocks {
		for _, row := range doc.Blocks[i].Rows(10_000, true, pen{}) {
			for _, run := range row.Runs[row.Lead:] {
				kinds[run.Kind] = true
				b.WriteString(run.Text.String())
			}
			if len(row.Runs) > 0 {
				b.WriteByte('\n')
			}
		}
	}
	return b.String(), kinds
}
