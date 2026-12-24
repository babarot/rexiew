package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
)

func mouseTo(x, y int) tea.Msg { return tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft} }

func mouseDown(x, y int) tea.Msg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }

func mouseUp(x, y int) tea.Msg { return tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft} }

func (w *world) wantCopied(want ...string) {
	w.t.Helper()
	if !slices.Equal(w.copied, want) {
		w.t.Fatalf("copied are %q, want %q", w.copied, want)
	}
}

func TestDragCopies(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		x, y := w.at("sum := 0")
		w.send(mouseDown(x, y), mouseTo(x+2, y+1), mouseTo(x+2, y), mouseUp(x+2, y))
		w.want("copied 3 chars")
		w.wantNot("+ comment")
		w.wantCopied("sum")

		// At once another one, which is no double click.
		w.send(mouseDown(x, y), mouseTo(x+7, y), mouseUp(x+7, y))
		w.want("copied 8 chars")
		if w.m.writing() {
			t.Fatal("two drags write a comment")
		}
		w.pass(time.Second)
		w.click(x, y)
		w.want("+ comment")
		w.wantCopied("sum", "sum := 0")

		// Escape drops it, and so does a popup.
		w.pass(time.Second)
		for _, k := range []string{"esc", "?"} {
			w.send(mouseDown(x, y), mouseTo(x+7, y))
			w.keys(k)
			w.send(mouseTo(x+3, y), mouseUp(x+3, y))
			w.keys("esc", "esc")
		}
		w.wantCopied("sum", "sum := 0")

		// So does what tells of a release that got lost.
		for _, msg := range []tea.Msg{
			tea.WindowSizeMsg{Width: 171, Height: 40},
			tea.MouseMotionMsg{X: x + 7, Y: y, Button: tea.MouseNone},
			tea.PasteMsg{Content: "words"},
		} {
			w.send(mouseDown(x, y), mouseTo(x+7, y), msg, mouseUp(x+7, y))
			if w.m.drag != nil {
				t.Errorf("%T: the text is still held", msg)
			}
			w.pass(time.Second)
		}
		w.wantCopied("sum", "sum := 0")

		// While a comment is written it only leaves that.
		w.pass(time.Second)
		w.keys("c")
		w.types("words")
		bx, by := w.at("words")
		w.send(mouseDown(bx, by), mouseTo(bx+3, by), mouseUp(bx+3, by))
		w.wantCopied("sum", "sum := 0")
		w.keys("esc")
	})
	in(t, 50, 40, nil, func(w *world) {
		w.files(shop()...)
		x, y := w.at("sum := 0")
		w.send(mouseDown(x, y), mouseTo(x+2, y), mouseUp(x+2, y))
		w.wantCopied()
	})
}

// TestDragPastTheEdge goes on by itself, and with the wheel.
func TestDragPastTheEdge(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("new", 100)))
		x, y := w.at("new 5")
		w.send(mouseDown(x, y), mouseTo(x+4, 19))
		w.pass(10 * dragGap)
		w.send(tea.MouseWheelMsg{X: x, Y: 10, Button: tea.MouseWheelDown}, mouseTo(x, 10), mouseUp(x, 10))
		if len(w.copied) != 1 || !strings.HasPrefix(w.copied[0], "new 5\nnew 6\n") || strings.Count(w.copied[0], "\n") < 10 {
			t.Errorf("copied are %q", w.copied)
		}
	})
}

// TestDragReread tells when what was chosen is not there any more.
func TestDragReread(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("new", 9)))
		x, y := w.at("new 5")
		w.send(mouseDown(x, y), mouseTo(x+4, y+1))
		w.files(changed("a.txt", "", "first\n"+numbered("new", 9)))
		w.send(mouseUp(x+4, y+1))
		w.wantCopied("new 5\nnew 6")
		_, y = w.at("new 5")
		w.send(mouseDown(x, y), mouseTo(x+4, y+1))
		w.files(changed("a.txt", "", "first\n"+numbered("other", 9)))
		w.send(mouseUp(x+4, y+1))
		w.want("not copied: the text has changed")
		w.wantCopied("new 5\nnew 6")
	})
}

func TestDragCopiesText(t *testing.T) {
	in(t, 170, 50, startRendered, func(w *world) {
		renderedShop(w)
		x, y := w.at("Start it")
		w.send(mouseDown(x, y), mouseTo(x+500, y), mouseUp(x+500, y))
		w.wantCopied("Start it in the folder of the shop. Then press any key, or q to leave. 日本語の説明もここに書いてあります。")
	})
	in(t, 170, 50, nil, func(w *world) {
		pr := shopPR()
		pr.Body = messageOf("One " + strings.Repeat("and more ", 30) + "end.\n\n- a list\n\n> quoted\n")
		w.openPR(pr)
		x, y := w.at("One and")
		_, to := w.at("quoted")
		w.send(mouseDown(x, y), mouseTo(x+50, to), mouseUp(x+50, to))
		w.wantCopied("One " + strings.Repeat("and more ", 30) + "end.\n\n• a list\n\nquoted")
		w.want("copied 296 chars")

		x, y = w.at("for _, it")
		w.send(mouseDown(x, y), mouseTo(x+50, y+1), mouseUp(x+50, y+1))
		if got := w.copied[1]; got != "for _, it := range c.items {\n        sum += it.Price * it.Qty" {
			t.Errorf("code is %q", got)
		}
	})
}

func TestWheelSideways(t *testing.T) {
	long := strings.Repeat("0123456789", 40) + "\n"
	in(t, 170, 20, func(o *Options) { o.Settings.Diff.Wrap = false }, func(w *world) {
		w.files(changed("a.txt", "", long+numbered("new", 100)))
		x, y := w.at("0123")
		wheel := func(b tea.MouseButton, mod tea.KeyMod) {
			w.send(tea.MouseWheelMsg{X: x, Y: y, Button: b, Mod: mod})
		}
		starts := func(want string) {
			t.Helper()
			if row := []rune(strings.Split(w.text(), "\n")[y]); string(row[x:x+4]) != want {
				t.Fatalf("the line starts with %q, want %q", string(row[x:x+4]), want)
			}
		}
		wheel(tea.MouseWheelDown, tea.ModShift)
		starts("8901")
		wheel(tea.MouseWheelRight, 0)
		starts("6789")
		wheel(tea.MouseWheelLeft, 0)
		wheel(tea.MouseWheelUp, tea.ModShift)
		wheel(tea.MouseWheelUp, tea.ModShift)
		starts("0123")
		wheel(tea.MouseWheelDown, 0)
		w.wantNot("0123")

		// Behind a popup nothing moves.
		w.keys("g", "?")
		before := w.text()
		if wheel(tea.MouseWheelRight, 0); w.text() != before {
			t.Error("the lines move behind a popup")
		}
		w.keys("esc")

		// Lines that wrap have nothing at the side.
		w.keys("w", "g")
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp}, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp})
		before = w.text()
		if wheel(tea.MouseWheelRight, 0); w.text() != before {
			t.Error("the wheel to the side moves lines that wrap")
		}
		if wheel(tea.MouseWheelDown, tea.ModShift); w.text() == before {
			t.Error("the wheel with shift does nothing")
		}
	})
}

const linked = "# Links\n\nRead [the plan](https://example.com/plan?a=1) and [github.com](https://github.com@evil.example/), " +
	"[apple](https://\u0430pple.com/), [here](#links), [mail](mailto:a@example.com), [file](docs/a.md).\n"

func TestLinks(t *testing.T) {
	in(t, 170, 30, startRendered, func(w *world) {
		renderedShop(w, changed("links.md", "", linked))
		w.clickOn("links.md")
		w.pass(time.Second)
		w.clickOn("the plan")
		w.want("click again to open https://example.com/plan?a=1")
		if len(w.hub.opened) != 0 {
			t.Fatalf("one click opened %q", w.hub.opened)
		}
		if !strings.Contains(w.cursorBlock(), "Read") {
			t.Errorf("the cursor is on %q", w.cursorBlock())
		}
		// A double click tells it only. The wait begins anew with its second press.
		w.pass(doublePress - time.Millisecond)
		w.clickOn("the plan")
		w.pass(askTime - time.Millisecond)
		w.want("click again to open https://example.com/plan?a=1")
		if len(w.hub.opened) != 0 || w.m.writing() {
			t.Fatalf("a double click opened %q, writing %v", w.hub.opened, w.m.writing())
		}
		w.clickOn("(https://example.com") // on another part of it
		w.want("opened the link in the browser")
		if !slices.Equal(w.hub.opened, []string{"https://example.com/plan?a=1"}) {
			t.Errorf("opened were %q", w.hub.opened)
		}
		if w.m.writing() {
			t.Error("two clicks on a link write a comment")
		}

		// Anything between the two begins anew.
		for _, between := range []func(){
			func() { w.pass(askTime + time.Second) },
			func() { w.keys("j") },
			func() { w.keys("esc") },
			func() { w.clickOn("Links") },
			func() {
				x, y := w.at("Read")
				w.send(mouseDown(x, y), mouseTo(x+3, y), mouseUp(x+3, y))
			},
		} {
			w.pass(messageTime)
			w.clickOn("the plan")
			w.want("click again to open")
			between()
			w.wantNot("click again to open")
			w.pass(messageTime)
			w.clickOn("the plan")
			w.want("click again to open")
			w.keys("esc")
		}

		for _, s := range []string{"github.com", "apple"} {
			w.clickOn(s)
			w.want("this link is not opened: its address can pass for another one")
			w.clickOn(s)
			w.pass(messageTime)
		}
		for _, s := range []string{"here", "mail", "file"} {
			w.clickOn(s)
			w.wantNot("again to open", "not opened")
			w.pass(time.Second)
		}
		if len(w.hub.opened) != 1 {
			t.Errorf("opened were %q", w.hub.opened)
		}
	})
}

func TestPullLinks(t *testing.T) {
	for _, width := range []int{170, 50} {
		in(t, width, 40, nil, func(w *world) {
			pr := shopPR()
			pr.Body = messageOf("See [the plan](https://example.com/plan).\n")
			w.openPR(pr)
			w.clickOn("the plan")
			w.want("https://example.com/plan")
			w.want(map[bool]string{true: "click again to open ", false: "tap again: "}[width > 100])
			w.clickOn("the plan")
			if len(w.hub.opened) != 0 {
				t.Errorf("a double click opened %q", w.hub.opened)
			}
			w.pass(doublePress)
			w.clickOn("the plan")
			w.want("opened the link in the browser")
			if !slices.Equal(w.hub.opened, []string{"https://example.com/plan"}) {
				t.Errorf("opened were %q", w.hub.opened)
			}
		})
	}
	// One in a box. The click before chose its comment, and no double click comes of
	// the two.
	in(t, 170, 60, nil, func(w *world) {
		pr := shopPR()
		pr.Threads[0].Comments[0].Body = messageOf("As in [the plan](https://example.com/plan).")
		w.openPR(pr)
		w.clickOn("As in")
		w.clickOn("the plan")
		w.want("click again to open https://example.com/plan")
		if !w.m.pr.open {
			t.Error("it goes to the line")
		}
	})
}

// TestOpens refuses an address that does not tell plainly whose it is.
func TestOpens(t *testing.T) {
	for url, want := range map[string]bool{
		"https://example.com":                                       true,
		"https://example.com:1/a:b":                                 true,
		"http://example.com:65535":                                  true,
		"https://[::1]/a":                                           true,
		"https://[::1]:8080/a":                                      true,
		"https://example.com:65536/":                                false,
		"https://example.com:0443/":                                 false,
		"https://example.com:0/":                                    false,
		"https://example.com:/":                                     false,
		"https://[::1]:0443/":                                       false,
		"https://ex\u0430mple.com/":                                 false,
		"https://example.com@a.example/":                            false,
		"mailto:a@example.com":                                      false,
		"https://evil.example:" + strings.Repeat("0", 160) + "443/": false,
	} {
		if _, ok := opens(url); ok != want {
			t.Errorf("%q opens: %v", url, ok)
		}
	}
}

// TestAddress keeps whose address it is in sight.
func TestAddress(t *testing.T) {
	in(t, 100, 20, nil, func(w *world) {
		for _, tt := range []struct {
			url  string
			room int
			want string
		}{
			{"https://example.com/a", 40, "https://example.com/a"},
			{"https://example.com/" + strings.Repeat("a", 99), 24, "https://example.com/aaa…"},
			{"https://example.com/abc", 20, "https://example.com…"},
			{"https://github.com.login.evil.example/abc", 16, "…n.evil.example…"},
			{"https://github.com.login.evil.example", 14, "….evil.example"},
		} {
			got := w.m.address(forge.ParseLink(tt.url), tt.room)
			if w.m.pen.Width(got) > tt.room || got.String() != tt.want {
				t.Errorf("%s in %d is %q, want %q", tt.url, tt.room, got, tt.want)
			}
		}
		w.m.asking = question{what: askOpen, id: "https://example.com/" + strings.Repeat("a", 200)}
		row := strings.TrimRight(strings.Split(w.text(), "\n")[19], " ")
		if !strings.HasPrefix(row, " click again to open https://example.com/aaa") || !strings.HasSuffix(row, "a…") || w.m.pen.Width(text.Code(row)) > 98 {
			t.Errorf("the row is %q", row)
		}
	})
}
