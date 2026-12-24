package draw

// Sight is which rows of a list are in sight, and what keeps the chosen one among
// them. The zero value shows the list from its start.
//
// It knows neither how many rows there are nor how many there is room for, as
// both change with what the list is of: each call tells it.
type Sight struct {
	// Top is the first row in sight. Who sets it is to call Keep after that.
	Top int
	// free is set once the rows were moved by hand, so that nothing brings the
	// chosen one back until something is chosen again.
	free bool
}

// Bar is the scrollbar of a list of n rows with room for some.
func (s *Sight) Bar(n, room int) Bar { return Bar{Top: s.Top, Room: room, Total: n} }

// Keep keeps to the n rows there are, after any change of them or of the room.
// Row at is the chosen one: it is in sight after as little scrolling as can be,
// unless the rows were moved by hand, for which it reports false.
func (s *Sight) Keep(n, room, at int) bool { return s.KeepBoth(n, room, at, at) }

// KeepBoth is Keep for a row with a heading above it. Going up the heading comes
// in sight with it, and where there is no room for both, the row alone.
func (s *Sight) KeepBoth(n, room, head, at int) bool {
	b := s.Bar(n, room)
	s.Top = b.To(s.Top)
	if s.free || room <= 0 {
		return !s.free
	}
	b.Top = min(s.Top, head)
	s.Top = b.Reach(at)
	return true
}

// Move has the rows from top on in sight, wherever the chosen one is.
func (s *Sight) Move(n, room, top int) {
	s.free = true
	s.Top = s.Bar(n, room).To(top)
}

// Choose tells that something was chosen, so that the next Keep brings it in
// sight again.
func (s *Sight) Choose() { s.free = false }
