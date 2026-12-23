package highlight

import (
	"errors"
	"strings"
	"testing"
)

// TestCode finds a language by what people call it in a text.
func TestCode(t *testing.T) {
	h := New()
	for _, tt := range []struct {
		lang, src string
		want      bool
	}{
		{"go", "func a() {}", true}, {"Go", "func a() {}", true}, {"golang", "func a() {}", true}, {" go ", "func a() {}", true},
		{"py", "def a(): pass", true}, {"yml", "a: 1", true}, {"", "func a() {}", false}, {"no such one", "func", false},
		{"http", "GET / HTTP/1.1\n\nfunc", false}, {strings.Repeat("go", 50), "func", false},
	} {
		l, err := h.Code(t.Context(), tt.lang, tt.src)
		if err != nil || (len(l.At(1)) > 0) != tt.want {
			t.Errorf("%q gives %v, %v", tt.lang, l, err)
		}
	}
	l, _ := h.Code(t.Context(), "go", "x\nfunc a() {}")
	if got := l.At(2); len(got) == 0 || got[0].Kind != Keyword || got[0].End != 4 {
		t.Errorf("the second line is %v", got)
	}
	if _, err := h.Code(t.Context(), "go", strings.Repeat("x", maxBytes+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too much gives %v", err)
	}
}

func TestKnown(t *testing.T) {
	for lang, want := range map[string]bool{"go": true, "Python": true, "sh": true, "text": true, "": false, "run-this": false, "run-this.go": false, "http": false} {
		if Known(lang) != want {
			t.Errorf("%q: %v", lang, !want)
		}
	}
}

func TestOffsets(t *testing.T) {
	src := "\ta日b"
	drawn := func(s string) int { return len(strings.ReplaceAll(s, "\t", "    ")) }
	at := Offsets(src, drawn)
	for _, tt := range [][2]int{{0, 0}, {1, 4}, {2, 5}, {3, 5}, {5, 8}, {6, 9}, {99, 9}, {1, 4}, {-1, 0}} {
		if got := at(tt[0]); got != tt[1] {
			t.Errorf("byte %d is at %d, want %d", tt[0], got, tt[1])
		}
	}
}
