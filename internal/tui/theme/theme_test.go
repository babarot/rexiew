package theme

import (
	"fmt"
	"image/color"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/config"
)

// TestNamesAreTheSettings keeps the values the config file takes and the
// themes that exist the same, in the same order.
func TestNamesAreTheSettings(t *testing.T) {
	if got, want := LightNames(), config.LightThemes(); !slices.Equal(got, want) {
		t.Errorf("light themes = %v, the settings have %v", got, want)
	}
	if got, want := DarkNames(), config.DarkThemes(); !slices.Equal(got, want) {
		t.Errorf("dark themes = %v, the settings have %v", got, want)
	}
	for _, mode := range []string{config.ModeAuto, config.ModeLight, config.ModeDark} {
		for _, light := range config.LightThemes() {
			for _, dark := range config.DarkThemes() {
				if _, err := Choose(mode, light, dark, Terminal{}); err != nil {
					t.Error(err)
				}
			}
		}
	}
	def := config.Default().Theme
	if _, err := Choose(def.Mode, def.Light, def.Dark, Terminal{}); err != nil {
		t.Error(err)
	}
}

func TestChooseUnknown(t *testing.T) {
	for _, tt := range [][3]string{{"dim", "latte", "mocha"}, {"light", "mocha", "mocha"}, {"dark", "latte", "latte"}} {
		if th, err := Choose(tt[0], tt[1], tt[2], Terminal{}); err == nil {
			t.Errorf("Choose(%q) = %s, want an error", tt, th.Name)
		}
	}
}

func TestChooseSide(t *testing.T) {
	saysDark, saysLight := Terminal{SchemeKnown: true, SchemeDark: true}, Terminal{SchemeKnown: true}
	tests := []struct {
		name    string
		mode    string
		term    Terminal
		want    string
		painted bool
	}{
		{"auto, no answer", Auto, Terminal{}, "mocha", false},
		{"auto, says dark", Auto, saysDark, "mocha", false},
		{"auto, says light", Auto, saysLight, "latte", false},
		{"auto, dark background", Auto, Terminal{Background: rgb("#002b36")}, "mocha", false},
		{"auto, light background", Auto, Terminal{Background: rgb("#fdf6e3")}, "latte", false},
		{"auto, what it says goes before its background", Auto, Terminal{SchemeKnown: true, SchemeDark: true, Background: white}, "mocha", false},
		{"light on light", Light, saysLight, "latte", false},
		{"light on dark", Light, saysDark, "latte", true},
		{"light on no answer", Light, Terminal{}, "latte", true},
		{"dark on dark", Dark, saysDark, "mocha", false},
		{"dark on light", Dark, saysLight, "mocha", true},
		{"dark on no answer", Dark, Terminal{}, "mocha", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			th := choose(t, tt.mode, "latte", "mocha", tt.term)
			if th.Name != tt.want || th.Dark != (tt.want == "mocha") {
				t.Errorf("chose %s, dark %t; want %s", th.Name, th.Dark, tt.want)
			}
			if painted := th.Plain.Ground != nil; painted != tt.painted {
				t.Errorf("paints the background: %t, want %t", painted, tt.painted)
			}
			if line, _ := th.Line(LineSame, false); line != th.Plain {
				t.Error("an unchanged line is not on the plain surface")
			}
		})
	}
}

func choose(t *testing.T, mode, light, dark string, term Terminal) Theme {
	t.Helper()
	th, err := Choose(mode, light, dark, term)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// TestColors has the colors of one theme for each side as they were chosen,
// so that a change to how they are mixed is seen.
func TestColors(t *testing.T) {
	hex := func(c color.Color) string {
		if c == nil {
			return "none"
		}
		v := opaque(c)
		return fmt.Sprintf("#%02x%02x%02x", v.R, v.G, v.B)
	}
	for _, tt := range []struct {
		mode string
		want []string
	}{
		{Dark, []string{"none", "#343e40", "#4f6557", "#402f42", "#6b455a", "#292938", "#262635", "#574545", "#353543", "#485153",
			"#3b3b49", "#fab387", "#97705f", "#313244", "#6c7086", "#9da3bd"}},
		{Light, []string{"none", "#dae7dd", "#bedabc", "#ecd6de", "#e7b2c0", "#e3e5e9", "#e7e9ec", "#f3cbb6", "#d7d9dd", "#c4d0c7",
			"#d0d2d5", "#fe640b", "#f89c69", "#ccd0da", "#9ca0b0", "#74788d"}},
	} {
		th := choose(t, tt.mode, "latte", "mocha", Terminal{SchemeKnown: true, SchemeDark: tt.mode == Dark})
		ground := func(k LineKind, cursor, word bool) string {
			l, w := th.Line(k, cursor)
			if word {
				return hex(w.Ground)
			}
			return hex(l.Ground)
		}
		got := []string{
			hex(th.Plain.Ground),
			ground(LineAdded, false, false), ground(LineAdded, false, true),
			ground(LineDeleted, false, false), ground(LineDeleted, false, true),
			ground(LineFold, false, false), ground(LineMissing, false, false), ground(LineRange, false, false),
			ground(LineSame, true, false), ground(LineAdded, true, false),
			hex(th.Selected.Ground), hex(th.Range), hex(th.RangeSaved), hex(th.Border), hex(th.Thumb), hex(th.Arrow),
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s:\n got %q\nwant %q", th.Name, got, tt.want)
		}
	}
}

func TestRangeGround(t *testing.T) {
	for _, th := range builtIn(t) {
		line, word := th.Line(LineRange, false)
		curLine, curWord := th.Line(LineRange, true)
		if line != word || line != curLine || line != curWord {
			t.Errorf("%s: a range has more than one ground", th.Name)
		}
		for _, k := range []LineKind{LineAdded, LineDeleted} {
			other, _ := th.Line(k, false)
			if d := distance(line.Ground, other.Ground); d < 20 {
				t.Errorf("%s: the ground of a range is %.0f from that of a changed line, kind %d", th.Name, d, k)
			}
		}
		// The two say different things when a range is in the pane with the
		// focus.
		if frame := th.Plain.Frame; frame != nil {
			if d := distance(th.Range, frame); d < 100 {
				t.Errorf("%s: the frame is %.0f from the color of a range", th.Name, d)
			}
		}
		if d := distance(th.Range, th.RangeSaved); d < 50 {
			t.Errorf("%s: a saved range is %.0f from one being written", th.Name, d)
		}
	}
}

func distance(a, b color.Color) float64 {
	x, y := opaque(a), opaque(b)
	sq := func(p, q uint8) float64 { d := float64(p) - float64(q); return d * d }
	return math.Sqrt(sq(x.R, y.R) + sq(x.G, y.G) + sq(x.B, y.B))
}

func builtIn(t *testing.T) []Theme {
	t.Helper()
	var out []Theme
	for _, name := range LightNames() {
		out = append(out, choose(t, Light, name, "mocha", Terminal{SchemeKnown: true}))
	}
	for _, name := range DarkNames() {
		out = append(out, choose(t, Dark, "latte", name, Terminal{SchemeKnown: true, SchemeDark: true}))
	}
	return out
}

// realColors are the colors a terminal draws for those given by number or as
// nil, and its background.
type realColors struct {
	bg, fg color.RGBA
	ansi   [16]color.RGBA
}

func (r realColors) of(c color.Color, none color.RGBA) color.RGBA {
	switch c := c.(type) {
	case nil:
		return none
	case ansi.BasicColor:
		return r.ansi[c]
	}
	return opaque(c)
}

// inks are the text colors of s by their names.
func inks(s Surface) map[string]color.Color {
	out := map[string]color.Color{}
	var walk func(prefix string, v reflect.Value)
	walk = func(prefix string, v reflect.Value) {
		for i := range v.NumField() {
			name, f := prefix+v.Type().Field(i).Name, v.Field(i)
			if f.Kind() == reflect.Struct {
				walk(name+".", f)
				continue
			}
			c, _ := reflect.TypeAssert[color.Color](f)
			out[name] = c
		}
	}
	walk("", reflect.ValueOf(s.Inks))
	return out
}

func surfaces(th Theme) map[string]Surface {
	out := map[string]Surface{"Selected": th.Selected, "Bar": th.Bar}
	for k := range lineKinds {
		for _, cursor := range []bool{false, true} {
			line, word := th.Line(k, cursor)
			out[fmt.Sprintf("line %d, cursor %t", k, cursor)] = line
			out[fmt.Sprintf("words of line %d, cursor %t", k, cursor)] = word
		}
	}
	return out
}

func fills(th Theme) map[string]Fill {
	return map[string]Fill{
		"Match": th.Match, "MatchCursor": th.MatchCursor, "Button": th.Button, "ButtonMain": th.ButtonMain,
		"ButtonFaint": th.ButtonFaint, "Title": th.Title, "CodeSpan": th.CodeSpan,
	}
}

// checkReadable checks every text color on every ground it can stand on: it
// has the contrast of readable, or what it has on the theme's own background
// if that is less.
func checkReadable(t *testing.T, th Theme, r realColors) {
	t.Helper()
	const rounding = 0.001
	bg := r.of(th.Plain.Ground, r.bg)
	own := inks(th.Plain)
	for on, s := range surfaces(th) {
		for name, ink := range inks(s) {
			floor := min(readable, contrast(r.of(own[name], r.fg), bg)) - rounding
			if c := contrast(r.of(ink, r.fg), r.of(s.Ground, bg)); c < floor {
				t.Errorf("%s: %s on %s has a contrast of %.2f, want %.2f", th.Name, name, on, c, floor)
			}
		}
	}
	for on, f := range fills(th) {
		// The least that any ink has on the background of its own theme.
		if c := contrast(r.of(f.Text, r.fg), r.of(f.Ground, bg)); c < 1.85 {
			t.Errorf("%s: the text of %s has a contrast of %.2f", th.Name, on, c)
		}
	}
}

func TestReadable(t *testing.T) {
	for _, th := range builtIn(t) {
		p := paletteOf(th)
		r := realColors{bg: p.bg, fg: p.fg, ansi: [16]color.RGBA{
			1: p.red, 2: p.green, 3: p.yellow, 4: p.blue, 5: p.magenta, 6: p.cyan, 8: p.faint,
		}}
		checkReadable(t, th, r)

		// The text itself has to do better: 4.5 on the background, and 3 on
		// a whole line, which is what is asked of large text.
		text := r.of(th.Plain.Text, r.fg)
		if c := contrast(text, p.bg); c < 4.5 {
			t.Errorf("%s: text has a contrast of %.2f on the background", th.Name, c)
		}
		for k := range lineKinds {
			line, _ := th.Line(k, true)
			if c := contrast(text, r.of(line.Ground, r.bg)); c < 3 {
				t.Errorf("%s: text has a contrast of %.2f on line %d with the cursor", th.Name, c, k)
			}
		}
	}
}

func paletteOf(th Theme) palette {
	ps := lightPalettes()
	if th.Dark {
		ps = darkPalettes()
	}
	return ps[slices.IndexFunc(ps, func(p palette) bool { return p.name == th.Name })]
}

// TestTerminalByNumber checks that the terminal's own colors are left to it
// where nothing has to be mixed.
func TestTerminalByNumber(t *testing.T) {
	th := choose(t, Auto, "latte", terminalName, Terminal{})
	want := Inks{
		Text: nil, Faint: ansi.BrightBlack, Added: ansi.Green, Deleted: ansi.Red, Modified: ansi.Yellow,
		Comment: ansi.Blue, Fold: ansi.Cyan, Name: ansi.Magenta, Heading: ansi.Blue, Frame: nil,
		Code: Code{ansi.Magenta, ansi.Cyan, ansi.Yellow, ansi.Blue, ansi.BrightBlack},
	}
	if th.Plain != (Surface{nil, want}) {
		t.Errorf("plain = %v", th.Plain)
	}
	if line, _ := th.Line(LineAdded, false); line.Added != ansi.Green || line.Text != nil {
		t.Errorf("on an added line, green is %v and text %v", line.Added, line.Text)
	}
}

// Palettes that terminals are really set to. In Solarized, bright black is
// all but the background, and the text has little contrast to begin with.
func terminals() map[string]Terminal {
	make16 := func(hex ...string) (out [16]color.Color) {
		for i, h := range hex {
			out[i] = rgb(h)
		}
		return out
	}
	solarized := make16("#073642", "#dc322f", "#859900", "#b58900", "#268bd2", "#d33682", "#2aa198", "#eee8d5",
		"#002b36", "#cb4b16", "#586e75", "#657b83", "#839496", "#6c71c4", "#93a1a1", "#fdf6e3")
	xterm := make16("#000000", "#cd0000", "#00cd00", "#cdcd00", "#0000ee", "#cd00cd", "#00cdcd", "#e5e5e5",
		"#7f7f7f", "#ff0000", "#00ff00", "#ffff00", "#5c5cff", "#ff00ff", "#00ffff", "#ffffff")
	return map[string]Terminal{
		"solarized dark":           {Background: rgb("#002b36"), Foreground: rgb("#839496"), ANSI: solarized},
		"solarized light":          {Background: rgb("#fdf6e3"), Foreground: rgb("#657b83"), ANSI: solarized},
		"xterm dark":               {Background: black, Foreground: rgb("#e5e5e5"), ANSI: xterm},
		"xterm light":              {Background: white, Foreground: black, ANSI: xterm},
		"only the sixteen colors":  {SchemeKnown: true, SchemeDark: true, ANSI: xterm},
		"only the sixteen, light":  {SchemeKnown: true, ANSI: xterm},
		"only that it is light":    {SchemeKnown: true},
		"only the background":      {Background: rgb("#300a24")},
		"text and background same": {Background: black, Foreground: black},
	}
}

func TestTerminalTheme(t *testing.T) {
	for name, term := range terminals() {
		t.Run(name, func(t *testing.T) {
			// Both modes give the side the terminal is on: its colors cannot
			// be read on the other.
			th := choose(t, Light, terminalName, terminalName, term)
			if other := choose(t, Dark, terminalName, terminalName, term); !reflect.DeepEqual(th, other) {
				t.Error("the mode changes the terminal's own colors")
			}
			if th.Dark != term.Dark() || th.Plain.Ground != nil {
				t.Errorf("dark = %t, background %v", th.Dark, th.Plain.Ground)
			}

			p := paletteOf(th)
			r := realColors{bg: p.bg, fg: p.fg, ansi: [16]color.RGBA{
				1: p.red, 2: p.green, 3: p.yellow, 4: p.blue, 5: p.magenta, 6: p.cyan, 8: p.faint,
			}}
			for i, c := range term.ANSI {
				if c != nil {
					r.ansi[i] = opaque(c)
				}
			}
			bg, fg := term.ANSI[0], term.ANSI[7]
			if !th.Dark {
				bg, fg = term.ANSI[15], term.ANSI[0]
			}
			for _, c := range []color.Color{bg, term.Background} {
				if c != nil {
					r.bg = opaque(c)
				}
			}
			for _, c := range []color.Color{fg, term.Foreground} {
				if c != nil {
					r.fg = opaque(c)
				}
			}
			if r.bg == r.fg {
				return // nothing can be read, and nothing broke
			}
			checkReadable(t, th, r)
		})
	}
}

func TestMix(t *testing.T) {
	a, b := rgb("#1e1e2e"), rgb("#a6e3a1")
	for _, tt := range []struct {
		share float64
		want  color.RGBA
	}{{0, a}, {1, b}, {0.16, rgb("#343e40")}} {
		if got := mix(a, b, tt.share); got != tt.want {
			t.Errorf("mix(%.2f) = %v, want %v", tt.share, got, tt.want)
		}
	}
	if c := contrast(white, black); math.Abs(c-21) > 0.01 {
		t.Errorf("black on white has a contrast of %.2f, want 21", c)
	}
}

// TestLabel can read every label in every theme, whatever color the forge gives
// it, and tell its ground from the background when the color itself can be told.
func TestLabel(t *testing.T) {
	themes := builtIn(t)
	for name, term := range terminals() {
		for _, mode := range []string{Light, Dark} {
			th := choose(t, mode, terminalName, terminalName, term)
			th.Name = name + ", " + mode
			themes = append(themes, th)
		}
	}
	var colors []color.RGBA
	for r := 0; r < 256; r += 51 {
		for g := 0; g < 256; g += 51 {
			for b := 0; b < 256; b += 51 {
				colors = append(colors, color.RGBA{uint8(r), uint8(g), uint8(b), 0xff})
			}
		}
	}
	for i := range themes {
		th := &themes[i]
		for _, c := range append(colors, color.RGBA{}) {
			f := th.Label(c)
			ground, ink := opaque(f.Ground), opaque(f.Text)
			if got := contrast(ink, ground); got < 4.5 {
				t.Errorf("%s: a label of %v has a contrast of %.2f", th.Name, c, got)
			}
			if c.A > 0 && distance(c, th.back) > 100 && distance(ground, th.back) < 25 {
				t.Errorf("%s: the ground of a label of %v is not to be told from the background", th.Name, c)
			}
		}
		none := opaque(th.Label(color.RGBA{}).Ground)
		if none == th.back {
			t.Errorf("%s: a label without a color has no ground", th.Name)
		}
		if a, b := th.Label(rgb("#d73a4a")), th.Label(rgb("#0e8a16")); distance(a.Ground, b.Ground) < 30 {
			t.Errorf("%s: a red label looks like a green one", th.Name)
		}
	}
}
