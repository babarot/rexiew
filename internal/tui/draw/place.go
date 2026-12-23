package draw

import (
	"cmp"
	"slices"
)

// Point is a cell, from the top left corner of what was drawn.
type Point struct{ X, Y int }

// Place is a rectangle of the screen that can be pressed. Target says what
// that means, in a type of whoever drew it.
type Place struct {
	X, Y, W, H int
	Target     any
	// Small tells that the place is only as wide as its words, as that of a
	// button is and that of a row is not. See Reach.
	Small bool
}

// Places are what can be pressed, in the coordinates of what they were drawn
// in. The code that draws a thing adds its place in the same step, so a press
// cannot find anything but what is seen there.
type Places []Place

// Move is p where its drawing starts at column x and row y of a larger one.
func (p Places) Move(x, y int) Places {
	out := make(Places, len(p))
	for i, pl := range p {
		pl.X += x
		pl.Y += y
		out[i] = pl
	}
	return out
}

// Hit is a place that was pressed, and where in it.
type Hit struct {
	Target any
	X, Y   int
	// Grip is for a press that can go on as a drag. It is kept from one row the
	// mouse is in to the next.
	Grip *Grip
}

// At is what is pressed at column x and row y. Of places over each other it
// is the last, as what is drawn last is seen: a popup adds a place for all of
// itself, and then its buttons. Where there is none, Target is nil.
func (p Places) At(x, y int) Hit {
	for _, pl := range slices.Backward(p) {
		if x >= pl.X && x < pl.X+pl.W && y >= pl.Y && y < pl.Y+pl.H {
			return Hit{Target: pl.Target, X: x - pl.X, Y: y - pl.Y}
		}
	}
	return Hit{}
}

// Reach is places with the small ones wider, for a finger, which is wider than a
// cell: up to n blanks beside each count as it, in the lines they were drawn on.
// Of the blanks between two, each goes to the nearer one, and the one in the
// middle to the left. The dot that stands between two hints counts as blank.
// Anything else ends it, such as a word or a frame.
func (p Pen) Reach(lines []Line, places Places, n int) Places {
	out := slices.Clone(places)
	var small []*Place
	for i := range out {
		if pl := &out[i]; pl.Small && pl.W > 0 && pl.Y >= 0 && pl.Y < len(lines) {
			small = append(small, pl)
		}
	}
	slices.SortStableFunc(small, func(a, b *Place) int { return cmp.Or(a.Y-b.Y, a.X-b.X) })
	for len(small) > 0 {
		y, end := small[0].Y, 1
		for end < len(small) && small[end].Y == y {
			end++
		}
		p.reachInRow(lines[y], small[:end], n)
		small = small[end:]
	}
	return out
}

// reachInRow is Reach for the small places of one row, from left to right.
func (p Pen) reachInRow(l Line, row []*Place, n int) {
	blank := p.blanks(l)
	at := 0 // where the place before ends
	for i, pl := range row {
		left := 0
		for x := pl.X - 1; x >= at && x < len(blank) && blank[x]; x-- {
			left++
		}
		if i > 0 && left == pl.X-at {
			left /= 2 // the other half is of the one before
		}
		at = max(at, pl.X+pl.W)
		next := len(blank)
		if i+1 < len(row) {
			next = row[i+1].X
		}
		right := 0
		for x := at; x < min(next, len(blank)) && blank[x]; x++ {
			right++
		}
		if i+1 < len(row) && right == next-at {
			right -= right / 2
		}
		left, right = min(left, n), min(right, n)
		pl.X -= left
		pl.W += left + right
	}
}

// blanks tells for each cell of l whether nothing is seen there.
func (p Pen) blanks(l Line) []bool {
	out := make([]bool, 0, l.width)
	for _, r := range l.runs {
		s := r.Text.String()
		for i := 0; i < len(s); {
			n, cells := p.next(s[i:])
			is := s[i:i+n] == " " || s[i:i+n] == "·"
			for range cells {
				out = append(out, is)
			}
			i += n
		}
	}
	return out
}
