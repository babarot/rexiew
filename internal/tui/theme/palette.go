package theme

import "image/color"

// palette is what a theme is written as. Every other color is made from
// these.
type palette struct {
	name                                    string
	bg, fg, faint, border                   color.RGBA
	red, green, yellow, blue, magenta, cyan color.RGBA
	// frame is the color the theme gives to borders, apart from its blue,
	// which means a comment.
	frame color.RGBA
	// warm is the theme's orange, for the lines a comment is on. Its yellow
	// means modified.
	warm color.RGBA
}

// darkPalettes and lightPalettes are the built-in themes in the order to
// offer them. The two of a family are at the same place; nord has no light
// one, so it is last. terminal is made from the terminal's colors, and what
// is here stands in for those it does not tell.
func darkPalettes() []palette {
	return []palette{
		{
			name: "mocha",
			bg:   rgb("#1e1e2e"), fg: rgb("#cdd6f4"), faint: rgb("#6c7086"), border: rgb("#313244"),
			red: rgb("#f38ba8"), green: rgb("#a6e3a1"), yellow: rgb("#f9e2af"),
			blue: rgb("#89b4fa"), magenta: rgb("#cba6f7"), cyan: rgb("#94e2d5"),
			frame: rgb("#b4befe"), warm: rgb("#fab387"),
		},
		{
			name: "github-dark",
			bg:   rgb("#0d1117"), fg: rgb("#e6edf3"), faint: rgb("#6e7681"), border: rgb("#262c36"),
			red: rgb("#f85149"), green: rgb("#3fb950"), yellow: rgb("#d29922"),
			blue: rgb("#58a6ff"), magenta: rgb("#bc8cff"), cyan: rgb("#39c5cf"),
			frame: rgb("#c9d1d9"), warm: rgb("#db6d28"),
		},
		{
			name: "tokyonight",
			bg:   rgb("#1a1b26"), fg: rgb("#c0caf5"), faint: rgb("#565f89"), border: rgb("#292e42"),
			red: rgb("#f7768e"), green: rgb("#9ece6a"), yellow: rgb("#e0af68"),
			blue: rgb("#7aa2f7"), magenta: rgb("#bb9af7"), cyan: rgb("#73daca"),
			frame: rgb("#2ac3de"), warm: rgb("#ff9e64"),
		},
		{
			name: "gruvbox-dark",
			bg:   rgb("#282828"), fg: rgb("#ebdbb2"), faint: rgb("#7c6f64"), border: rgb("#3c3836"),
			red: rgb("#fb4934"), green: rgb("#b8bb26"), yellow: rgb("#fabd2f"),
			blue: rgb("#83a598"), magenta: rgb("#d3869b"), cyan: rgb("#8ec07c"),
			// Its orange is warm, so the frame is a gray near the text.
			frame: rgb("#a89984"), warm: rgb("#fe8019"),
		},
		{
			name: terminalName,
			bg:   rgb("#1d1f21"), fg: rgb("#c5c8c6"), faint: rgb("#666666"),
			red: rgb("#cc6666"), green: rgb("#b5bd68"), yellow: rgb("#f0c674"),
			blue: rgb("#81a2be"), magenta: rgb("#b294bb"), cyan: rgb("#8abeb7"),
		},
		{
			name: "nord",
			bg:   rgb("#2e3440"), fg: rgb("#eceff4"), faint: rgb("#616e88"), border: rgb("#3b4252"),
			red: rgb("#bf616a"), green: rgb("#a3be8c"), yellow: rgb("#ebcb8b"),
			blue: rgb("#81a1c1"), magenta: rgb("#b48ead"), cyan: rgb("#8fbcbb"),
			frame: rgb("#88c0d0"), warm: rgb("#d08770"),
		},
	}
}

func lightPalettes() []palette {
	return []palette{
		{
			name: "latte",
			bg:   rgb("#eff1f5"), fg: rgb("#4c4f69"), faint: rgb("#9ca0b0"), border: rgb("#ccd0da"),
			red: rgb("#d20f39"), green: rgb("#40a02b"), yellow: rgb("#df8e1d"),
			blue: rgb("#1e66f5"), magenta: rgb("#8839ef"), cyan: rgb("#179299"),
			frame: rgb("#7287fd"), warm: rgb("#fe640b"),
		},
		{
			name: "github-light",
			bg:   rgb("#ffffff"), fg: rgb("#1f2328"), faint: rgb("#8c959f"), border: rgb("#e6eaef"),
			red: rgb("#cf222e"), green: rgb("#1a7f37"), yellow: rgb("#9a6700"),
			blue: rgb("#0969da"), magenta: rgb("#8250df"), cyan: rgb("#1b7c83"),
			frame: rgb("#424a53"), warm: rgb("#bc4c00"),
		},
		{
			name: "tokyonight-day",
			bg:   rgb("#e1e2e7"), fg: rgb("#3760bf"), faint: rgb("#848cb5"), border: rgb("#c4c8da"),
			red: rgb("#f52a65"), green: rgb("#587539"), yellow: rgb("#8c6c3e"),
			blue: rgb("#2e7de9"), magenta: rgb("#9854f1"), cyan: rgb("#118c74"),
			frame: rgb("#188092"), warm: rgb("#b15c00"),
		},
		{
			name: "gruvbox-light",
			bg:   rgb("#fbf1c7"), fg: rgb("#3c3836"), faint: rgb("#a89984"), border: rgb("#ebdbb2"),
			red: rgb("#9d0006"), green: rgb("#79740e"), yellow: rgb("#b57614"),
			blue: rgb("#076678"), magenta: rgb("#8f3f71"), cyan: rgb("#427b58"),
			frame: rgb("#7c6f64"), warm: rgb("#d65d0e"),
		},
		{
			name: terminalName,
			bg:   rgb("#ffffff"), fg: rgb("#4d4d4c"), faint: rgb("#8e908c"),
			red: rgb("#c82829"), green: rgb("#718c00"), yellow: rgb("#eab700"),
			blue: rgb("#4271ae"), magenta: rgb("#8959a8"), cyan: rgb("#3e999f"),
		},
	}
}
