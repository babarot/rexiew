// Package panetest helps the tests of the panes: the screens they are compared
// with, a theme, and what made-up input is taken from.
package panetest

import (
	"flag"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

var update = flag.Bool("update", false, "rewrite the screens in testdata")

// Mocha is the theme the panes are tested in.
func Mocha(t testing.TB) *theme.Theme {
	t.Helper()
	th, err := theme.Choose(theme.Dark, "latte", "mocha", theme.Terminal{})
	if err != nil {
		t.Fatal(err)
	}
	return &th
}

// Screen is the text of what a pane shows. It checks that there are h lines, each
// of them w cells wide as the pen measures and as it says itself.
func Screen(t testing.TB, lines []draw.Line, pen draw.Pen, w, h int) []string {
	t.Helper()
	if len(lines) != h {
		t.Fatalf("%d lines in a pane %d high", len(lines), h)
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		if got := pen.Widths.StringWidth(l.String()); got != w || l.Width() != w {
			t.Fatalf("line %d is %d wide and says %d, in a pane %d wide: %q", i, got, l.Width(), w, l.Plain())
		}
		out[i] = l.Plain()
	}
	return out
}

// Golden compares a screen with the file in testdata that has the name of the
// test, or writes that file when the tests run with -update.
func Golden(t testing.TB, got string) {
	t.Helper()
	path := filepath.Join("testdata", filepath.Base(t.Name())+".txt")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the screen is not that of %s; look at it, and run go test -update to take it.\ngot:\n%swant:\n%s", path, got, want)
	}
}

// Pick is where made-up input comes from. It gives a number from 0 up to n,
// without n.
type Pick func(n int) int

// Seeded picks by the numbers of a seed.
func Seeded(seed int64) Pick { return rand.New(rand.NewSource(seed)).Intn }

// Fuzzed picks by the bytes of the fuzzer.
func Fuzzed(b []byte) Pick {
	at := 0
	return func(n int) int {
		if len(b) == 0 {
			return 0
		}
		v := int(b[at%len(b)])<<8 | int(b[(at*7+3)%len(b)])
		at++
		return (v + at/len(b)) % n
	}
}
