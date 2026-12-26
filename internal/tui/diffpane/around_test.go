package diffpane

import (
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/text"
)

// among is a pane of 40 lines, one of several, of which 10 rows are in sight.
func among(t *testing.T, a Around) *Pane {
	t.Helper()
	p := show(t, file(t, "a", "", numbered(40, nil)), settings(), 60, 10)
	p.SetAround(a)
	return p
}

func TestStepsPastTheEnds(t *testing.T) {
	p := among(t, Around{Above: 30, Below: 30})
	for _, c := range []struct{ n, left, row int }{{-1, 1, 0}, {5, 0, 5}, {-7, 2, 0}, {39, 0, 39}, {1, 1, 39}, {4, 4, 39}, {-39, 0, 0}} {
		left := p.Steps(c.n)
		if row, _ := p.CursorRow(); left != c.left || row != c.row {
			t.Errorf("%d steps leave %d, on row %d; want %d on row %d", c.n, left, row, c.left, c.row)
		}
	}
}

func TestScrollsOverWhatIsAround(t *testing.T) {
	p := among(t, Around{Above: 7, Below: 5})
	if p.Scroll(-100); p.Top() != -7 {
		t.Errorf("the top is %d, want what is above", p.Top())
	}
	if p.Scroll(100); p.Top() != 40+5-10 {
		t.Errorf("the top is %d, want what is below", p.Top())
	}
	p.SetTop(-20)
	if p.Top() != -20 {
		t.Errorf("the top is %d, and was told", p.Top())
	}
}

func TestComesInSightBelowWhatCovers(t *testing.T) {
	p := among(t, Around{Above: 9, Below: 9, Covered: 2})
	p.SetTop(20)
	p.Enter(30, 1)
	p.Steps(-15)
	if row, _ := p.CursorRow(); row != 15 || row-p.Top() != 2+p.Settings().ScrollOff {
		t.Errorf("the cursor is on row %d, with %d at the top", row, p.Top())
	}
	// The line that is the first in sight stays there when it is no longer covered.
	p.SetTop(20)
	p.SetAround(Around{Above: 9, Below: 9})
	if p.Top() != 20 {
		t.Errorf("the top went to %d", p.Top())
	}
}

func TestEnter(t *testing.T) {
	p := among(t, Around{})
	for _, c := range []struct{ row, by, want int }{{0, 1, 0}, {12, 1, 12}, {99, -1, 39}, {-3, 1, 0}} {
		p.Enter(c.row, c.by)
		if row, ok := p.CursorRow(); !ok || row != c.want || p.Top() != 0 {
			t.Errorf("row %d has the cursor on %d with %d at the top, want %d", c.row, row, p.Top(), c.want)
		}
	}
	// Of a line on several rows the first one is above: it is the next line then.
	p = show(t, file(t, "a", "", strings.Repeat("word ", 30)+"\nnext\n"), settings(), 60, 10)
	tall := p.heightOf(0)
	if tall < 2 {
		t.Fatal("the line does not wrap")
	}
	if p.Enter(1, 1); p.cursor != 1 {
		t.Errorf("going down the cursor is on line %d", p.cursor)
	}
	if p.Enter(1, -1); p.cursor != 0 {
		t.Errorf("going up the cursor is on line %d", p.cursor)
	}
}

func TestIdleHasNoCursor(t *testing.T) {
	p := among(t, Around{Idle: true})
	for y, l := range p.Part(0, 5).Lines {
		if strings.Contains(l.Plain(), "▎1") || strings.HasPrefix(l.Plain(), "▎") {
			t.Errorf("row %d has the cursor: %q", y, l.Plain())
		}
	}
	p.SetAround(Around{})
	if !strings.HasPrefix(p.Part(0, 1).Lines[0].Plain(), "▎") {
		t.Error("there is no cursor")
	}
}

func TestPartOfANote(t *testing.T) {
	p := show(t, Content{Note: Note{Head: text.Const("a binary file"), Why: []text.Line{text.Const("nothing to read")}}}, settings(), 40, 10)
	if p.Rows() != 3 {
		t.Fatalf("the note has %d rows", p.Rows())
	}
	if l := p.Part(2, 9).Lines; len(l) != 1 || !strings.Contains(l[0].Plain(), "nothing to read") {
		t.Errorf("its last row is %v", l)
	}
	if _, ok := p.CursorRow(); ok {
		t.Error("there is a cursor on a note")
	}
}
