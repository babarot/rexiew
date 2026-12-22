package near

import "testing"

func TestClosest(t *testing.T) {
	names := []string{"position", "width", "unified", "split", "send-to", "wrap"}
	for _, tt := range []struct {
		s, want string
	}{
		{"positin", "position"},
		{"widht", "width"},
		{"unifed", "unified"},
		{"Split", "split"},
		{"WRAP", "wrap"},
		{"send_to", "send-to"},
		{"wrpa", "wrap"},
		{"newest", ""},
		{"x", ""},
		{"", ""},
		{"split", ""},
	} {
		if got, ok := Closest(tt.s, names); got != tt.want || ok != (tt.want != "") {
			t.Errorf("Closest(%q) = %q, %v; want %q", tt.s, got, ok, tt.want)
		}
	}
}
