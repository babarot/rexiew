// Package theme holds the built-in themes, and gives every color by what it
// means: added, deleted, the lines a comment is on. The drawing code asks for
// a meaning and never for a hue.
//
// A theme is a dozen colors, and the rest are mixed from them, such as the
// ground of an added line from the background and the green. A color that is
// easy to read on the background may not be on such a ground, so text colors
// are not given alone but as a Surface: a ground, and the text colors as they
// are to be drawn on it.
package theme

import (
	"fmt"
	"image/color"
	"slices"

	"github.com/charmbracelet/x/ansi"
)

// Inks are the text colors on one ground, by meaning. In the lines of a
// diff a color has one meaning only; in the rest of the screen Name, Heading
// and Frame also set titles and labels apart. A nil color is the terminal's
// own.
type Inks struct {
	Text color.Color
	// Faint is for what matters less: numbers of unchanged lines, hints,
	// titles of a pane without the focus. What lies behind a popup is drawn
	// in it alone.
	Faint color.Color

	Added   color.Color // added lines, and their count
	Deleted color.Color // deleted lines, their count, and what found nothing
	// Modified is for a file with changes, a rewritten block of Markdown, a
	// setting not saved and a stale comment.
	Modified color.Color
	// Comment counts comments and marks what acts on them. The text of one
	// is in Text.
	Comment color.Color
	Fold    color.Color // the line that stands for folded ones

	Name    color.Color // the name of the file shown, headings of Markdown
	Heading color.Color // titles, names that can be pressed, notices
	Frame   color.Color // the frame with the focus, the title of a popup, the mark of a chosen row

	Code Code
}

// Code are the colors of syntax. What has none here is drawn in Text.
type Code struct {
	Keyword, Type, Constant, Function color.Color
	// Comment is a comment in the code, drawn in italics.
	Comment color.Color
}

// Surface is a ground that text of any meaning can stand on. A nil Ground
// is the terminal's own background: draw none.
type Surface struct {
	Ground color.Color
	Inks
}

// Fill is a ground with the one color for the text on it.
type Fill struct{ Ground, Text color.Color }

// LineKind is what a line of the diff is, for its ground.
type LineKind uint8

const (
	LineSame LineKind = iota
	LineAdded
	LineDeleted
	LineFold
	// LineMissing is the empty side of a pair in the split view.
	LineMissing
	// LineRange is a line that is selected, or that a comment is on. Its
	// ground takes the place of the line's own, so that a range looks the
	// same over all kinds of line.
	LineRange
	lineKinds
)

// Theme is every color of the screen.
type Theme struct {
	Name string
	Dark bool

	// Plain is the screen itself. Its Ground is nil unless the theme is for
	// the other kind of background than the terminal has; then the whole
	// screen is to be painted with it.
	Plain Surface
	// Selected is the chosen row of a list, the name of the current tab,
	// and a button that is not the main one.
	Selected Surface
	Bar      Surface // the line to type a search in

	Match       Fill // text that was searched for
	MatchCursor Fill // the same, on the cursor's line
	Chosen      Fill // text in a field that what is typed takes the place of
	Button      Fill // a button in the diff, such as + comment
	ButtonMain  Fill // the main button of a popup
	ButtonFaint Fill // a button that drops something
	Title       Fill // the first heading of rendered Markdown
	CodeSpan    Fill // `code` in rendered Markdown

	// Range is for the lines around a comment being written and beside its
	// range, RangeSaved for those of a saved one.
	Range, RangeSaved color.Color
	// Border is for the frame of a pane without the focus and for rules.
	Border color.Color
	// Thumb, Track and Arrow are the scrollbar. An arrow at its end is
	// in Faint.
	Thumb, Track, Arrow color.Color

	lines [lineKinds][2]lineSurfaces // without and with the cursor

	// back and front are the colors of the background and of the text as they
	// are, also where they are left to the terminal, to mix others with.
	back, front color.RGBA
}

type lineSurfaces struct{ line, word Surface }

// Line is the surface of a line of the diff, and that of its words that
// changed. The cursor's line has a band over its ground, but for a range:
// there the mark at the left tells where the cursor is.
func (t *Theme) Line(k LineKind, cursor bool) (line, word Surface) {
	s := t.lines[k][0]
	if cursor {
		s = t.lines[k][1]
	}
	return s.line, s.word
}

// Terminal is what the terminal told of its colors. What it did not tell,
// or not yet, is nil or false.
type Terminal struct {
	// SchemeKnown tells that the terminal said whether it is dark, and
	// SchemeDark what it said.
	SchemeKnown, SchemeDark bool
	Background, Foreground  color.Color
	ANSI                    [16]color.Color
}

// Dark reports whether the terminal is dark: by what it said, else by its
// background. One that tells neither is taken as dark, as most are.
func (t Terminal) Dark() bool {
	switch {
	case t.SchemeKnown:
		return t.SchemeDark
	case t.Background != nil:
		return isDark(opaque(t.Background))
	}
	return true
}

// told reports whether Dark is more than a guess.
func (t Terminal) told() bool { return t.SchemeKnown || t.Background != nil }

// The modes of Choose.
const (
	Auto  = "auto"
	Light = "light"
	Dark  = "dark"
)

const terminalName = "terminal"

// LightNames are the themes for a light background, in the order to offer
// them.
func LightNames() []string { return names(lightPalettes()) }

// DarkNames are the themes for a dark background. A theme and the one at the
// same place in LightNames are of one family.
func DarkNames() []string { return names(darkPalettes()) }

func names(ps []palette) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.name
	}
	return out
}

// Choose makes the theme to draw with: the one named light or the one named
// dark, by the mode, and in Auto by the terminal. It asks the terminal
// nothing. Choose again when an answer comes or changes.
//
// The theme called terminal has the terminal's own colors. It follows what
// the terminal said it is even against the mode, since those colors can be
// read on its own background only.
func Choose(mode, light, dark string, t Terminal) (Theme, error) {
	onDark := t.Dark()
	switch mode {
	case Auto:
	case Light:
		onDark = false
	case Dark:
		onDark = true
	default:
		return Theme{}, fmt.Errorf("no theme mode is called %q", mode)
	}
	name, side := light, "light"
	if onDark {
		name, side = dark, "dark"
	}
	if name == terminalName && t.told() {
		onDark = t.Dark()
	}
	ps := lightPalettes()
	if onDark {
		ps = darkPalettes()
	}
	i := slices.IndexFunc(ps, func(p palette) bool { return p.name == name })
	if i < 0 {
		return Theme{}, fmt.Errorf("no %s theme is called %q", side, name)
	}
	if name == terminalName {
		return terminalTheme(ps[i], onDark, t), nil
	}
	p := ps[i]
	var ground color.Color
	if onDark != t.Dark() {
		ground = p.bg
	}
	return build(p, onDark, Surface{ground, p.inks()}), nil
}

// inks are the text colors as the palette has them.
func (p palette) inks() Inks {
	return meanings(p.fg, p.faint, p.red, p.green, p.yellow, p.blue, p.magenta, p.cyan, p.frame)
}

// meanings is where each color gets what it means.
func meanings(fg, faint, red, green, yellow, blue, magenta, cyan, frame color.Color) Inks {
	return Inks{
		Text: fg, Faint: faint,
		Added: green, Deleted: red, Modified: yellow, Comment: blue, Fold: cyan,
		Name: magenta, Heading: blue, Frame: frame,
		Code: Code{Keyword: magenta, Type: cyan, Constant: yellow, Function: blue, Comment: faint},
	}
}

// terminalTheme is the terminal's own colors. Text and lines are given by
// their number, or as nil for the terminal's text color, so that the terminal
// draws them as everywhere else. A ground is mixed, which takes the real
// colors: those the terminal told, and p for the others.
func terminalTheme(p palette, dark bool, t Terminal) Theme {
	for i, c := range map[int]*color.RGBA{
		1: &p.red, 2: &p.green, 3: &p.yellow, 4: &p.blue, 5: &p.magenta, 6: &p.cyan, 8: &p.faint,
	} {
		if t.ANSI[i] != nil {
			*c = opaque(t.ANSI[i])
		}
	}
	// Terminals that keep their background to themselves tell the sixteen
	// colors, and their first and last are most often near it.
	bg, fg := t.ANSI[0], t.ANSI[7]
	if !dark {
		bg, fg = t.ANSI[15], t.ANSI[0]
	}
	for _, c := range []struct {
		to   *color.RGBA
		from []color.Color
	}{{&p.bg, []color.Color{t.Background, bg}}, {&p.fg, []color.Color{t.Foreground, fg}}} {
		if i := slices.IndexFunc(c.from, func(c color.Color) bool { return c != nil }); i >= 0 {
			*c.to = opaque(c.from[i])
		}
	}

	var faint color.Color = ansi.BrightBlack
	if contrast(p.faint, p.bg) < readable {
		// Some themes make it nearly their background.
		p.faint = mix(p.fg, p.bg, 0.5)
		faint = p.faint
	}
	// None of the sixteen is orange, or a line fainter than faint text.
	p.warm = mix(p.red, p.yellow, 0.5)
	p.border = mix(p.bg, p.fg, 0.2)
	p.frame = p.fg
	return build(p, dark, Surface{nil, meanings(nil, faint, ansi.Red, ansi.Green, ansi.Yellow,
		ansi.Blue, ansi.Magenta, ansi.Cyan, nil)})
}

// build makes a theme of p. plain is the screen itself, with p's inks as they
// are to be given out: for the terminal's own colors, by number.
func build(p palette, dark bool, plain Surface) Theme {
	// lift is away from the background, to set a ground apart from it
	// without a hue. The light themes take less of a color, which shows
	// more on white.
	lift := white
	pick := func(onDark, _ float64) float64 { return onDark }
	if !dark {
		lift = black
		pick = func(_, onLight float64) float64 { return onLight }
	}
	raised := func(t float64) color.RGBA { return mix(p.bg, lift, t) }
	tinted := func(c color.RGBA, onDark, onLight float64) color.RGBA {
		return mix(p.bg, c, pick(onDark, onLight))
	}
	surface := func(ground color.RGBA) Surface { return Surface{ground, p.inksOn(ground, plain.Inks)} }
	inverse := func(ink color.RGBA, shown color.Color) Fill { return Fill{shown, p.inverseOn(ink)} }

	selected := surface(raised(0.13))
	match := surface(tinted(p.yellow, 0.4, 0.4))
	button := surface(tinted(p.blue, 0.18, 0.18))
	buttonFaint := surface(tinted(p.faint, 0.18, 0.18))
	codeSpan := surface(raised(0.12))
	t := Theme{
		Name: p.name, Dark: dark,
		Plain:       plain,
		Selected:    selected,
		Bar:         surface(raised(0.09)),
		Match:       Fill{match.Ground, match.Text},
		MatchCursor: inverse(p.yellow, plain.Modified),
		Chosen:      Fill{p.fg, p.inverseOn(p.fg)},
		Button:      Fill{button.Ground, button.Comment},
		ButtonMain:  inverse(p.blue, plain.Comment),
		ButtonFaint: Fill{buttonFaint.Ground, buttonFaint.Faint},
		Title:       inverse(p.magenta, plain.Name),
		CodeSpan:    Fill{codeSpan.Ground, codeSpan.Deleted},
		Range:       p.warm,
		RangeSaved:  tinted(p.warm, 0.55, 0.6),
		Border:      p.border,
		Thumb:       plain.Faint,
		Track:       p.border,
		Arrow:       mix(p.faint, p.fg, 0.5),
		back:        p.bg,
		front:       p.fg,
	}

	grounds := [lineKinds]struct{ line, word color.RGBA }{
		LineSame:    {p.bg, p.bg},
		LineAdded:   {tinted(p.green, 0.16, 0.12), tinted(p.green, 0.36, 0.28)},
		LineDeleted: {tinted(p.red, 0.16, 0.12), tinted(p.red, 0.36, 0.28)},
		LineFold:    {raised(0.05), raised(0.05)},
		LineMissing: {raised(0.035), raised(0.035)},
		LineRange:   {tinted(p.warm, 0.26, 0.27), tinted(p.warm, 0.26, 0.27)},
	}
	for k, g := range grounds {
		t.lines[k][0] = lineSurfaces{surface(g.line), surface(g.word)}
		if LineKind(k) != LineRange {
			g.line, g.word = mix(g.line, lift, 0.10), mix(g.word, lift, 0.10)
		}
		t.lines[k][1] = lineSurfaces{surface(g.line), surface(g.word)}
	}
	t.lines[LineSame][0] = lineSurfaces{plain, plain}
	return t
}
