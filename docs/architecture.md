# Architecture

rexiew is split into layers. A package imports only packages of lower layers, and only the outside modules listed for it. The parts of the standard library that reach outside the process (running programs, the network, system calls) belong to the packages named below.

`arch_test.go` holds the table and fails when a package imports what it may not, when a package is not in the table, or when the table allows an import no package makes. The table below is written from it: run `go test -run TestArchitectureDoc -update` after changing it.

<!-- layers:start -->
| Layer | Package | Does | May import | Outside modules |
|---|---|---|---|---|
| 0 | `internal/diff` | What changed between two texts, as rows: lines, words, hunks and the pairs of the split view | - | `znkr.io/diff` |
| 0 | `internal/highlight` | What the parts of source code are: keywords, comments and so on, whatever their colors | - | `github.com/alecthomas/chroma/v3` |
| 0 | `internal/inputbox` | What is in the input of a coding agent, read off its screen: all that is known of how each agent looks | - | `github.com/charmbracelet/x/ansi` |
| 0 | `internal/logging` | The slog logger, the log file and the attribute keys | - | - |
| 0 | `internal/editor` | The command that opens a file at a line in the editor of the user, whatever the file is called | - | - |
| 0 | `internal/flock` | The lock of a file, for what several rexiew must not do at the same moment | - | `golang.org/x/sys` |
| 0 | `internal/match` | Where the words one searches for are in a text, by one rule for every search | - | - |
| 0 | `internal/near` | The name closest to a mistyped one, for did-you-mean | - | - |
| 0 | `internal/replace` | Replacing and reading a file that other programs can have open | - | `golang.org/x/sys` |
| 1 | `internal/state` | How the screen was left, kept for the next time, and replacing a file whole | `internal/replace` | - |
| 0 | `internal/text` | Text that others wrote made fit to draw or to send, as types only it can make | - | - |
| 0 | `internal/tui/theme` | The built-in themes, and every color of the screen by what it means | - | `github.com/charmbracelet/x/ansi` |
| 0 | `internal/version` | The release version, which the release tooling updates | - | - |
| 0 | `internal/turn` | When a turn of the agents begins and ends, and whether a snapshot shows how the files were when the last one began | - | - |
| 0 | `internal/xdg` | Where rexiew keeps its files, from the environment it is given | - | - |
| 1 | `internal/comment` | The review comments of a worktree: the set of them, where each is after its file changed, and the file they are kept in | `internal/diff`, `internal/flock`, `internal/replace` | - |
| 1 | `internal/markdown` | Markdown as blocks that know their lines in the source: the rows of each as text that says what it is, and what changed in it | `internal/diff`, `internal/text` | `github.com/yuin/goldmark/v2` |
| 1 | `internal/tui/draw` | What every pane draws with: lines of styled text cut by cells, frames, which rows of a list are in sight, the scrollbar and the places to press | `internal/text`, `internal/tui/theme` | `github.com/charmbracelet/x/ansi` |
| 1 | `internal/tui/keymap` | The actions, their keys, and which action a key press is in each pane | `internal/near` | - |
| 1 | `internal/run` | Running other programs: the PATH, time limits, stopping them and their errors | `internal/xdg` | `golang.org/x/sys` |
| 2 | `internal/config` | The settings: their table, what is told of them, and the config file: its mistakes, saving to it and reading it again when it changed | `internal/editor`, `internal/flock`, `internal/tui/keymap`, `internal/near`, `internal/replace` | `github.com/pelletier/go-toml/v2` |
| 2 | `internal/tui/listpane` | The list of the files, those that changed or all of them: its folders, the cursor and the file shown, also when the files change, and its rows, drawn | `internal/text`, `internal/tui/draw`, `internal/tui/theme` | - |
| 2 | `internal/tui/field` | A place to write text in, of several lines or of one: its cursor, the keys that move and delete, and its rows, drawn | `internal/text`, `internal/tui/draw` | - |
| 2 | `internal/forge` | Reading the pull request of a branch through gh or glab, and when to read it again | `internal/logging`, `internal/run`, `internal/text`, `internal/xdg` | - |
| 2 | `internal/git` | Reading a Git repository: the trees to compare, snapshots of the working tree, and what differs, and searching its files | `internal/logging`, `internal/match`, `internal/run`, `internal/xdg` | - |
| 2 | `internal/gittest` | For tests: repositories, git with none of the user's settings, and programs that stand in for others | `internal/run`, `internal/xdg` | `golang.org/x/sys` |
| 2 | `internal/install` | Adding rexiew to Rex and taking it out: the Lua module, the line of init.lua that loads it, and where rexiew itself is | `internal/replace`, `internal/text`, `internal/xdg` | - |
| 2 | `internal/release` | The releases of rexiew: whether a newer one is out or installed, what changed in each, and what to tell after an update, once for all panes | `internal/flock`, `internal/state`, `internal/text`, `internal/xdg` | - |
| 2 | `internal/send` | Sending the comments: which agent they go to, the text it gets, the order that keeps two rexiew from sending one twice, and what was sent | `internal/comment`, `internal/diff`, `internal/text` | `github.com/charmbracelet/x/ansi` |
| 2 | `internal/rex` | The Rex terminal, through its rex command, and ps for the programs that Rex does not tell of: the agents of the session, when they change, pasting into one and pressing enter there, and a pane beside this one | `internal/inputbox`, `internal/logging`, `internal/run`, `internal/text`, `internal/xdg` | - |
| 2 | `internal/tui/panetest` | For tests of the panes: the screens in testdata, a theme, and what made-up input is taken from | `internal/tui/draw`, `internal/tui/theme` | - |
| 2 | `internal/tui/mdrow` | The rows of rendered Markdown in the colors of the theme, for a file and for a message | `internal/highlight`, `internal/markdown`, `internal/text`, `internal/tui/draw`, `internal/tui/theme` | - |
| 2 | `internal/tui/pick` | The text of a pane that a drag of the mouse chooses: from which character to which, how it looks, and what of it is copied | `internal/markdown`, `internal/text`, `internal/tui/draw` | - |
| 3 | `internal/tui/keyhelp` | The popup with every key, in sections by where the keys work, with the mistakes of the config file about them | `internal/config`, `internal/text`, `internal/tui/draw`, `internal/tui/keymap`, `internal/tui/theme` | - |
| 3 | `internal/tui/whatsnew` | The release notes, shown in the place of the list of keys: what changed in each version, and which of them is on this computer | `internal/markdown`, `internal/release`, `internal/text`, `internal/tui/draw`, `internal/tui/mdrow`, `internal/tui/theme` | - |
| 3 | `internal/tui/diffpane` | The pane with the diff of one file, as lines or as rendered Markdown: where the cursor is, what is in sight and folded, the comments between the lines and the one being written, and its rows, drawn | `internal/config`, `internal/diff`, `internal/highlight`, `internal/markdown`, `internal/match`, `internal/text`, `internal/tui/draw`, `internal/tui/field`, `internal/tui/mdrow`, `internal/tui/pick`, `internal/tui/theme` | - |
| 3 | `internal/tui/prpane` | The pull request: the list of its parts, which one is chosen, its text and how it is quoted, all of it drawn | `internal/forge`, `internal/highlight`, `internal/markdown`, `internal/text`, `internal/tui/draw`, `internal/tui/mdrow`, `internal/tui/pick`, `internal/tui/theme` | - |
| 3 | `internal/watch` | Finding out that a repository changed, by looking at the times and sizes of its files | `internal/git`, `internal/logging`, `internal/run` | - |
| 4 | `internal/changes` | What there is to review: the changed files, read again when the repository changes, each file made ready to draw, and every file of the working tree as it is | `internal/diff`, `internal/git`, `internal/highlight`, `internal/logging`, `internal/markdown`, `internal/run`, `internal/watch` | - |
| 4 | `internal/lastturn` | The last turn of the agents while rexiew runs: the snapshot of how the files were when it began, kept for the next time | `internal/git`, `internal/logging`, `internal/run`, `internal/turn`, `internal/watch` | - |
| 5 | `internal/tui` | The program on the screen: the layout, which pane gets a key or a press, and the messages between the panes and what is read | `internal/changes`, `internal/comment`, `internal/config`, `internal/diff`, `internal/forge`, `internal/git`, `internal/lastturn`, `internal/logging`, `internal/match`, `internal/release`, `internal/send`, `internal/state`, `internal/text`, `internal/tui/diffpane`, `internal/tui/draw`, `internal/tui/field`, `internal/tui/keyhelp`, `internal/tui/keymap`, `internal/tui/listpane`, `internal/tui/prpane`, `internal/tui/theme`, `internal/tui/whatsnew`, `internal/turn` | `charm.land/bubbletea/v2`, `github.com/charmbracelet/ultraviolet`, `github.com/charmbracelet/x/ansi` |
| 6 | `internal/app` | Putting it together: the command line, the environment, the log and the signals | `internal/changes`, `internal/comment`, `internal/config`, `internal/editor`, `internal/forge`, `internal/git`, `internal/highlight`, `internal/install`, `internal/lastturn`, `internal/logging`, `internal/release`, `internal/rex`, `internal/run`, `internal/send`, `internal/state`, `internal/text`, `internal/tui`, `internal/tui/prpane`, `internal/turn`, `internal/version`, `internal/watch`, `internal/xdg` | `github.com/charmbracelet/x/ansi`, `github.com/charmbracelet/x/term` |
| 7 | `main` | Calls app.Run | `internal/app` | - |

Standard library packages that reach outside the process:

| Package | Only in |
|---|---|
| `net` | none |
| `net/http` | `internal/release` |
| `os/exec` | `internal/gittest`, `internal/run` |
| `syscall` | `internal/app`, `internal/flock`, `internal/gittest`, `internal/run`, `internal/watch` |
<!-- layers:end -->

## Rules

- State is passed down, never kept in a package variable. The logger and the environment come from `internal/app`, which gives each package what it needs. `slog.SetDefault` and `os.Getenv` are not used.
- An interface is defined where it is used, so a test can give a made-up one.
