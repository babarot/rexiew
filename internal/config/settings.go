package config

import (
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/tui/keymap"
)

// Settings are what the config file sets, each at its default when the file
// leaves it out.
type Settings struct {
	Theme    Theme
	Diff     Diff
	Panes    Panes
	FileList FileList
	PRInfo   PRInfo
	Start    Start
	Agent    Agent
	Open     Open
	Forge    Forge
	Release  Release
	Keys     keymap.Map
}

// Theme is which colors to draw with.
type Theme struct {
	Mode string // ModeAuto, ModeLight or ModeDark
	// Light and Dark are the themes for the two, among LightThemes and
	// DarkThemes.
	Light, Dark string
}

// The values of theme.mode.
const (
	ModeAuto  = "auto"
	ModeLight = "light"
	ModeDark  = "dark"
)

// LightThemes and DarkThemes are the names of the built-in themes. terminal
// is on both sides: it is the terminal's own colors.
func LightThemes() []string {
	return []string{"latte", "github-light", "tokyonight-day", "gruvbox-light", "terminal"}
}

// DarkThemes are the dark side of LightThemes.
func DarkThemes() []string {
	return []string{"mocha", "github-dark", "tokyonight", "gruvbox-dark", "terminal", "nord"}
}

// Diff is how the diff is shown.
type Diff struct {
	View      string // ViewUnified or ViewSplit
	Files     string // FilesOne or FilesAll
	Wrap      bool
	Signs     bool
	ScrollOff int
	// SentComments shows the comments that were sent below their lines too.
	SentComments bool
}

// The values of diff.view.
const (
	ViewUnified = "unified"
	ViewSplit   = "split"
)

// The values of diff.files.
const (
	FilesOne = "one"
	FilesAll = "all"
)

// Panes is how the panes are drawn.
type Panes struct {
	Frame string // FrameNone, FrameRounded or FrameSquare
}

// The values of panes.frame.
const (
	FrameNone    = "none"
	FrameRounded = "rounded"
	FrameSquare  = "square"
)

// FileList is where the list of files is.
type FileList struct {
	Position string // PositionRight and so on
	// Width is in columns, or 0 for one that follows the screen's width.
	Width int
}

// PRInfo is where the info pane of the PR tab is. Its size is that of the list of
// files, which it is in the place of.
type PRInfo struct {
	Position string // PositionRight and so on
}

// The values of file_list.position and pr_info.position.
const (
	PositionRight  = "right"
	PositionLeft   = "left"
	PositionTop    = "top"
	PositionBottom = "bottom"
)

// MinListWidth is the narrowest the list of files can be.
const MinListWidth = 16

// Start is what rexiew shows when it opens.
type Start struct {
	Scope    string // ScopeUncommitted, ScopeBranch or ScopeLastTurn
	Markdown string // MarkdownSource or MarkdownRendered
}

// The values of start.scope.
const (
	ScopeUncommitted = "uncommitted"
	ScopeBranch      = "branch"
	ScopeLastTurn    = "last-turn"
)

// The values of start.markdown.
const (
	MarkdownSource   = "source"
	MarkdownRendered = "rendered"
)

// Agent is how comments are sent.
type Agent struct {
	ReviewPrefix    string
	FocusAfterSend  bool
	SubmitAfterSend bool
}

// Open is the commands that open things outside rexiew. An empty one leaves
// the choice to rexiew.
type Open struct {
	Editor string
	URL    string
}

// Forge is the hosts of forges other than the public ones.
type Forge struct {
	GitHub, GitLab string
}

// Release is what rexiew does about its own releases.
type Release struct{ Check bool }

// Default is every setting at its default.
func Default() Settings {
	return Settings{
		Theme:    Theme{Mode: ModeAuto, Light: "latte", Dark: "mocha"},
		Diff:     Diff{View: ViewUnified, Files: FilesOne, Wrap: true, Signs: true, ScrollOff: 3, SentComments: true},
		Panes:    Panes{Frame: FrameRounded},
		FileList: FileList{Position: PositionRight},
		PRInfo:   PRInfo{Position: PositionRight},
		Start:    Start{Scope: ScopeUncommitted, Markdown: MarkdownSource},
		Agent: Agent{
			ReviewPrefix:   "These are review comments on your changes. Answer the questions, and change only what a comment asks for.",
			FocusAfterSend: true,
		},
		Release: Release{Check: true},
		Keys:    keymap.Default(),
	}
}

// Kind is what values a setting takes.
type Kind uint8

const (
	Choice Kind = iota // one of Setting.Values
	Bool
	Int  // a whole number, from Setting.Min
	Text // any text that Setting's own check takes
)

// Setting is one setting of the file but the keys, which keymap.Defs lists.
// The checks of the file are made from it, and so can be whatever else has to
// know every setting: a reference, a schema, a screen to change them in.
type Setting struct {
	// Name is the table and the key: diff.view.
	Name string
	Kind Kind
	// Values are those of a Choice, in the order to offer them.
	Values []string
	// Min is the least an Int can be. An Optional one can be left out, and
	// is then 0.
	Min      int
	Optional bool
	// Does tells what it does, in one line.
	Does string

	field func(*Settings) any // a *string, *bool or *int
	// check tells what is wrong with a Text, and what to write instead.
	check func(string) (reason, didYouMean string)
}

// Table is a table of the file.
type Table struct{ Name, Does string }

// Tables are the tables of the file, in the order they are written.
func Tables() []Table {
	return []Table{
		{"theme", "The colors, from the built-in themes."},
		{"diff", "How a diff is shown."},
		{"panes", "How the panes are drawn."},
		{"file_list", "Where the list of files is."},
		{"pr_info", "Where the info pane of the PR tab is, with the reviewers, labels and so on."},
		{"start", "What rexiew shows when it opens."},
		{"agent", "Sending comments to the agent."},
		{"open", "The commands that open a file or a URL."},
		{"forge", "The hosts of forges you run yourself, so that their repositories are known."},
		{"release", "New versions of rexiew."},
		{"keys", "The keys read in any pane."},
		{"keys.diff", "The keys read while the diff has the focus, before those of [keys]."},
		{"keys.list", "The keys read while the list of files has the focus, before those of [keys]."},
	}
}

// All is every setting but the keys, in the order they are written.
func All() []Setting {
	return []Setting{
		{Name: "theme.mode", Kind: Choice, Values: []string{ModeAuto, ModeLight, ModeDark},
			Does:  "Which theme to use: auto follows the background of the terminal, light and dark keep to one.",
			field: func(s *Settings) any { return &s.Theme.Mode }},
		{Name: "theme.light", Kind: Choice, Values: LightThemes(),
			Does:  "The theme on a light background.",
			field: func(s *Settings) any { return &s.Theme.Light }},
		{Name: "theme.dark", Kind: Choice, Values: DarkThemes(),
			Does:  "The theme on a dark background.",
			field: func(s *Settings) any { return &s.Theme.Dark }},

		{Name: "diff.view", Kind: Choice, Values: []string{ViewUnified, ViewSplit},
			Does:  "One column, or the old and the new side by side where the diff has 135 columns or more.",
			field: func(s *Settings) any { return &s.Diff.View }},
		{Name: "diff.files", Kind: Choice, Values: []string{FilesOne, FilesAll},
			Does:  "The Changes tab shows one file at a time, or all files one below another, where each can be folded.",
			field: func(s *Settings) any { return &s.Diff.Files }},
		{Name: "diff.wrap", Kind: Bool,
			Does:  "Wrap long lines; without it they are cut and scroll sideways.",
			field: func(s *Settings) any { return &s.Diff.Wrap }},
		{Name: "diff.signs", Kind: Bool,
			Does:  "Mark changed lines with + and -; without it, with a bar.",
			field: func(s *Settings) any { return &s.Diff.Signs }},
		{Name: "diff.scrolloff", Kind: Int,
			Does:  "How many lines to keep in sight above and below the cursor.",
			field: func(s *Settings) any { return &s.Diff.ScrollOff }},
		{Name: "diff.sent_comments", Kind: Bool,
			Does:  "Show the comments that were sent below their lines, with whether the lines changed since; without it, only in the list of comments.",
			field: func(s *Settings) any { return &s.Diff.SentComments }},

		{Name: "panes.frame", Kind: Choice, Values: []string{FrameNone, FrameRounded, FrameSquare},
			Does:  "The frame around the diff and the list of files. A narrow screen has none.",
			field: func(s *Settings) any { return &s.Panes.Frame }},

		{Name: "file_list.position", Kind: Choice, Values: []string{PositionRight, PositionLeft, PositionTop, PositionBottom},
			Does:  "The side of the diff the list of files is on.",
			field: func(s *Settings) any { return &s.FileList.Position }},
		{Name: "file_list.width", Kind: Int, Min: MinListWidth, Optional: true,
			Does:  "The columns of the list on the left or right, until you resize it. Left out, it is 22% of the screen, 24 at least and 40 at most.",
			field: func(s *Settings) any { return &s.FileList.Width }},

		{Name: "pr_info.position", Kind: Choice, Values: []string{PositionRight, PositionLeft, PositionTop, PositionBottom},
			Does:  "The side of the pull request its info pane is on. The pane has the size of the list of files.",
			field: func(s *Settings) any { return &s.PRInfo.Position }},

		{Name: "start.scope", Kind: Choice, Values: []string{ScopeUncommitted, ScopeBranch, ScopeLastTurn},
			Does:  "The changes shown first: those not committed, those of the branch, or those of the agent's last turn.",
			field: func(s *Settings) any { return &s.Start.Scope }},
		{Name: "start.markdown", Kind: Choice, Values: []string{MarkdownSource, MarkdownRendered},
			Does:  "Whether a Markdown file is shown as its source or rendered.",
			field: func(s *Settings) any { return &s.Start.Markdown }},

		{Name: "agent.review_prefix", Kind: Text,
			Does:  "What the agent is told before the comments. Empty, it is left out. How to reply to them is told apart from it. It arrives as pasted text, so a /command in it is not run.",
			field: func(s *Settings) any { return &s.Agent.ReviewPrefix }},
		{Name: "agent.focus_after_send", Kind: Bool,
			Does:  "Go to the agent's pane after sending.",
			field: func(s *Settings) any { return &s.Agent.FocusAfterSend }},
		{Name: "agent.submit_after_send", Kind: Bool,
			Does:  "Press enter in the agent's pane after sending, so that it begins at once. That is done only when the agent is at rest and had nothing in its input, and only for Claude Code; else the screen tells why not.",
			field: func(s *Settings) any { return &s.Agent.SubmitAfterSend }},

		{Name: "open.editor", Kind: Text, check: checkEditor,
			Does:  "The command that opens a file at a line, such as code -g {file}:{line}. In quotes with other words, as in sh -c '…', they are \"$REXIEW_FILE\" and \"$REXIEW_LINE\". Empty, it is $VISUAL, $EDITOR or Git's core.editor.",
			field: func(s *Settings) any { return &s.Open.Editor }},
		{Name: "open.url", Kind: Text, check: checkURLOpener,
			Does:  "The command that opens a URL, in place of {url}. Empty, rexiew chooses one.",
			field: func(s *Settings) any { return &s.Open.URL }},

		{Name: "forge.github", Kind: Text, check: checkHost,
			Does:  "The host of a GitHub Enterprise Server, such as github.example.com.",
			field: func(s *Settings) any { return &s.Forge.GitHub }},
		{Name: "forge.gitlab", Kind: Text, check: checkHost,
			Does:  "The host of a self-managed GitLab.",
			field: func(s *Settings) any { return &s.Forge.GitLab }},

		{Name: "release.check", Kind: Bool,
			Does:  "Ask GitHub once a day whether there is a new version.",
			field: func(s *Settings) any { return &s.Release.Check }},
	}
}

// keysOf are the names in a table, or the tables themselves for "".
func keysOf(table string) []string {
	var out []string
	add := func(name string) {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, d := range All() {
		t, k, _ := strings.Cut(d.Name, ".")
		switch table {
		case "":
			add(t)
		case t:
			add(k)
		}
	}
	if table == "" {
		add("keys")
	}
	return out
}
