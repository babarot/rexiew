package changes

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/markdown"
)

func mdFile(old, now string) File {
	v := func(s string) git.Version {
		if s == "" {
			return git.Version{}
		}
		return git.Version{ID: s[:min(len(s), 200)], Content: git.Content{Text: s}}
	}
	return File{File: git.File{Path: "a.md", Old: v(old), New: v(now)}}
}

func TestIsMarkdown(t *testing.T) {
	for name, want := range map[string]bool{"README.md": true, "a/B.MD": true, "x.markdown": true, "x.mkd": true, "md": false, "a.md.go": false, "a.mdx": false, ".md": true} {
		if got := IsMarkdown(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestMarkdown(t *testing.T) {
	p := NewPreparer(highlight.New(), slog.New(slog.DiscardHandler))
	make := func(f File) *Markdown {
		t.Helper()
		text, err := p.Text(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := p.Markdown(t.Context(), f, text)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	const code = "```go\nfunc a() {}\n```\n"
	f := mdFile("# A\n\nOld.\n\n"+code, "# A\n\nNew.\n\n"+code+"\n```go\nfunc b() {}\n```\n")
	if p.ReadyMarkdown(f) != nil {
		t.Error("it is known before it was read")
	}
	m := make(f)
	if m.Why != nil || len(m.Items) != 4 || m.Items[1].Change != markdown.Changed || m.Items[3].Change != markdown.Added {
		t.Fatalf("it is %+v", m)
	}
	if p.ReadyMarkdown(f) != m {
		t.Error("it is not kept")
	}
	if c, all := p.ReadyCode(m); all || c.Lines(m.Doc.Blocks[2].Code[0]) != nil {
		t.Error("the colors are known before they were found")
	}
	c, err := p.Code(t.Context(), m)
	if err != nil || len(c.Lines(m.Doc.Blocks[2].Code[0]).At(1)) == 0 || len(c.Lines(m.Doc.Blocks[3].Code[0]).At(1)) == 0 {
		t.Errorf("the code has no colors: %v", err)
	}
	if _, all := p.ReadyCode(m); !all {
		t.Error("the colors are not kept")
	}
	// The next version has those of the code that is the same at once.
	next := make(mdFile("# A\n\nOld.\n\n"+code, "# A\n\nNewer.\n\n"+code+"\n```go\nfunc c() {}\n```\n"))
	c, all := p.ReadyCode(next)
	if all || len(c.Lines(next.Doc.Blocks[2].Code[0]).At(1)) == 0 {
		t.Error("the code that stayed lost its colors")
	}
	if (*Code)(nil).Lines(markdown.Code{}) != nil {
		t.Error("no colors are some")
	}

	for name, tt := range map[string]struct {
		f    File
		want error
	}{
		"gone":  {mdFile("# A\n", ""), errNoText},
		"blank": {mdFile("", "<!-- a -->\n"), errBlank},
		"large": {mdFile("", strings.Repeat("Some words.\n\n", 50_000)), markdown.ErrTooLarge},
	} {
		if m := make(tt.f); !errors.Is(m.Why, tt.want) || m.Doc != nil {
			t.Errorf("%s gives %v", name, m.Why)
		}
	}
	// The name of a language is nothing that hides in new code, and all else is.
	for now, want := range map[string]bool{"```go\na\n```\n": false, "```do-this\na\n```\n": true, "```go do this\na\n```\n": true, "- a <!-- b -->\n  ```go\n  a\n  ```\n": true} {
		m := make(mdFile("# A\n", "# A\n\n"+now))
		if got := m.Items[1].Unseen; got != want {
			t.Errorf("%q: something is not seen: %v", now, got)
		}
	}
	if m := make(mdFile("```go\na\n```\n", "```sh\na\n```\n")); !m.Items[0].Unseen {
		t.Error("nothing tells that the language is another")
	}
	// An old version that cannot be read is no reason not to show the new one.
	if m := make(mdFile(strings.Repeat("Other words.\n\n", 50_000), "# A\n")); m.Why != nil || len(m.Items) == 0 {
		t.Errorf("next to a large old version it is %+v", m)
	}

	ctx, stop := context.WithCancelCause(t.Context())
	gone := errors.New("not wanted")
	stop(gone)
	f = mdFile("", "# Another\n\n```go\nvar x = 1\n```\n")
	if _, err := p.Markdown(ctx, f, nil); !errors.Is(err, gone) {
		t.Errorf("ended, it gives %v", err)
	}
	if _, err := p.Code(ctx, make(f)); !errors.Is(err, gone) {
		t.Errorf("ended, the colors give %v", err)
	}
}
