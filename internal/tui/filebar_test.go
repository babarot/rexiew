package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// onFile fails unless a file is on the screen, and the file bar tells that.
func (w *world) onFile(path string) {
	w.t.Helper()
	if w.m.shown.Path != path || !strings.Contains(w.text(), path+" ▴") && !strings.Contains(w.text(), path+" ▾") {
		w.t.Fatalf("%s is not on the screen, but %s:\n%s", path, w.m.shown.Path, w.text())
	}
}

// barAt is the row that the file bar begins in, and false when there is none.
func (w *world) barAt() (int, bool) {
	l := w.m.layout()
	return w.m.height - l.keys - l.files, l.files > 0
}

// mixed is files whose keys take one row and two, and whose names are short and
// long.
func mixed() []changes.File {
	return append(shop(), changed("internal/storage/postgres/migrations/0007_cart_discounts.sql", "", numbered("sql", 9)),
		changed("a/b.md", "", "# Title\n\ntext\n"))
}

// TestFileBarPlaces has every cell of the three parts do the same in every file,
// however long its name is, so that one can go on without looking. A second row of
// keys moves the bar by one row, and a press in the middle of it still hits it.
func TestFileBarPlaces(t *testing.T) {
	t.Parallel()
	for _, width := range []int{leastBarWidth, 40, 50, 53, narrowWidth - 1} {
		in(t, width, 40, nil, func(w *world) {
			w.files(mixed()...)
			first, _ := w.barAt()
			below := w.m.layout().keys
			side := w.m.besideWidth()
			for range mixed() {
				y, ok := w.barAt()
				if !ok || y != first+below-w.m.layout().keys || y < first-1 || y > first+1 {
					t.Fatalf("%d wide: the file bar went from row %d to %d:\n%s", width, first, y, w.text())
				}
				for dy := range fileBarRows {
					for x := range width {
						want := keymap.ListHide
						if x < side {
							want = keymap.PrevFile
						} else if x >= width-side {
							want = keymap.NextFile
						}
						if got := w.owner(x, y+dy); got != (fileBarPlace{want}) {
							t.Fatalf("%d wide: cell %d,%d of the file bar is for %v, not %v", width, x, dy, got, want)
						}
					}
				}
				w.click(width-1, first+1)
			}
		})
	}
}

// TestFileBarGoes goes through the files at the same place, also around the ends
// and with the list open.
func TestFileBarGoes(t *testing.T) {
	t.Parallel()
	in(t, 53, 40, nil, func(w *world) {
		w.files(shop()...)
		y, _ := w.barAt()
		for _, want := range []string{"cart/cart_test.go", "go.mod", "README.md", "cart/cart.go"} {
			w.click(52, y+1)
			w.onFile(want)
		}
		w.click(0, y+1)
		w.onFile("README.md")

		w.click(26, y+1)
		w.want("files (4)", "README.md ▾")
		if now, _ := w.barAt(); now != y {
			t.Errorf("the list moves the file bar from row %d to %d", y, now)
		}
		w.click(26, y+1)
		w.wantNot("files (4)")
		w.onFile("README.md")
		for _, tap := range []struct {
			x    int
			want string
		}{{0, "go.mod"}, {52, "README.md"}} {
			w.keys("z")
			w.click(tap.x, y+1)
			w.wantNot("files (4)")
			w.onFile(tap.want)
		}

		// The comments of the file are told there.
		w.comments("more 3")
		w.want("4/4  ●1 +60 -45")
	})
	// One file has no other.
	in(t, 53, 40, nil, func(w *world) {
		w.files(changed("only.go", "", "package only\n"))
		y, _ := w.barAt()
		w.want("1/1  +1 -0")
		for _, x := range []int{0, 52} {
			if got, ok := w.owner(x, y+1).(fileBarPlace); ok {
				t.Errorf("cell %d goes to %v", x, got.does)
			}
			w.click(x, y+1)
			w.onFile("only.go")
		}
	})
}

// TestFileBarHides leaves its rows to what is written, and to the diff on a low
// screen. The header tells the file then, with its folder.
func TestFileBarHides(t *testing.T) {
	t.Parallel()
	hidden := func(w *world, what string) {
		w.t.Helper()
		if _, ok := w.barAt(); ok {
			w.t.Errorf("the file bar is there while %s:\n%s", what, w.text())
		}
		if row := strings.Split(w.text(), "\n")[1]; !strings.HasPrefix(row, " cart/cart.go ") {
			w.t.Errorf("while %s the second row is %q", what, row)
		}
	}
	in(t, 53, 40, nil, func(w *world) {
		w.files(shop()...)
		bar, _ := w.barAt()
		for i, row := range []int{1, bar, bar + 1, bar + 2} {
			w.toLine([]string{"line 21", "line 22", "line 23", "Total() (int"}[i])
			w.keys("c")
			w.types("kept")
			hidden(w, "a comment is written")
			w.click(26, row)
			if w.m.writing() || w.m.set.Len() != i+1 {
				t.Fatalf("a press on row %d leaves %d comments:\n%s", row, w.m.set.Len(), w.text())
			}
			w.onFile("cart/cart.go")
			w.wantNot("files (4)")
			w.keys("esc", "esc")
		}
		for _, key := range []string{"ctrl+f", ":"} {
			w.keys(key)
			if w.m.bar == nil {
				t.Fatalf("%s opens no line to type in", key)
			}
			hidden(w, "a line to type in is open")
			w.click(5, 1)
			w.wantNot("files (4)")
			w.keys("esc")
		}
	})
	in(t, 53, leastBarred-1, nil, func(w *world) {
		w.files(shop()...)
		hidden(w, "the screen is low")
		w.click(30, 1)
		w.want("files (4)")
		w.keys("esc")
		w.send(tea.WindowSizeMsg{Width: 53, Height: leastBarred})
		w.onFile("cart/cart.go")
	})
	for _, width := range []int{narrowWidth, 170} {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			if _, ok := w.barAt(); ok {
				t.Errorf("there is a file bar on a screen of %d columns", width)
			}
		})
	}
	in(t, 53, 40, nil, func(w *world) {
		w.files()
		if _, ok := w.barAt(); ok {
			t.Error("there is a file bar without a file")
		}
		w.openPR(shopPR())
		w.keys("3")
		if _, ok := w.barAt(); ok {
			t.Error("there is a file bar in the PR tab")
		}
	})
}

// TestFileBarWheel scrolls the diff with a finger that comes down on the bar.
func TestFileBarWheel(t *testing.T) {
	t.Parallel()
	in(t, 53, 20, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("text", 40)), changed("b.txt", "", numbered("more", 40)))
		y, _ := w.barAt()
		for dy := range fileBarRows {
			for _, x := range []int{0, 26, 52} {
				w.want("text 1 ")
				w.wheel(x, y+dy, 1)
				w.wantNot("text 1 ")
				w.onFile("a.txt")
				w.wheel(x, y+dy, -1)
			}
		}
		// The list has it while it is open.
		w.keys("z")
		w.pass(time.Second) // the wheel of before has come to rest
		w.wheel(0, y+1, 1)
		w.want("text 1 ")
		w.keys("enter")
		w.onFile("b.txt")
	})
}

// TestFileBarUnderPopups has the bar stay right above the keys, and whole, behind a popup in
// the middle of the screen, and joined to nothing below one that is over it.
func TestFileBarUnderPopups(t *testing.T) {
	t.Parallel()
	in(t, 50, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comments("line 21")
		first, _ := w.barAt()
		below := w.m.layout().keys
		for _, key := range []string{"z", "C", "?", ","} {
			w.keys(key)
			if w.m.over == nil {
				t.Fatalf("%s opens no popup", key)
			}
			y, _ := w.barAt()
			if y != first+below-w.m.layout().keys { // the keys of a popup can take one more
				t.Errorf("after %s the bar went from row %d to %d:\n%s", key, first, y, w.text())
			}
			rows := strings.Split(w.text(), "\n")
			if above, below := strings.Contains(rows[y], "┬"), strings.Contains(rows[y+fileBarRows], "┴"); above != below {
				t.Errorf("after %s the lines of the bar do not meet the rules:\n%s", key, w.text())
			}
			w.keys("esc")
		}
	})
}

// TestFileBarFrames has no other look for the bar when the panes have no frame.
func TestFileBarFrames(t *testing.T) {
	t.Parallel()
	var was string
	for _, frame := range []string{config.FrameNone, config.FrameRounded, config.FrameSquare} {
		in(t, 53, 40, func(o *Options) { o.Settings.Panes.Frame = frame }, func(w *world) {
			w.files(shop()...)
			if now := fmt.Sprint(w.text()); was == "" {
				was = now
			} else if now != was {
				t.Errorf("%s changes the screen:\n%s", frame, now)
			}
		})
	}
}

// TestQuitHint has the way to quit on a narrow screen only where it takes no row
// from the diff.
func TestQuitHint(t *testing.T) {
	t.Parallel()
	in(t, 40, 40, nil, func(w *world) {
		w.files(shop()...)
		w.want("c comment · z files · ? keys · q quit")
		w.comments("line 21")
		w.toLine("line 22")
		w.want("c comment · s send · z files · ? keys")
		w.wantNot("q quit")
	})
}
