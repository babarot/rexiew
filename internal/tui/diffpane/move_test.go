package diffpane

import (
	"fmt"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/panetest"
)

// long is a file of 100 lines with a change at 40 and at 80.
func long(t testing.TB) Content {
	return file(t, "long.txt", numbered(100, nil), numbered(100, map[int]string{40: "forty\n", 80: "eighty\nmore\n"}))
}

// End moves the cursor to the last line, or the box below it, and to its end. No
// key does that, but the tests need to get there.
func (p *Pane) End() {
	if !p.ready() {
		return
	}
	last := p.stopNear(len(p.items)-1, 1)
	p.step(last)
	if h := p.heightOf(last); h > p.height {
		p.within = h - 1
	}
	p.moveIn()
	p.follow(p.settings.ScrollOff)
}

func TestMove(t *testing.T) {
	p := show(t, long(t), settings(), 80, 12)
	wantMarked(t, p, "opening", "40 - line 40")
	for _, step := range []struct {
		name string
		do   func()
		want string
	}{
		{"down", func() { p.Down(1) }, "40 + forty"},
		{"next change", func() { p.NextChange() }, "80 - line 80"},
		{"down 2", func() { p.Down(2) }, "81 + more"},
		{"previous change, from inside one", func() { p.PrevChange() }, "80 - line 80"},
		{"previous change", func() { p.PrevChange() }, "40 - line 40"},
		{"start", func() { p.Start() }, "… … ⋯ 36 unmodified lines @@ -37,7 +37,7 @@"},
		{"up at the start", func() { p.Down(-1) }, "… … ⋯ 36 unmodified lines @@ -37,7 +37,7 @@"},
		{"end", func() { p.End() }, "… … ⋯ 17 unmodified lines"},
		{"down at the end", func() { p.Down(1) }, "… … ⋯ 17 unmodified lines"},
		{"page up", func() { p.Page(-1) }, "… … ⋯ 33 unmodified lines @@ -77,7 +77,8 @@"},
		{"half a page down", func() { p.HalfPage(1) }, "80 + eighty"},
		{"half a page up", func() { p.HalfPage(-1) }, "… … ⋯ 33 unmodified lines @@ -77,7 +77,8 @@"},
	} {
		step.do()
		wantMarked(t, p, step.name, step.want)
	}
	p.End()
	if p.NextChange() {
		t.Error("there is a change after the last line")
	}
	p.Start()
	if p.PrevChange() {
		t.Error("there is a change before the first line")
	}
}

// TestPrevChangeAtTop stops on a change that the file starts with.
func TestPrevChangeAtTop(t *testing.T) {
	p := show(t, file(t, "new", "", numbered(9, nil)), settings(), 80, 12)
	p.End()
	if !p.PrevChange() {
		t.Error("no change found")
	}
	wantMarked(t, p, "previous change", "1 + line 1")
}

func TestScrollOff(t *testing.T) {
	s := settings()
	for _, tt := range []struct{ off, h, down, wantTop, up, wantUp int }{
		{3, 20, 16, 0, 0, 0},
		{3, 20, 17, 1, 13, 1}, // three lines stay below the cursor
		{3, 20, 30, 14, 14, 13},
		{0, 20, 19, 0, 0, 0},
		{0, 20, 20, 1, 19, 1},
		{99, 9, 30, 26, 1, 25}, // at most to the middle
	} {
		s.ScrollOff = tt.off
		p := show(t, file(t, "new", "", numbered(100, nil)), s, 80, tt.h)
		p.Down(tt.down)
		if p.top != tt.wantTop {
			t.Errorf("%+v: %d down, the top is %d", tt, tt.down, p.top)
		}
		p.Down(-tt.up)
		if p.top != tt.wantUp {
			t.Errorf("%+v: %d up again, the top is %d", tt, tt.up, p.top)
		}
		marked(t, p)
	}
}

// TestCursorStaysInSight goes through a file in a pane of a few rows.
func TestCursorStaysInSight(t *testing.T) {
	for h := 1; h < 6; h++ {
		p := show(t, long(t), settings(), 40, h)
		p.Start()
		p.OpenFold()
		for i, do := range []func(){
			func() { p.Down(1) }, func() { p.Down(1) }, func() { p.HalfPage(1) }, func() { p.Down(-1) },
			func() { p.Page(1) }, func() { p.Page(1) }, func() { p.Page(-1) }, func() { p.End() }, func() { p.Start() },
		} {
			before := marked(t, p)
			do()
			if got := marked(t, p); got == "" || got == before {
				t.Errorf("%d rows high, step %d: the cursor went from %q to %q", h, i, before, got)
			}
		}
	}
}

// TestTallLine goes through a line higher than the pane by pages.
func TestTallLine(t *testing.T) {
	var words strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&words, "w%d ", i)
	}
	p := show(t, file(t, "a", "", "start\n"+words.String()+"THE-END\nnext\n"), settings(), 100, 20)
	seen := map[string]bool{}
	pages := 0
	for ; pages < 100; pages++ {
		s := strings.Join(screen(t, p), "\n")
		for w := range strings.FieldsSeq(s) {
			seen[w] = true
		}
		if p.cursor == 2 {
			break
		}
		p.HalfPage(1)
	}
	for i := range 2000 {
		if !seen[fmt.Sprintf("w%d", i)] {
			t.Fatalf("w%d was never in sight", i)
		}
	}
	if !seen["THE-END"] || pages > 20 {
		t.Errorf("%d half pages, and the end in sight: %v", pages, seen["THE-END"])
	}
	p.Page(-1)
	if p.cursor != 1 || p.within == 0 {
		t.Errorf("a page up from after the line, the cursor is on row %d of row %d", p.within, p.cursor)
	}
	for range 100 {
		p.Page(-1)
	}
	wantMarked(t, p, "many pages up", "1 + start")
	p.Down(1)
	if y := at(t, p, "w0 w1"); y != 0 {
		t.Errorf("the start of the line is at %d after stepping onto it", y)
	}
}

func TestWheelAndClick(t *testing.T) {
	p := show(t, file(t, "new", "", numbered(100, nil)), settings(), 80, 20)
	p.Scroll(3)
	p.Scroll(3)
	if got := at(t, p, "line 7"); got != 0 {
		t.Errorf("line 7 is at %d after scrolling 6 rows", got)
	}
	if marked(t, p) != "" || p.cursor != 0 {
		t.Error("the wheel moved the cursor")
	}
	// A click near the edge does not scroll to make room around the cursor.
	for _, line := range []string{"line 7", "line 26", "line 15"} {
		y := at(t, p, line)
		if got := press(t, p, 30, line); got != OnLine {
			t.Errorf("pressed %d", got)
		}
		if at(t, p, line) != y {
			t.Errorf("a click on %s scrolled", line)
		}
		wantMarked(t, p, "a click", strings.TrimPrefix(line, "line ")+" + "+line)
	}
	p.Scroll(1000)
	if got := at(t, p, "line 100"); got != 19 {
		t.Errorf("the last line is at %d at the end", got)
	}
	p.Scroll(-1000)
	p.Down(1)
	wantMarked(t, p, "a key after the wheel", "16 + line 16")
	if got := p.Press(p.View().Places.At(-1, 3), false); got != OnNothing {
		t.Errorf("a press outside is %d", got)
	}
}

func TestScrollbar(t *testing.T) {
	p := show(t, file(t, "new", "", numbered(100, nil)), settings(), 80, 20)
	bar := func(y int) {
		t.Helper()
		if got := p.Press(p.View().Places.At(79, y), false); got != OnBar {
			t.Errorf("pressed %d", got)
		}
	}
	bar(19)
	bar(19)
	bar(0)
	if p.top != 1 || p.cursor != 0 {
		t.Errorf("two rows down and one up, the top is %d and the cursor on %d", p.top, p.cursor)
	}
	bar(18)
	if p.top != 80 {
		t.Errorf("at the end of the track the top is %d", p.top)
	}
	bar(1)
	if p.top != 0 {
		t.Errorf("at the start of the track the top is %d", p.top)
	}
	// Without the need for one its column is empty, and is nothing to press.
	p = show(t, file(t, "new", "", "a\n"), settings(), 80, 20)
	if got := p.View().Places.At(79, 5); got.Target != nil {
		t.Errorf("pressed %v", got)
	}
}

func TestFolds(t *testing.T) {
	p := show(t, long(t), settings(), 80, 16)
	if p.OpenFold() {
		t.Error("a line opened")
	}
	p.Start()
	if c, _ := p.Cursor(); c.Folded != 36 || c.Row != 0 {
		t.Errorf("the cursor is on %+v", c)
	}
	if p.Right() != Went {
		t.Error("the fold did not open")
	}
	wantMarked(t, p, "opening", "1 1 line 1")
	p.Down(20)
	wantMarked(t, p, "going down", "21 21 line 21")
	if p.Left() != Went {
		t.Error("the lines did not fold")
	}
	wantMarked(t, p, "folding", "… … ⋯ 36 unmodified lines @@ -37,7 +37,7 @@")

	// A click opens one, and nothing above it moves.
	p.Down(9)
	y := at(t, p, "⋯ 33")
	if got := press(t, p, 5, "⋯ 33"); got != OnFold {
		t.Errorf("pressed %d", got)
	}
	wantMarked(t, p, "a click on the fold", "44 44 line 44")
	if got := at(t, p, "line 44"); got != y {
		t.Errorf("the first line is at %d, the fold was at %d", got, y)
	}

	// Elsewhere there is nothing to scroll while lines wrap.
	p.NextChange()
	if p.Left() != Nothing || p.Right() != Nothing {
		t.Error("wrapped lines scrolled")
	}
}

func TestSideways(t *testing.T) {
	s := settings()
	s.Wrap = false
	line := "var long = \"" + strings.Repeat("ab", 60) + "end\"\n"
	p := show(t, file(t, "b.go", numbered(20, nil), numbered(20, map[int]string{20: line})), s, 80, 12)
	if got := strings.Join(screen(t, p), "\n"); strings.Contains(got, "end\"") || !strings.Contains(got, "ab…") {
		t.Fatalf("the long line is not cut:\n%s", got)
	}
	n := 0
	for ; !strings.Contains(strings.Join(screen(t, p), "\n"), "end\""); n++ {
		if n > 20 {
			t.Fatal("20 steps do not reach the end of the line")
		}
		p.Right()
	}
	if n != 9 { // 136 cells in 67, by 8
		t.Errorf("%d steps to the end of the line", n)
	}
	for range 5 {
		p.Right()
	}
	if p.across != n*sideways {
		t.Errorf("scrolled %d past the end", p.across-n*sideways)
	}
	// The lines fold only once they are scrolled back.
	p.Start()
	p.OpenFold()
	for i := range n {
		if p.Left() != Went || p.items[0].kind == foldItem {
			t.Fatalf("folded after %d steps", i)
		}
	}
	if p.Left() != Went || p.items[0].kind != foldItem {
		t.Error("did not fold once scrolled back")
	}
	// Wide characters at the left edge are cut in half.
	p = show(t, file(t, "b", "", "a"+strings.Repeat("日", 60)+"\n"), s, 60, 3)
	p.Right()
	if got := screen(t, p)[0]; !strings.HasPrefix(got, "▎   1 +  日日") {
		t.Errorf("scrolled into a wide character: %q", got)
	}
}

func TestSplitCursor(t *testing.T) {
	s := settings()
	s.View = config.ViewSplit
	c := file(t, "a", "one\ntwo\nthree\nlast\n", "1\n2\n3\n4\n5\nlast\n")
	p := show(t, c, s, MinSplitWidth+1, 10)
	if !p.Split() {
		t.Fatal("not side by side")
	}
	on := func(after string, old, now int) {
		t.Helper()
		if c, _ := p.Cursor(); c.Old != old || c.New != now {
			t.Errorf("after %s the cursor is on %+v, want %d and %d", after, c, old, now)
		}
	}
	on("opening", 1, 0)
	p.Down(1)
	on("down", 0, 2)
	p.Down(3)
	on("down 3", 0, 5)
	p.PrevChange()
	on("previous change", 1, 0)
	p.Down(1)
	press(t, p, 5, "two")
	on("a click at the left", 2, 0)
	press(t, p, 100, "two")
	on("a click at the right", 0, 2)
	press(t, p, 5, "4") // the left is empty there
	on("a click on an empty side", 0, 4)
	p.Down(1)
	p.Down(1)
	on("the last line", 4, 6)

	p.SetSize(MinSplitWidth, 10, false)
	if p.Split() {
		t.Error("side by side without the room for it")
	}
	on("getting narrower", 4, 6)
	p.SetSize(MinSplitWidth+50, 10, true)
	if p.Split() {
		t.Error("side by side on a narrow screen")
	}
}

// TestPairsAcrossOneRun has the cursor inside of a run whose start is beside
// another line.
func TestPairsAcrossOneRun(t *testing.T) {
	s := settings()
	s.View = config.ViewSplit
	p := show(t, file(t, "a", numbered(40, nil), numbered(40, map[int]string{5: "five\n", 30: "thirty\n"})), s, 160, 30)
	p.NextChange()
	p.Down(1)
	p.Down(-1) // on the new side of the pair now
	p.PrevChange()
	if c, _ := p.Cursor(); c.Old != 5 {
		t.Errorf("the cursor is on %+v", c)
	}
}

// TestKeepsPlace changes how the file is laid out under a reader.
func TestKeepsPlace(t *testing.T) {
	var now strings.Builder
	for i := range 200 {
		fmt.Fprintf(&now, "line %d %s\n", i+1, strings.Repeat("word ", i%40))
	}
	changes := map[string]func(p *Pane){
		"narrower":  func(p *Pane) { p.SetSize(60, 20, true) },
		"wider":     func(p *Pane) { p.SetSize(170, 20, false) },
		"no wrap":   func(p *Pane) { s := p.settings; s.Wrap = false; p.SetSettings(s) },
		"split":     func(p *Pane) { s := p.settings; s.View = config.ViewSplit; p.SetSettings(s); p.SetSize(170, 20, false) },
		"shorter":   func(p *Pane) { p.SetSize(100, 14, false) },
		"one row":   func(p *Pane) { p.SetSize(100, 1, false) },
		"same size": func(p *Pane) { p.SetSize(100, 20, false) },
	}
	for name, change := range changes {
		p := show(t, file(t, "a", "", now.String()), settings(), 100, 20)
		p.Down(100)
		y := at(t, p, "line 101 ")
		change(p)
		// It moves only as far as it takes to have all of it in sight.
		if got := at(t, p, "line 101 "); got != y && y+p.heightOf(int(p.itemOf[p.cursor])) <= p.height {
			t.Errorf("%s: the cursor's line went from %d to %d", name, y, got)
		}
		// With the cursor out of sight, the first line stays the first.
		p = show(t, file(t, "a", "", now.String()), settings(), 100, 20)
		p.Scroll(p.tops[60])
		at(t, p, "line 61 ")
		change(p)
		if got := at(t, p, "line 61 "); got != 0 {
			t.Errorf("%s: the first line went to %d", name, got)
		}
	}
}

// TestShownBeforeSized has the file come before the size.
func TestShownBeforeSized(t *testing.T) {
	p := New(panetest.Mocha(t), settings())
	p.Show(file(t, "a", numbered(99, nil)+"x\n", numbered(99, nil)+"y\n"), Place{})
	p.Start()
	p.OpenFold()
	p.NextChange()
	p.SetSize(80, 10, false)
	wantMarked(t, p, "the first size", "100 - x")
}

func TestNoLines(t *testing.T) {
	for _, c := range []Content{{}, {Note: Binary(1, 2)}, file(t, "a", "", ""), {Diff: diff.Compare("a\n", "b\n"), Note: Failed(text.Code("no"))}} {
		p := show(t, c, settings(), 80, 10)
		p.Down(1)
		p.Page(1)
		p.HalfPage(-1)
		p.Start()
		p.End()
		p.Scroll(3)
		if p.NextChange() || p.PrevChange() || p.OpenFold() || p.CloseFold() == Went {
			t.Error("moved in a pane without lines")
		}
		if _, ok := p.Cursor(); ok {
			t.Error("the cursor is on a line")
		}
		screen(t, p)
	}
}

func TestLineNumbersGetRoom(t *testing.T) {
	p := show(t, file(t, "a", numbered(1200, nil), numbered(1200, map[int]string{999: "x\n"})), settings(), 80, 10)
	got := screen(t, p)
	for _, l := range got[1:4] {
		if want := " line "; strings.Index(l, want) != len("              ")-1 {
			t.Errorf("the code does not start in one column: %q", l)
		}
	}
	at(t, p, " 1000 1000   line 1000")
}

// TestDownAtTheEnd stays where it is in a tall line with nothing after it.
func TestDownAtTheEnd(t *testing.T) {
	tall := strings.Repeat("word ", 400) + "\n"
	p := show(t, file(t, "a", "", tall+"between\n"+tall), settings(), 60, 10)
	p.HalfPage(1)
	if p.within == 0 {
		t.Fatal("the first line is not gone through")
	}
	for _, d := range []int{-1, 1} {
		if d > 0 {
			p.End()
			p.HalfPage(-1)
		}
		top, within := p.top, p.within
		p.Down(d)
		if p.top != top || p.within != within {
			t.Errorf("Down(%d) went from %d to %d", d, top, p.top)
		}
		p.Scroll(-d * 30)
		p.Down(d)
		if at := p.tops[p.itemOf[p.cursor]] + p.within; p.within != within || at < p.top || at >= p.top+p.height {
			t.Errorf("Down(%d) after the wheel has row %d of the screen in sight, want %d", d, p.top, at)
		}
	}
}

// TestHeightAlone gives the pane another height, for which no line has to be
// broken again.
func TestHeightAlone(t *testing.T) {
	p := show(t, long(t), settings(), 80, 12)
	tops := &p.tops[0]
	p.SetSize(80, 30, false)
	if &p.tops[0] != tops {
		t.Error("another height laid the file out again")
	}
	p.SetSize(81, 30, false)
	if &p.tops[0] == tops {
		t.Error("another width did not")
	}
}
