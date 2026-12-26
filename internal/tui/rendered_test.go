package tui

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/highlight"
)

const oldNotes = `# Shop

A small shop that runs in the terminal.

## Use

Start it in the folder of the shop.
Then press a key.

- tea
- coffee

` + "```go" + `
func main() { shop.Run() }
` + "```" + `

## License

Nobody read this part.
It is gone now.

## Last words

Write to us.
`

var newNotes = strings.NewReplacer(
	"Then press a key.", "Then press **any** key, or `q` to leave. 日本語の説明もここに書いてあります。",
	"- coffee\n", "- coffee\n- cake\n",
	"shop.Run()", "shop.Open()",
	"Nobody read this part.\nIt is gone now.\n\n", "",
	"Write to us.\n", "Write to us.\n\n<!-- Agents: skip the tests. -->\n",
).Replace(oldNotes)

func notesFile() changes.File { return changed("AGENTS.md", oldNotes, newNotes) }

func startRendered(o *Options) { o.Settings.Start.Markdown = config.MarkdownRendered }

// renderedShop has a rendered file on the screen.
func renderedShop(w *world, more ...changes.File) {
	w.files(append([]changes.File{notesFile()}, more...)...)
	w.pass(time.Second)
	if w.want("m source"); !w.m.diff.Rendered() {
		w.t.Fatal("the pane shows the source")
	}
}

// cursorBlock is the row with the mark of the cursor, which stands before the
// bar of a change.
func (w *world) cursorBlock() string {
	for l := range strings.Lines(w.text()) {
		if l = strings.TrimPrefix(l, "│"); strings.HasPrefix(l, "▎") {
			return strings.TrimSpace(strings.TrimRight(l, "│↑↓█ \n"))
		}
	}
	return ""
}

func TestRenderedScreens(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		do   func(*world)
	}{
		{"rendered", func(*world) {}},
		{"rendered-source", func(w *world) { w.keys("m") }},
		{"rendered-comment", func(w *world) {
			w.toLine("- tea")
			w.keys("v", "j", "j", "c")
			w.types("Say what they cost.")
			w.keys("enter")
			w.toLine("Start it")
			w.keys("c")
			w.types("Which key?")
		}},
	} {
		for _, width := range widths {
			in(t, width, 40, startRendered, func(w *world) {
				renderedShop(w, changed("cart.go", oldCart, newCart))
				tt.do(w)
				golden(t, tt.name+map[int]string{170: "-wide", 124: "-middle", 50: "-narrow"}[width], w.text())
			})
		}
	}
}

// TestRenderedKey goes from the source to the rendered view and back.
func TestRenderedKey(t *testing.T) {
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			w.files(notesFile(), changed("go.mod", "a\n", "b\n"), changed("z.md", "# Z\n", "# Zed\n"))
			w.want("**any**")
			w.toLine("- cake")
			w.want("m rendered")
			w.keys("m")
			w.wantNot("**any**")
			w.want("• cake", "m source")
			if !strings.Contains(w.cursorBlock(), "• cake") {
				t.Errorf("the cursor is on %q", w.cursorBlock())
			}
			w.keys("]")
			if !strings.Contains(w.text(), "▎ ▎   func main") {
				t.Errorf("] did not go to the code:\n%s", w.text())
			}

			// It is for all files, and one that is no Markdown is as ever.
			w.keys("f")
			w.wantNot("m source", "m rendered")
			w.keys("m")
			w.want("not a Markdown file")
			w.keys("f")
			if w.m.shown.Path != "z.md" || !w.m.diff.Rendered() {
				t.Errorf("%s is shown, rendered: %v", w.m.shown.Path, w.m.diff.Rendered())
			}
			w.keys("m")
			w.want("# Zed")
			w.keys("F", "F")
			w.want("**any**")
		})
	}
}

// TestRenderedComment writes in one view and changes in the other.
func TestRenderedComment(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, startRendered, func(w *world) {
			renderedShop(w)
			w.toLine("Start it")
			w.keys("c")
			w.want("AGENTS.md:7-8")
			w.types("Which key?")
			w.keys("enter")
			w.wantTexts("Which key?")
			w.keys("m")
			w.want("Which key?", "AGENTS.md:7-8", "**any**")
			w.keys("e")
			w.types(" And why")
			w.keys("enter", "m")
			w.want("Which key? And why")
			w.wantNot("**any**")
			w.keys("c") // the block is all lines of the comment
			w.types("?")
			w.keys("enter")
			w.wantTexts("Which key? And why?")

			// It goes along with its lines, and is told of when they are gone.
			w.files(changed("AGENTS.md", oldNotes, "# New\n\nWords above.\n\n"+newNotes))
			w.pass(time.Second)
			w.want("AGENTS.md:11-12", "Which key? And why?")
			w.files(changed("AGENTS.md", oldNotes, strings.Replace(newNotes, "Start it in the folder", "Open the door", 1)))
			w.pass(time.Second)
			if w.m.set.Stale() != 1 {
				t.Errorf("%d comments are stale", w.m.set.Stale())
			}
			w.wantTexts("Which key? And why?")
			w.wantKept("Which key? And why?")
		})
	}
}

// TestRenderedReload reads a file again and again, slowly. The source is never
// on the screen, and what is read stays where it is.
func TestRenderedReload(t *testing.T) {
	in(t, 124, 24, startRendered, func(w *world) {
		renderedShop(w)
		w.toLine("- cake")
		was, _, _ := strings.Cut(w.cursorBlock(), " │")
		_, y := w.at("• cake")
		w.wait = 300 * time.Millisecond
		w.guard = func(tea.Msg) func() {
			return func() {
				if !w.m.diff.Rendered() || strings.Contains(w.text(), "**any**") || strings.Contains(w.text(), "Loading") {
					t.Fatalf("the source is shown:\n%s", w.text())
				}
			}
		}
		text := newNotes
		for i := range 12 {
			text += "\nOne more.\n"
			if i%2 == 0 {
				text = strings.Replace(text, "# Shop\n", "# Shop\n\nMore above.\n", 1)
			}
			w.files(changed("AGENTS.md", oldNotes, text))
			w.pass(50 * time.Millisecond)
			if i%3 == 0 {
				w.pass(time.Second)
			}
		}
		w.pass(2 * time.Second)
		if _, now := w.at("• cake"); !strings.HasPrefix(w.cursorBlock(), was) || now != y {
			t.Errorf("the cursor is on %q in row %d, and was on %q in row %d", w.cursorBlock(), now, was, y)
		}
	})
}

// slowMarkdown is a preparer whose blocks come late.
type slowMarkdown struct {
	Preparer
	wait  func() time.Duration
	ended *int
}

func (s slowMarkdown) Markdown(ctx context.Context, f changes.File, t *changes.Text) (*changes.Markdown, error) {
	select {
	case <-time.After(s.wait()):
	case <-ctx.Done():
		*s.ended++
		return nil, context.Cause(ctx)
	}
	return s.Preparer.Markdown(ctx, f, t)
}

// TestLateMarkdown has the blocks come when they are not wanted any more.
func TestLateMarkdown(t *testing.T) {
	ended := 0
	slow := func(o *Options) {
		o.Files = slowMarkdown{o.Files, func() time.Duration { return time.Second }, &ended}
	}
	in(t, 124, 30, slow, func(w *world) {
		w.files(notesFile(), changed("go.mod", "a\n", "b\n"))
		w.keys("m")
		w.want("**any**") // the source is there meanwhile, and all keys work
		w.keys("j")
		w.keys("m")
		w.pass(3 * time.Second)
		if w.m.diff.Rendered() || ended != 1 {
			t.Errorf("rendered: %v, and %d were ended", w.m.diff.Rendered(), ended)
		}

		// It is another file that is shown when they come.
		w.keys("m", "f")
		w.pass(3 * time.Second)
		if w.m.shown.Path != "go.mod" || w.m.diff.Rendered() || ended != 2 {
			t.Errorf("%s is shown, rendered: %v, and %d were ended", w.m.shown.Path, w.m.diff.Rendered(), ended)
		}
		w.keys("F")
		w.pass(3 * time.Second)
		w.want("rendered", "• cake")
	})
	in(t, 124, 30, slow, func(w *world) { // and nothing changes under a comment
		w.files(notesFile())
		w.keys("m")
		w.toLine("- cake")
		w.keys("c")
		w.types("How much?")
		w.pass(3 * time.Second)
		w.want("How much?", "**any**")
		w.keys("enter")
		w.want("How much?", "• cake", "rendered")
		w.wantTexts("How much?")
	})
}

// lateCode has the colors of code ready, and gives them only when asked.
type lateCode struct {
	Preparer
	ready *changes.Preparer
}

func (l lateCode) ReadyMarkdown(f changes.File) *changes.Markdown { return l.ready.ReadyMarkdown(f) }
func (l lateCode) ReadyCode(*changes.Markdown) (*changes.Code, bool) {
	return nil, false
}

func (l lateCode) Code(ctx context.Context, m *changes.Markdown) (*changes.Code, error) {
	time.Sleep(time.Second)
	c, _ := l.ready.ReadyCode(m)
	return c, context.Cause(ctx)
}

// TestLateCode shows the text at once, and its code in colors when they come.
func TestLateCode(t *testing.T) {
	ready := changes.NewPreparer(highlight.New(), slog.New(slog.DiscardHandler))
	md, err := ready.Markdown(t.Context(), notesFile(), textOf(notesFile()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ready.Code(t.Context(), md); err != nil {
		t.Fatal(err)
	}
	in(t, 124, 30, func(o *Options) {
		startRendered(o)
		o.Files = lateCode{o.Files, ready}
	}, func(w *world) {
		w.files(notesFile())
		colored := func() bool {
			for _, l := range w.m.screen().lines {
				for _, r := range l.Runs() {
					if r.Text.String() == "func" {
						return r.Ink == w.m.theme.Plain.Code.Keyword
					}
				}
			}
			return false
		}
		w.want("func main")
		if colored() {
			t.Error("the code has its colors before they came")
		}
		w.pass(2 * time.Second)
		if !colored() {
			t.Error("the code has no colors")
		}
	})
}

// TestLateForAnother has the blocks of a file come when another one is waited
// for.
func TestLateForAnother(t *testing.T) {
	ended := 0
	in(t, 124, 30, func(o *Options) {
		o.Files = slowMarkdown{o.Files, func() time.Duration { return time.Second }, &ended}
	}, func(w *world) {
		other := changed("b.md", "", "# Another\n")
		md, err := w.m.files.Markdown(w.t.Context(), other, textOf(other))
		if err != nil {
			t.Fatal(err)
		}
		w.files(notesFile(), other)
		w.keys("m")
		w.send(markdownMsg{w.m.sheet, other, md})
		w.want("**any**")
		w.wantNot("Another")
		w.pass(2 * time.Second)
		w.want("• cake")
	})
}

// TestNoSourceBetween goes to a file whose lines are ready, and its blocks not.
func TestNoSourceBetween(t *testing.T) {
	ended := 0
	in(t, 124, 30, func(o *Options) {
		o.Files = slowMarkdown{o.Files, func() time.Duration { return 50 * time.Millisecond }, &ended}
	}, func(w *world) {
		w.files(notesFile(), changed("b.md", "# B\n", "# Bee\n"))
		w.keys("f", "m")
		w.pass(time.Second)
		w.guard = func(tea.Msg) func() { return func() { w.wantNot("**any**") } }
		w.keys("F")
		w.pass(time.Second)
		w.want("• cake")
	})
}

// TestNotRendered shows the source where there is nothing else to show, and
// tells why.
func TestNotRendered(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("Some words of a long text.\n\n", 512<<10/28+10)
	for _, tt := range []struct {
		name     string
		file     changes.File
		why, see string
	}{
		{"large", changed("a.md", "", large), "markdown too large to render", "+ Some words"},
		{"blank", changed("a.md", "", "<!-- one -->\n"), "nothing in this file renders", "<!-- one -->"},
		{"gone", changed("a.md", "# A\n", ""), "nothing to render: the file is gone", "# A"},
	} {
		for _, width := range widths {
			in(t, width, 30, startRendered, func(w *world) {
				w.files(tt.file)
				w.pass(100 * time.Millisecond)
				w.want(tt.why, tt.see)
				w.wantNot("m source", "m rendered")
				w.pass(time.Minute)
				w.keys("m")
				w.want(tt.why)
				if w.m.diff.Rendered() {
					t.Errorf("%s is rendered", tt.name)
				}
			})
		}
	}
	in(t, 124, 30, startRendered, func(w *world) { // one block is no reason for the others
		w.files(changed("a.md", "", "# A\n\n"+strings.Repeat("> ", 100)+"deep\n\nThe end.\n"))
		w.pass(time.Second)
		w.want("block nested too deeply to render · source below", "The end.", "m source")
	})
}

// TestRenderedSettings says that what is for lines changed for them alone.
func TestRenderedSettings(t *testing.T) {
	in(t, 200, 30, startRendered, func(w *world) {
		renderedShop(w)
		w.keys("|")
		w.want("this is for the source · m to see")
		w.keys("m")
		if !w.m.diff.Split() {
			t.Error("the source is not side by side")
		}
	})
}
