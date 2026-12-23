package inputbox

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// cell is a character of the screen. A wide one is one cell here.
type cell struct {
	text   string
	dim    bool
	color  bool // is written in a color, whatever is behind it
	styled bool // has any style, dim too
}

type screen struct {
	rows [][]cell
	x, y int // of the cursor, from 0
}

// parse reads the text of a screen. It knows only what a terminal writes for a
// screen that stands still, and fails at anything else, at a screen without a
// cursor as well.
func parse(s string) (screen, bool) {
	out := screen{rows: [][]cell{nil}}
	last := func() *[]cell { return &out.rows[len(out.rows)-1] }
	var pen cell
	p := ansi.NewParser()
	for state := byte(0); s != ""; {
		seq, _, n, next := ansi.DecodeSequence(s, state, p)
		if n <= 0 {
			return screen{}, false
		}
		s, state = s[n:], next
		switch {
		case seq == "\r":
		case seq == "\n":
			out.rows = append(out.rows, nil)
		case strings.HasPrefix(seq, "\x1b["):
			params := p.Params()
			switch p.Command() {
			case 'm':
				pen.paint(params)
			case 'C': // cells that nothing was ever written to
				n, _, _ := params.Param(0, 1)
				const most = 10_000
				for range min(max(n, 1), most) {
					*last() = append(*last(), cell{text: " "})
				}
			case 'H':
				y, _, _ := params.Param(0, 1)
				x, _, _ := params.Param(1, 1)
				out.x, out.y = x-1, y-1
				return out, s == "" && x > 0 && y > 0
			default:
				return screen{}, false
			}
		case strings.HasPrefix(seq, "\x1b]8;"): // a link
		case seq[0] < ' ' || seq[0] == 0x7f:
			return screen{}, false
		default:
			c := pen
			c.text = seq
			*last() = append(*last(), c)
		}
	}
	return screen{}, false
}

// paint takes in an SGR sequence.
func (c *cell) paint(params ansi.Params) {
	if len(params) == 0 {
		c.dim, c.color, c.styled = false, false, false
	}
	for i := 0; i < len(params); i++ {
		n := params[i].Param(0)
		if n == 0 {
			c.dim, c.color, c.styled = false, false, false
			continue
		}
		c.styled = true
		switch {
		case n >= 30 && n <= 38 || n >= 90 && n <= 97:
			c.color = true
		case n == 39:
			c.color = false
		}
		switch n {
		case 2:
			c.dim = true
		case 22:
			c.dim = false
		case 38, 48, 58: // a color, whose numbers are no styles
			if params[i].HasMore() {
				break
			}
			if i+1 < len(params) && params[i+1].Param(0) == 2 {
				i += 4
			} else {
				i += 2
			}
		}
		for i < len(params) && params[i].HasMore() {
			i++
		}
	}
}
