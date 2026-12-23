package draw

import "slices"

// Point is a cell, from the top left corner of what was drawn.
type Point struct{ X, Y int }

// Place is a rectangle of the screen that can be pressed. Target says what
// that means, in a type of whoever drew it.
type Place struct {
	X, Y, W, H int
	Target     any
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
}

// At is what is pressed at column x and row y. Of places over each other it
// is the last, as what is drawn last is seen: a popup adds a place for all of
// itself, and then its buttons. Where there is none, Target is nil.
func (p Places) At(x, y int) Hit {
	for _, pl := range slices.Backward(p) {
		if x >= pl.X && x < pl.X+pl.W && y >= pl.Y && y < pl.Y+pl.H {
			return Hit{pl.Target, x - pl.X, y - pl.Y}
		}
	}
	return Hit{}
}
