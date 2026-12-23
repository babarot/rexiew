package draw

import (
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/text"
)

func TestFlow(t *testing.T) {
	piece := func(apart, s string) Piece { return Piece{Run{Text: text.Code(apart)}, Run{Text: text.Code(s)}} }
	pieces := []Piece{piece("", "rexiew v0.4.0"), piece("  ", "v0.5.0 is out"), piece(" · ", ""), piece(" · ", "update with Nix")}
	for w, want := range map[int][]string{
		46: {"rexiew v0.4.0  v0.5.0 is out · update with Nix"},
		45: {"rexiew v0.4.0  v0.5.0 is out", "update with Nix"},
		20: {"rexiew v0.4.0", "v0.5.0 is out", "update with Nix"},
		13: {"rexiew v0.4.0", "v0.5.0 is out", "update with", "Nix"},
		6:  {"rexiew", "v0.4.0", "v0.5.0", "is out", "update", "with", "Nix"},
	} {
		var got []string
		for _, l := range (Pen{}).Flow(w, pieces...) {
			got = append(got, l.Plain())
			if l.Width() > w {
				t.Errorf("at %d %q is %d wide", w, l.Plain(), l.Width())
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("at %d the rows are %q, want %q", w, got, want)
		}
	}
	if got := (Pen{}).Flow(10); len(got) != 0 {
		t.Errorf("nothing makes %d rows", len(got))
	}
	for w := range 9 { // whatever fits
		var all strings.Builder
		for _, l := range (Pen{}).Flow(w, pieces...) {
			all.WriteString(strings.ReplaceAll(l.Plain(), " ", ""))
		}
		if got := all.String(); got != "rexiewv0.4.0v0.5.0isoutupdatewithNix" && !strings.Contains(got, "·") {
			t.Errorf("at %d there is only %q", w, got)
		}
	}
}
