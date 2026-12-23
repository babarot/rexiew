package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMatchNames(t *testing.T) {
	names := []string{"Makefile", "a:3", "cart/cart.go", "cart/discart.go", "cartography/x.go", "cmd/art.go", "go.mod", "日本/語.go"}
	changed := []string{"cmd/art.go", "gone/cart.md"}
	has := func(p string) bool { return slices.Contains(changed, p) }
	for _, c := range []struct {
		words string
		want  string
	}{
		{"", "cmd/art.go gone/cart.md Makefile a:3 cart/cart.go cart/discart.go cartography/x.go go.mod 日本/語.go"},
		{"cart", "gone/cart.md cart/cart.go cart/discart.go cartography/x.go cmd/art.go"},
		{" cart.go:12 ", "cart/cart.go:12 cart/discart.go:12 cmd/art.go:12 cartography/x.go:12"},
		{"cart.go:12:7", "cart/cart.go:12 cart/discart.go:12 cmd/art.go:12 cartography/x.go:12"},
		{"cart.go:", "cart/cart.go cart/discart.go cmd/art.go cartography/x.go"},
		{"a:3", "a:3"},
		{"make", "Makefile"}, {"MAKE", ""}, {"語", "日本/語.go"},
		{"art.go:99999999999999999999999", "cmd/art.go:9223372036854775807 cart/cart.go:9223372036854775807 cart/discart.go:9223372036854775807 cartography/x.go:9223372036854775807"},
	} {
		files, all := matchNames(context.Background(), c.words, changed, has, names)
		var got []string
		for _, f := range files {
			s := f.path
			if f.line > 0 {
				s += fmt.Sprint(":", f.line)
			}
			got = append(got, s)
		}
		if s := strings.Join(got, " "); s != c.want || all != len(files) {
			t.Errorf("%q finds %q, %d; want %q", c.words, s, all, c.want)
		}
	}
	files, _ := matchNames(context.Background(), "ctg", nil, has, names)
	if len(files) == 0 || !slices.Equal(files[0].marks, []int{0, 3, 5}) {
		t.Errorf("the letters of %+v are not marked", files)
	}
	many := make([]string, 300)
	for i := range many {
		many[i] = fmt.Sprint("f", i)
	}
	if files, all := matchNames(context.Background(), "f", nil, has, many); len(files) != namesMost || all != 300 {
		t.Errorf("%d of %d files are listed", len(files), all)
	}
	ctx, end := context.WithCancel(context.Background())
	end()
	if files, _ := matchNames(ctx, "f", nil, has, many); files != nil {
		t.Error("it goes on after its end")
	}
}

func BenchmarkMatchNames(b *testing.B) {
	names := make([]string, 100_000)
	for i := range names {
		names[i] = fmt.Sprintf("internal/pkg%d/module%d/file%d.go", i%50, i/100, i)
	}
	for _, words := range []string{"file73210", "imf9", "nowhere"} {
		b.Run(words, func(b *testing.B) {
			for b.Loop() {
				matchNames(b.Context(), words, nil, func(string) bool { return false }, names)
			}
		})
	}
}
