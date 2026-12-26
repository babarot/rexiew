package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/tui/theme"
)

const (
	// askScheme asks whether the terminal is dark, and to be told when that
	// changes. Bubble Tea does neither, so stopListening is for us to send.
	askScheme     = ansi.SetModeLightDark + ansi.RequestLightDarkReport
	stopListening = ansi.ResetModeLightDark

	// ownColors is the theme made of the terminal's own colors. Only for it
	// does the terminal have to tell them all.
	ownColors = "terminal"
)

// askTerminal asks the terminal for its colors. The screen does not wait for
// them: it is drawn with what is known, and again when an answer comes.
//
// The background is asked for last. A terminal answers in order, and Bubble
// Tea takes in the answers up to that one even when the program ends first, so
// none is left for the shell.
func (m *model) askTerminal() tea.Cmd {
	cmds := []tea.Cmd{tea.Raw(askScheme)}
	if m.theme.Name == ownColors {
		var b strings.Builder
		for i := range len(m.terminal.ANSI) {
			fmt.Fprintf(&b, "\x1b]4;%d;?\x07", i)
		}
		cmds = append(cmds, tea.Raw(b.String()), tea.RequestForegroundColor)
	}
	return tea.Sequence(append(cmds, tea.RequestBackgroundColor)...)
}

// onScheme takes in that the terminal is dark, or light. When it changed, its
// other colors did too.
func (m *model) onScheme(dark bool) tea.Cmd {
	changed := m.terminal.SchemeKnown && m.terminal.SchemeDark != dark
	m.terminal.SchemeKnown, m.terminal.SchemeDark = true, dark
	cmd := m.retheme()
	if changed && cmd == nil {
		cmd = m.askTerminal()
	}
	return cmd
}

// onOSC takes in one of the 16 colors.
func (m *model) onOSC(answer string) tea.Cmd {
	s, ok := strings.CutPrefix(answer, "\x1b]4;")
	if !ok {
		return nil
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "\x07"), "\x1b\\")
	number, spec, _ := strings.Cut(s, ";")
	i, err := strconv.Atoi(number)
	c := ansi.XParseColor(spec)
	if err != nil || i < 0 || i >= len(m.terminal.ANSI) || c == nil {
		return nil
	}
	m.terminal.ANSI[i] = c
	return m.retheme()
}

func (m *model) chooseTheme() (*theme.Theme, error) {
	s := m.settings.Theme
	t, err := theme.Choose(s.Mode, s.Light, s.Dark, m.terminal)
	return &t, err
}

// retheme draws with what is known of the terminal now. When that brings the
// theme with the terminal's own colors, they are asked for.
func (m *model) retheme() tea.Cmd {
	t, err := m.chooseTheme()
	if err != nil { // the names were checked at the start
		return nil
	}
	was := m.theme.Name
	m.theme = t
	for _, s := range m.sheets() {
		s.diff.SetTheme(t)
	}
	m.pr.pane.SetTheme(t)
	m.pr.blank.SetTheme(t)
	for _, l := range m.lists() {
		l.SetTheme(t)
	}
	switch over := m.over.(type) {
	case *keysPopup:
		over.help.SetTheme(t)
	case *notesPopup:
		over.pane.SetTheme(t)
	case *searchPopup:
		over.preview.pane.SetTheme(t)
	}
	if t.Name == ownColors && was != ownColors {
		return m.askTerminal()
	}
	return nil
}
