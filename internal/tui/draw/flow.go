package draw

// Piece is a part of a sentence that is not broken where it fits in a row.
// Apart is what stands between it and the piece before it in the same row.
type Piece struct{ Apart, Run Run }

// Flow puts pieces in rows of at most w cells. A piece that is wider than a row
// is broken between its words, so nothing is cut.
func (p Pen) Flow(w int, pieces ...Piece) []Line {
	var rows []Line
	for _, piece := range pieces {
		if piece.Run.Text.String() == "" {
			continue
		}
		if n := len(rows) - 1; n >= 0 {
			if l := Join(rows[n], p.Line(piece.Apart, piece.Run)); l.Width() <= w {
				rows[n] = l
				continue
			}
		}
		for _, t := range p.WrapWords(piece.Run.Text, max(w, 1)) {
			rows = append(rows, p.Line(Run{t, piece.Run.Style}))
		}
	}
	return rows
}
