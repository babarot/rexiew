package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The packages and what each may import, from the bottom layer up. A
// package imports only from lower layers and only the outside modules
// listed for it; the parts of the standard library that reach outside the
// process belong to one package each. docs/architecture.md shows this
// table, and TestArchitectureDoc keeps the two the same. Test files are
// not checked: a test may import what helps it.
//
// A package not in the table fails the test, so a new one is placed here
// on purpose.
var layers = []layer{
	{"internal/diff", 0, nil, []string{"znkr.io/diff"}, "What changed between two texts, as rows: lines, words, hunks and the pairs of the split view"},
	{"internal/highlight", 0, nil, []string{"github.com/alecthomas/chroma/v3"}, "What the parts of source code are: keywords, comments and so on, whatever their colors"},
	{"internal/inputbox", 0, nil, []string{"github.com/charmbracelet/x/ansi"}, "What is in the input of a coding agent, read off its screen: all that is known of how each agent looks"},
	{"internal/logging", 0, nil, nil, "The slog logger, the log file and the attribute keys"},
	{"internal/editor", 0, nil, nil, "The command that opens a file at a line in the editor of the user, whatever the file is called"},
	{"internal/flock", 0, nil, []string{"golang.org/x/sys"}, "The lock of a file, for what several rexiew must not do at the same moment"},
	{"internal/match", 0, nil, nil, "Where the words one searches for are in a text, by one rule for every search"},
	{"internal/near", 0, nil, nil, "The name closest to a mistyped one, for did-you-mean"},
	{"internal/replace", 0, nil, []string{"golang.org/x/sys"}, "Replacing and reading a file that other programs can have open"},
	{"internal/state", 1, []string{"internal/replace"}, nil, "How the screen was left, kept for the next time, and replacing a file whole"},
	{"internal/text", 0, nil, nil, "Text that others wrote made fit to draw or to send, as types only it can make"},
	{"internal/tui/theme", 0, nil, []string{"github.com/charmbracelet/x/ansi"}, "The built-in themes, and every color of the screen by what it means"},
	{"internal/version", 0, nil, nil, "The release version, which the release tooling updates"},
	{"internal/turn", 0, nil, nil, "When a turn of the agents begins and ends, and whether a snapshot shows how the files were when the last one began"},
	{"internal/xdg", 0, nil, nil, "Where rexiew keeps its files, from the environment it is given"},
	{"internal/comment", 1, []string{"internal/diff", "internal/flock", "internal/replace"}, nil, "The review comments of a worktree: the set of them, where each is after its file changed, and the file they are kept in"},
	{"internal/markdown", 1, []string{"internal/diff", "internal/text"}, []string{"github.com/yuin/goldmark/v2"}, "Markdown as blocks that know their lines in the source: the rows of each as text that says what it is, and what changed in it"},
	{"internal/tui/draw", 1, []string{"internal/text", "internal/tui/theme"}, []string{"github.com/charmbracelet/x/ansi"}, "What every pane draws with: lines of styled text cut by cells, frames, which rows of a list are in sight, the scrollbar and the places to press"},
	{"internal/tui/keymap", 1, []string{"internal/near"}, nil, "The actions, their keys, and which action a key press is in each pane"},
	{"internal/run", 1, []string{"internal/xdg"}, []string{"golang.org/x/sys"}, "Running other programs: the PATH, time limits, stopping them and their errors"},
	{"internal/config", 2, []string{"internal/editor", "internal/flock", "internal/tui/keymap", "internal/near", "internal/replace"}, []string{"github.com/pelletier/go-toml/v2"}, "The settings: their table, what is told of them, and the config file: its mistakes, saving to it and reading it again when it changed"},
	{"internal/tui/listpane", 2, []string{"internal/text", "internal/tui/draw", "internal/tui/theme"}, nil, "The list of the files, those that changed or all of them: its folders, the cursor and the file shown, also when the files change, and its rows, drawn"},
	{"internal/tui/field", 2, []string{"internal/text", "internal/tui/draw"}, nil, "A place to write text in, of several lines or of one: its cursor, the keys that move and delete, and its rows, drawn"},
	{"internal/forge", 2, []string{"internal/logging", "internal/run", "internal/text", "internal/xdg"}, nil, "Reading the pull request of a branch through gh or glab, and when to read it again"},
	{"internal/git", 2, []string{"internal/logging", "internal/match", "internal/run", "internal/xdg"}, nil, "Reading a Git repository: the trees to compare, snapshots of the working tree, and what differs, and searching its files"},
	{"internal/gittest", 2, []string{"internal/run", "internal/xdg"}, []string{"golang.org/x/sys"}, "For tests: repositories, git with none of the user's settings, and programs that stand in for others"},
	{"internal/install", 2, []string{"internal/replace", "internal/text", "internal/xdg"}, nil, "Adding rexiew to Rex and taking it out: the Lua module, the line of init.lua that loads it, and where rexiew itself is"},
	{"internal/release", 2, []string{"internal/flock", "internal/state", "internal/text", "internal/xdg"}, nil, "The releases of rexiew: whether a newer one is out or installed, what changed in each, and what to tell after an update, once for all panes"},
	{"internal/send", 2, []string{"internal/comment", "internal/diff", "internal/text"}, []string{"github.com/charmbracelet/x/ansi"}, "Sending the comments: which agent they go to, the text it gets, the order that keeps two rexiew from sending one twice, and what was sent"},
	{"internal/rex", 2, []string{"internal/inputbox", "internal/logging", "internal/run", "internal/text", "internal/xdg"}, nil, "The Rex terminal, through its rex command, and ps for the programs that Rex does not tell of: the agents of the session, when they change, pasting into one and pressing enter there, and a pane beside this one"},
	{"internal/tui/panetest", 2, []string{"internal/tui/draw", "internal/tui/theme"}, nil, "For tests of the panes: the screens in testdata, a theme, and what made-up input is taken from"},
	{"internal/tui/mdrow", 2, []string{"internal/highlight", "internal/markdown", "internal/text", "internal/tui/draw", "internal/tui/theme"}, nil, "The rows of rendered Markdown in the colors of the theme, for a file and for a message"},
	{"internal/tui/pick", 2, []string{"internal/markdown", "internal/text", "internal/tui/draw"}, nil, "The text of a pane that a drag of the mouse chooses: from which character to which, how it looks, and what of it is copied"},
	{"internal/tui/keyhelp", 3, []string{"internal/config", "internal/text", "internal/tui/draw", "internal/tui/keymap", "internal/tui/theme"}, nil, "The popup with every key, in sections by where the keys work, with the mistakes of the config file about them"},
	{"internal/tui/whatsnew", 3, []string{"internal/markdown", "internal/release", "internal/text", "internal/tui/draw", "internal/tui/mdrow", "internal/tui/theme"}, nil, "The release notes, shown in the place of the list of keys: what changed in each version, and which of them is on this computer"},
	{"internal/tui/diffpane", 3, []string{"internal/config", "internal/diff", "internal/highlight", "internal/markdown", "internal/match", "internal/text", "internal/tui/draw", "internal/tui/field", "internal/tui/mdrow", "internal/tui/pick", "internal/tui/theme"}, nil, "The pane with the diff of one file, as lines or as rendered Markdown: where the cursor is, what is in sight and folded, the comments between the lines and the one being written, and its rows, drawn"},
	{"internal/tui/prpane", 3, []string{"internal/forge", "internal/highlight", "internal/markdown", "internal/text", "internal/tui/draw", "internal/tui/mdrow", "internal/tui/pick", "internal/tui/theme"}, nil, "The pull request: the list of its parts, which one is chosen, its text and how it is quoted, all of it drawn"},
	{"internal/watch", 3, []string{"internal/git", "internal/logging", "internal/run"}, nil, "Finding out that a repository changed, by looking at the times and sizes of its files"},
	{"internal/changes", 4, []string{"internal/diff", "internal/git", "internal/highlight", "internal/logging", "internal/markdown", "internal/run", "internal/watch"}, nil, "What there is to review: the changed files, read again when the repository changes, each file made ready to draw, and every file of the working tree as it is"},
	{"internal/lastturn", 4, []string{"internal/git", "internal/logging", "internal/run", "internal/turn", "internal/watch"}, nil, "The last turn of the agents while rexiew runs: the snapshot of how the files were when it began, kept for the next time"},
	{"internal/tui", 5, []string{"internal/changes", "internal/comment", "internal/config", "internal/diff", "internal/forge", "internal/git", "internal/lastturn", "internal/logging", "internal/match", "internal/release", "internal/send", "internal/state", "internal/text", "internal/tui/diffpane", "internal/tui/draw", "internal/tui/field", "internal/tui/keyhelp", "internal/tui/keymap", "internal/tui/listpane", "internal/tui/prpane", "internal/tui/theme", "internal/tui/whatsnew", "internal/turn"}, []string{"charm.land/bubbletea/v2", "github.com/charmbracelet/ultraviolet", "github.com/charmbracelet/x/ansi"}, "The program on the screen: the layout, which pane gets a key or a press, and the messages between the panes and what is read"},
	{"internal/app", 6, []string{"internal/changes", "internal/comment", "internal/config", "internal/editor", "internal/forge", "internal/git", "internal/highlight", "internal/install", "internal/lastturn", "internal/logging", "internal/release", "internal/rex", "internal/run", "internal/send", "internal/state", "internal/text", "internal/tui", "internal/tui/prpane", "internal/turn", "internal/version", "internal/watch", "internal/xdg"}, []string{"github.com/charmbracelet/x/ansi", "github.com/charmbracelet/x/term"}, "Putting it together: the command line, the environment, the log and the signals"},
	{"", 7, []string{"internal/app"}, nil, "Calls app.Run"},
}

// layer is a package's place: its layer, the packages of this module
// (named by their path in it) and outside modules it may import, and what
// it does.
type layer struct {
	pkg      string
	layer    int
	local    []string
	external []string
	does     string
}

// reach are the parts of the standard library that reach outside the
// process, and the packages allowed to use each.
var reach = map[string][]string{
	"net":      {},
	"net/http": {"internal/release"},
	"os/exec":  {"internal/gittest", "internal/run"},
	"syscall":  {"internal/app", "internal/flock", "internal/gittest", "internal/run", "internal/watch"},
}

const module = "github.com/babarot/rexiew"

type goPackage struct {
	ImportPath string
	Imports    []string
}

// listPackages gives each package with what it imports on any of the systems,
// so that the test finds the same wherever it runs.
func listPackages(t *testing.T) []goPackage {
	t.Helper()
	var pkgs []goPackage
	for _, goos := range []string{"darwin", "linux", "windows"} {
		cmd := exec.Command("go", "list", "-json=ImportPath,Imports", "./...")
		cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=0")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list for %s: %v", goos, err)
		}
		dec := json.NewDecoder(bytes.NewReader(out))
		for {
			var p goPackage
			if err := dec.Decode(&p); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(pkgs, func(q goPackage) bool { return q.ImportPath == p.ImportPath })
			if i < 0 {
				pkgs = append(pkgs, p)
				continue
			}
			for _, imp := range p.Imports {
				if !slices.Contains(pkgs[i].Imports, imp) {
					pkgs[i].Imports = append(pkgs[i].Imports, imp)
				}
			}
		}
	}
	return pkgs
}

func TestArchitecture(t *testing.T) {
	for _, p := range listPackages(t) {
		rel := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/")
		i := slices.IndexFunc(layers, func(l layer) bool { return l.pkg == rel })
		if i < 0 {
			t.Errorf("%s is not in the layer table in arch_test.go and docs/architecture.md", p.ImportPath)
			continue
		}
		l := layers[i]
		for _, imp := range p.Imports {
			switch {
			case strings.HasPrefix(imp, module+"/"):
				dep := strings.TrimPrefix(imp, module+"/")
				if !slices.Contains(l.local, dep) {
					t.Errorf("%s imports %s, which is not in its allowed imports", p.ImportPath, imp)
				}
			case strings.Contains(strings.SplitN(imp, "/", 2)[0], "."):
				if !slices.ContainsFunc(l.external, func(m string) bool { return imp == m || strings.HasPrefix(imp, m+"/") }) {
					t.Errorf("%s imports %s, an outside module not allowed for it", p.ImportPath, imp)
				}
			default:
				if who, ok := reach[imp]; ok && !slices.Contains(who, rel) {
					t.Errorf("%s imports %s, which only %s may use", p.ImportPath, imp, strings.Join(who, ", "))
				}
			}
		}
	}
}

// TestLayersGoDownward checks the table itself: every allowed import is a
// package of a lower layer.
func TestLayersGoDownward(t *testing.T) {
	layerOf := map[string]int{}
	for _, l := range layers {
		layerOf[l.pkg] = l.layer
	}
	for _, l := range layers {
		for _, dep := range l.local {
			dl, ok := layerOf[dep]
			if !ok || dl >= l.layer {
				t.Errorf("%s (layer %d) may import %s (layer %d, known %v)", l.pkg, l.layer, dep, dl, ok)
			}
		}
	}
}

// TestNoUnusedImportAllowed checks that every package of the table exists
// and every import it allows is made, so the table tells what each
// package depends on. An outside
// module is used when the module or a package in it is imported. reach is
// not checked: it limits who may use a package, and a package no one uses
// is still limited.
func TestNoUnusedImportAllowed(t *testing.T) {
	imports := map[string][]string{}
	for _, p := range listPackages(t) {
		rel := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/")
		imports[rel] = p.Imports
	}
	for _, l := range layers {
		imps, ok := imports[l.pkg]
		if !ok {
			t.Errorf("%s is in the table but is not a package", pkgName(l.pkg))
			continue
		}
		for _, dep := range l.local {
			if !slices.Contains(imps, module+"/"+dep) {
				t.Errorf("%s may import %s but does not; remove it from the table", pkgName(l.pkg), dep)
			}
		}
		for _, m := range l.external {
			if !slices.ContainsFunc(imps, func(imp string) bool { return imp == m || strings.HasPrefix(imp, m+"/") }) {
				t.Errorf("%s may import %s but does not; remove it from the table", pkgName(l.pkg), m)
			}
		}
	}
}

// pkgName is a package of the table as people call it.
func pkgName(pkg string) string {
	if pkg == "" {
		return "main"
	}
	return pkg
}

var update = flag.Bool("update", false, "rewrite the layer table in docs/architecture.md")

const (
	docPath  = "docs/architecture.md"
	docStart = "<!-- layers:start -->"
	docEnd   = "<!-- layers:end -->"
)

// docTable is the layer table as docs/architecture.md shows it.
func docTable() string {
	var b strings.Builder
	b.WriteString("| Layer | Package | Does | May import | Outside modules |\n|---|---|---|---|---|\n")
	for _, l := range layers {
		name := "`" + l.pkg + "`"
		if l.pkg == "" {
			name = "`main`"
		}
		join := func(ss []string) string {
			if len(ss) == 0 {
				return "-"
			}
			q := make([]string, len(ss))
			for i, s := range ss {
				q[i] = "`" + s + "`"
			}
			return strings.Join(q, ", ")
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %s |\n", l.layer, name, l.does, join(l.local), join(l.external))
	}
	b.WriteString("\nStandard library packages that reach outside the process:\n\n| Package | Only in |\n|---|---|\n")
	names := make([]string, 0, len(reach))
	for n := range reach {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		who := make([]string, len(reach[n]))
		for i, w := range reach[n] {
			who[i] = "`" + w + "`"
		}
		if len(who) == 0 {
			who = []string{"none"}
		}
		fmt.Fprintf(&b, "| `%s` | %s |\n", n, strings.Join(who, ", "))
	}
	return b.String()
}

func TestArchitectureDoc(t *testing.T) {
	src, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(src)
	start, end := strings.Index(doc, docStart), strings.Index(doc, docEnd)
	if start < 0 || end < start {
		t.Fatalf("%s has no %s ... %s block", docPath, docStart, docEnd)
	}
	want := docStart + "\n" + docTable() + docEnd
	got := doc[start : end+len(docEnd)]
	if got == want {
		return
	}
	if *update {
		if err := os.WriteFile(docPath, []byte(doc[:start]+want+doc[end+len(docEnd):]), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Errorf("the layer table in %s differs from arch_test.go; run go test -run TestArchitectureDoc -update", docPath)
}
