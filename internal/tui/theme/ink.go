package theme

import "image/color"

// readable is the contrast that text is to have on a ground mixed here. It
// is less than the 4.5 asked of web pages, which the themes do not reach
// themselves: they draw comments at 2.3 to 4 on their own background on
// purpose. At 2.5 a word can still be made out, and it is the most that the
// text color of every theme reaches on every ground.
const readable = 2.5

// on is ink as it is to be drawn on ground: itself when it can be read
// there, else moved toward the text color, and past it toward white or black,
// just until it can. It is not made clearer than the theme has it on its own
// background.
func (p palette) on(ground, ink color.RGBA) color.RGBA {
	floor := min(readable, contrast(ink, p.bg))
	end := black
	if isDark(ground) {
		end = white
	}
	const steps = 20
	for _, way := range [][2]color.RGBA{{ink, p.fg}, {p.fg, end}} {
		for i := range steps {
			if c := mix(way[0], way[1], float64(i)/steps); contrast(c, ground) >= floor {
				return c
			}
		}
	}
	return end
}

// inksOn are the inks for a ground. An ink that needs no change stays as
// shown has it, so the terminal's colors stay numbers.
func (p palette) inksOn(ground color.RGBA, shown Inks) Inks {
	fit := func(ink color.RGBA, shown color.Color) color.Color {
		if c := p.on(ground, ink); c != ink {
			return c
		}
		return shown
	}
	return meanings(
		fit(p.fg, shown.Text),
		fit(p.faint, shown.Faint),
		fit(p.red, shown.Deleted),
		fit(p.green, shown.Added),
		fit(p.yellow, shown.Modified),
		fit(p.blue, shown.Comment),
		fit(p.magenta, shown.Name),
		fit(p.cyan, shown.Fold),
		fit(p.frame, shown.Frame),
	)
}

// inverseOn is the color of text on a ground that is itself a text color:
// the background, or the text color where the ground is too near to it, as a
// yellow is to white.
func (p palette) inverseOn(ground color.RGBA) color.RGBA {
	if contrast(p.bg, ground) < readable && contrast(p.fg, ground) > contrast(p.bg, ground) {
		return p.fg
	}
	return p.bg
}
