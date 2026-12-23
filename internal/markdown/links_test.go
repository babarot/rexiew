package markdown

import (
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/tui/draw"
)

// TestDest tells of each run where its link goes.
func TestDest(t *testing.T) {
	long := "https://example.com/" + strings.Repeat("a", maxURL)
	for _, tt := range []struct{ name, src, want string }{
		{"two side by side", "[a](https://a.test)[b](https://b.test)", "a>https://a.test| |(https://a.test)>https://a.test|b>https://b.test| |(https://b.test)>https://b.test"},
		{"bold in it", "[a **b**](https://a.test)", "a >https://a.test|b>https://a.test| |(https://a.test)>https://a.test"},
		{"alone", "<https://a.test>", "https://a.test>https://a.test"},
		{"without a scheme", "www.a.test", "www.a.test>http://www.a.test"},
		{"by a name", "[a][x]\n\n[x]: https://a.test", "a>https://a.test| |(https://a.test)>https://a.test"},
		{"html", `<a href="https://a.test">a</a> b`, "a>https://a.test| |(https://a.test)>https://a.test| b"},
		{"in the document", "[a](#b)", "a"},
		{"a picture in it", "[![a](https://p.test)](https://a.test)", "image >https://a.test|a>https://a.test| >https://a.test|(https://p.test)>https://p.test| |(https://a.test)>https://a.test"},
		{"too long to be told", "[a](" + long + ")", "a| |(" + shortURL(long) + ")"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, err := Parse(t.Context(), tt.src)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range d.Blocks[0].Rows(1000, true, draw.Pen{}) {
				for _, run := range r.Runs {
					s := run.Text.String()
					if run.Dest != "" {
						s += ">" + run.Dest
					}
					got = append(got, s)
				}
			}
			if s := strings.Join(got, "|"); s != tt.want {
				t.Errorf("got  %s\nwant %s", s, tt.want)
			}
		})
	}
}
