package changes

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
)

// source is Go code of about n lines. Each tenth line has edit in it.
func source(n int, edit string) string {
	var b strings.Builder
	b.WriteString("package a\n")
	for i := range n / 5 {
		e := ""
		if i%2 == 0 {
			e = edit
		}
		fmt.Fprintf(&b, "\n// f%d adds.\nfunc f%d(a int) int {\n\treturn a + %d%s\n}\n", i, i, i, e)
	}
	return b.String()
}

// manyFiles is a repository with 3,000 changed files of 100 lines.
func manyFiles(b *testing.B) string {
	b.Helper()
	dir := filepath.Join(b.TempDir(), "repo")
	gittest.Init(b, dir)
	for _, edit := range []string{"", " + 1"} {
		for i := range 3000 {
			gittest.Write(b, dir, fmt.Sprintf("d%d/f%d.go", i%100, i), fmt.Sprintf("// %d\n", i)+source(100, edit))
		}
		if edit == "" {
			gittest.Commit(b, dir, "a")
		}
	}
	return dir
}

func BenchmarkFirstList(b *testing.B) {
	dir := manyFiles(b)
	for b.Loop() {
		if u := next(b, NewReader(open(b, dir), Uncommitted{}, quiet)); len(u.State.Files) != 3000 {
			b.Fatalf("%d files, %v", len(u.State.Files), u.Err)
		}
	}
}

// BenchmarkReadAgain is one read after one of the files changed, without the
// wait for the look that finds it.
func BenchmarkReadAgain(b *testing.B) {
	dir := manyFiles(b)
	r := NewReader(open(b, dir), Uncommitted{}, quiet)
	next(b, r)
	for i := 0; b.Loop(); i++ {
		gittest.Write(b, dir, "d0/f0.go", source(100, fmt.Sprintf(" + %d", i+2)))
		s, t, err := r.read(b.Context(), false)
		if _, ok := r.take(s, t, err); !ok || err != nil {
			b.Fatalf("nothing changed, %v", err)
		}
	}
}

// BenchmarkFile makes one file ready: an ordinary one, and one of 40,000 lines,
// near the largest that gets colors, with as many before the edit.
func BenchmarkFile(b *testing.B) {
	for _, n := range []int{300, 40_000} {
		f := changed("a.go", source(n, ""), source(n, " + 1"))
		b.Run(fmt.Sprintf("text/%d", n), func(b *testing.B) {
			for b.Loop() {
				p := newPreparer()
				if _, err := p.Text(b.Context(), f); err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(p.kept.size), "kept-bytes")
			}
		})
		b.Run(fmt.Sprintf("colors/%d", n), func(b *testing.B) {
			for b.Loop() {
				p := newPreparer()
				if _, err := p.Colors(b.Context(), f); err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(p.kept.size), "kept-bytes")
			}
		})
	}
	p := newPreparer()
	f := changed("a.go", source(300, ""), source(300, " + 1"))
	_, _ = p.Text(b.Context(), f)
	_, _ = p.Colors(b.Context(), f)
	b.Run("again", func(b *testing.B) {
		for b.Loop() {
			p.Ready(f)
		}
	})
}
