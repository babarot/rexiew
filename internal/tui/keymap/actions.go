package keymap

// Action is something a key does. The ones that can be bound are named as in
// the config file.
type Action string

// The actions of [keys].
const (
	Down         Action = "down"
	Up           Action = "up"
	Send         Action = "send"
	SendTo       Action = "send-to"
	Copy         Action = "copy"
	Settings     Action = "settings"
	QuitDiscard  Action = "quit-discard"
	NextFile     Action = "next-file"
	PrevFile     Action = "prev-file"
	Split        Action = "split"
	Wrap         Action = "wrap"
	Rendered     Action = "rendered"
	ListPosition Action = "list-position"
	ListHide     Action = "list-hide"
	ListGrow     Action = "list-grow"
	ListShrink   Action = "list-shrink"
	TabChanges   Action = "tab-changes"
	TabAllFiles  Action = "tab-all-files"
	TabPR        Action = "tab-pr"
	ScopeNext    Action = "scope-next"
	PageUp       Action = "page-up"
	PageDown     Action = "page-down"
	HalfUp       Action = "half-up"
	HalfDown     Action = "half-down"
	Comments     Action = "comments"
	Search       Action = "search"
	Refresh      Action = "refresh"
	OpenPR       Action = "open-pr"
	BasePick     Action = "base-pick"
	CommitPick   Action = "commit-pick"
	WhatsNew     Action = "whats-new"
)

// The actions of [keys.diff].
const (
	Comment     Action = "comment"
	Edit        Action = "edit"
	Delete      Action = "delete"
	NextChange  Action = "next-change"
	PrevChange  Action = "prev-change"
	NextComment Action = "next-comment"
	PrevComment Action = "prev-comment"
	GotoLine    Action = "goto-line"
	Find        Action = "find"
	Select      Action = "select"
	SelectDown  Action = "select-down"
	ScrollLeft  Action = "scroll-left"
	ScrollRight Action = "scroll-right"
	FoldFile    Action = "fold-file"
	FoldFiles   Action = "fold-files"
)

// The actions of [keys.list].
const (
	Fold   Action = "fold"
	Unfold Action = "unfold"
)

// The actions of the fixed keys, which the config file cannot change.
const (
	Enter     Action = "enter"
	NewLine   Action = "new-line"
	Escape    Action = "escape"
	KeyList   Action = "key-list"
	Quit      Action = "quit"
	Focus     Action = "focus"
	Interrupt Action = "interrupt"
	// These two are read only in the list of keys.
	FoldSection Action = "fold-section"
	ScrollPage  Action = "scroll-page"
	// These are read only in the settings.
	SaveSettings   Action = "save-settings"
	RevertSettings Action = "revert-settings"
	EditConfig     Action = "edit-config"
	// DismissAll is read only in the list of comments.
	DismissAll Action = "dismiss-all"
)

// Table is the table of the config file an action's keys are written in.
type Table string

const (
	Keys     Table = "keys"      // read in any pane
	KeysDiff Table = "keys.diff" // read while the diff has the focus
	KeysList Table = "keys.list" // read while the file list has the focus
)

// Place is where a key is pressed, which decides the tables it is looked up
// in.
type Place uint8

const (
	// InDiff and InList are the panes. A pane reads its own table before
	// [keys], and never the other pane's.
	InDiff Place = iota
	InList
	// InPopup is any popup but the list of keys. It reads [keys] alone, so a
	// key a pane's table hides works in it.
	InPopup
	// InKeyList is the list of keys that ? opens.
	InKeyList
	// InText is a box to write in. A key that would write a character is no
	// action there, so only the fixed keys are read, without q, ? and tab.
	InText
	// InComments is the list of the comments. It is a popup that also reads
	// the keys that change and delete a comment in the diff.
	InComments
	// InCommits is the list of commits, a popup that also reads the key that
	// selects lines in the diff.
	InCommits
	// InFilter is a line to write in above a list. What is not read in InText
	// is not here either, but for the arrows and the page keys, which move in
	// the list whatever the config file says: letters are text there.
	InFilter
	// InSettings is the popup with the settings. It also reads the keys that
	// scroll to the side in the diff, which change a value there.
	InSettings
)

// Def is an action the config file can bind.
type Def struct {
	Action Action
	Table  Table
	// InKeyList is set for an action that is written in [keys] but read only
	// in the list of keys.
	InKeyList bool
	// Keys are the default ones.
	Keys []string
	// Does tells what the action does, for the list of keys.
	Does string
}

// Name is the action's setting: keys.diff.comment.
func (d Def) Name() string { return string(d.Table) + "." + string(d.Action) }

// Defs are the actions that can be bound, in the order they are listed.
func Defs() []Def {
	return []Def{
		{Down, Keys, false, []string{"j", "down"}, "down"},
		{Up, Keys, false, []string{"k", "up"}, "up"},
		{Send, Keys, false, []string{"s"}, "send the comments to the agent"},
		{SendTo, Keys, false, []string{"S"}, "send, choosing the agent"},
		{Copy, Keys, false, []string{"y"}, "copy the comments"},
		{Settings, Keys, false, []string{","}, "settings"},
		{QuitDiscard, Keys, false, []string{"Q"}, "quit, dropping unsent comments"},
		{NextFile, Keys, false, []string{"f"}, "next file"},
		{PrevFile, Keys, false, []string{"F"}, "previous file"},
		{Split, Keys, false, []string{"|"}, "side by side / unified"},
		{Wrap, Keys, false, []string{"w"}, "wrap long lines"},
		{Rendered, Keys, false, []string{"m"}, "Markdown: rendered / source"},
		{ListPosition, Keys, false, []string{"p"}, "move the file list"},
		{ListHide, Keys, false, []string{"z"}, "hide the file list"},
		{ListGrow, Keys, false, []string{"<"}, "widen the file list"},
		{ListShrink, Keys, false, []string{">"}, "narrow the file list"},
		{TabChanges, Keys, false, []string{"1"}, "Changes tab"},
		{TabAllFiles, Keys, false, []string{"2"}, "Files tab"},
		{TabPR, Keys, false, []string{"3"}, "PR tab"},
		{ScopeNext, Keys, false, []string{"shift+tab"}, "next scope: uncommitted, branch, last turn, commits"},
		{PageUp, Keys, false, []string{"pgup"}, "a page up"},
		{PageDown, Keys, false, []string{"pgdown"}, "a page down"},
		{HalfUp, Keys, false, []string{"ctrl+u"}, "half a page up"},
		{HalfDown, Keys, false, []string{"ctrl+d"}, "half a page down"},
		{Comments, Keys, false, []string{"C"}, "the list of comments"},
		{Search, Keys, false, []string{"/"}, "search the files and the code"},
		{Refresh, Keys, false, []string{"r"}, "read the changes again"},
		{OpenPR, Keys, false, []string{"o"}, "open the PR in the browser"},
		{BasePick, Keys, false, []string{"B"}, "the branch the branch scope compares with"},
		{CommitPick, Keys, false, []string{"G"}, "the commits the commits scope shows"},
		{WhatsNew, Keys, true, []string{"w"}, "what's new: the release notes"},

		{Comment, KeysDiff, false, []string{"c"}, "comment on the line, or on the selection"},
		{Edit, KeysDiff, false, []string{"e"}, "edit the comment, else open the editor"},
		{Delete, KeysDiff, false, []string{"d"}, "delete the comment, or dismiss one that was sent"},
		{NextChange, KeysDiff, false, []string{"]"}, "next change"},
		{PrevChange, KeysDiff, false, []string{"["}, "previous change"},
		{NextComment, KeysDiff, false, []string{"n"}, "next comment"},
		{PrevComment, KeysDiff, false, []string{"N"}, "previous comment"},
		{GotoLine, KeysDiff, false, []string{":"}, "go to a line"},
		{Find, KeysDiff, false, []string{"ctrl+f"}, "find in this file"},
		{Select, KeysDiff, false, []string{"v"}, "select lines (j/k stretch)"},
		{SelectDown, KeysDiff, false, []string{"space"}, "select the line and go down"},
		{ScrollLeft, KeysDiff, false, []string{"h", "left"}, "scroll left; fold; old side"},
		{ScrollRight, KeysDiff, false, []string{"l", "right"}, "scroll right; open a fold"},
		{FoldFile, KeysDiff, false, []string{"x"}, "fold the file, or open it"},
		{FoldFiles, KeysDiff, false, []string{"Z"}, "fold all files, or open them"},

		{Fold, KeysList, false, []string{"h", "left"}, "fold the folder"},
		{Unfold, KeysList, false, []string{"l", "right"}, "unfold the folder"},
	}
}

// FixedKey is a key the config file cannot give to another action.
type FixedKey struct {
	Key    string
	Action Action
	// InKeyList is set for a key that is fixed only in the list of keys.
	InKeyList bool
	Does      string
}

// Fixed are the fixed keys.
func Fixed() []FixedKey {
	return []FixedKey{
		{"enter", Enter, false, "saves, chooses or opens"},
		{"shift+enter", NewLine, false, "starts a new line"},
		{"esc", Escape, false, "clears, closes or cancels"},
		{"?", KeyList, false, "lists the keys"},
		{"q", Quit, false, "quits"},
		{"tab", Focus, false, "goes to the other pane"},
		{"ctrl+c", Interrupt, false, "quits at once"},
		{"z", FoldSection, true, "folds a section of the list of keys"},
		{"space", ScrollPage, true, "scrolls the list of keys"},
	}
}

// settingsKeys are the keys that are fixed in the settings. The letters that
// scroll to the side in the diff change a value there as well.
var settingsKeys = []FixedKey{
	{Key: "s", Action: SaveSettings}, {Key: "r", Action: RevertSettings}, {Key: "e", Action: EditConfig},
	{Key: "left", Action: ScrollLeft}, {Key: "right", Action: ScrollRight},
}

// commentsKeys are the keys that are fixed in the list of comments.
var commentsKeys = []FixedKey{{Key: "D", Action: DismissAll}}

// filterMoves are the keys that move in a list below a line to write in.
var filterMoves = []FixedKey{
	{Key: "down", Action: Down}, {Key: "up", Action: Up},
	{Key: "pgdown", Action: PageDown}, {Key: "pgup", Action: PageUp},
}

// keyListMoves are the actions of [keys] that the list of keys reads.
var keyListMoves = []Action{Down, Up, PageUp, PageDown, HalfUp, HalfDown}
