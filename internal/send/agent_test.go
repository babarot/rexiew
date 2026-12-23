package send

import (
	"strings"
	"testing"
)

const worktree = "/src/shop"

// at is an agent in a folder, whose worktree is root.
func at(id, root string) Agent {
	return Agent{ID: id, Label: "shell", App: "claude", State: "idle", Tab: "tab " + id, Folder: root + "/cmd", FolderKnown: true, Root: root, RootKnown: true}
}

func (o Option) brief() string {
	s := o.ID + []string{"", "?", "!"}[o.Where]
	if o.Beside {
		s += "*"
	}
	return s
}

func TestChoose(t *testing.T) {
	in, in2 := at("in", worktree), at("in2", worktree)
	away, nested := at("away", "/src/other"), at("nested", worktree+"/.worktrees/x")
	loose := at("loose", "") // in no repository
	noFolder := Agent{ID: "nofolder", App: "claude", Root: worktree, RootKnown: true}
	noRoot := at("noroot", worktree)
	noRoot.RootKnown = false

	for _, c := range []struct {
		name   string
		agents []Agent
		beside string
		words  string // for the header
		list   string // ? is unknown, ! is outside, * is beside
		none   bool
	}{
		{"no agent", nil, "in", "no agent", "", false},
		{"beside", []Agent{in, in2}, "in2", "claude · tab in2", "in in2*", false},
		{"beside is gone, one left", []Agent{in, away}, "x", "claude · tab in", "in", false},
		{"beside is gone, two left", []Agent{in, away, in2}, "x", "pick one of 2", "in in2", false},
		{"opened beside no agent", []Agent{in}, "", "claude · tab in", "in", false},
		{"only outside", []Agent{away, loose}, "", "pick one of 2", "away! loose!", true},
		{"one outside", []Agent{away}, "", "pick one of 1", "away!", true},
		{"a worktree within this one", []Agent{nested}, "", "pick one of 1", "nested!", true},
		{"folder not known", []Agent{noFolder}, "", "pick one of 1", "nofolder?", true},
		{"root not known", []Agent{noRoot}, "", "pick one of 1", "noroot?", true},
		{"one inside, one not known", []Agent{noRoot, in}, "", "claude · tab in", "in noroot?", false},
		{"beside is not known", []Agent{noRoot, in}, "noroot", "pick one of 2", "in noroot?*", false},
		{"beside is not known and alone", []Agent{noFolder}, "nofolder", "pick one of 1", "nofolder?*", true},
		{"beside went elsewhere", []Agent{nested, away, in}, "nested", "pick one of 2", "in nested!*", false},
	} {
		got := Choose(c.agents, c.beside, worktree)
		var list []string
		for _, o := range got.Options {
			list = append(list, o.brief())
		}
		if w := got.Words().String(); w != c.words || strings.Join(list, " ") != c.list || got.NoneInside != c.none {
			t.Errorf("%s: %q from %q, none inside %v; want %q from %q, %v", c.name, w, list, got.NoneInside, c.words, c.list, c.none)
		}
		if !got.One && got.To != (Agent{}) {
			t.Errorf("%s: there is an agent to send to without asking: %v", c.name, got.To.ID)
		}
	}
	// With no worktree, one that is in no repository is not in it.
	if c := Choose([]Agent{loose}, "loose", ""); c.One {
		t.Error("an agent in no repository was taken for one that is here")
	}
}

func TestCursor(t *testing.T) {
	c := Choose([]Agent{at("a", worktree), at("b", worktree), at("c", worktree)}, "b", worktree)
	for last, want := range map[string]int{"": 1, "c": 2, "a": 0, "gone": 1} {
		if got := c.Cursor(last); got != want {
			t.Errorf("after %q the cursor is at %d, want %d", last, got, want)
		}
	}
	if got := Choose([]Agent{at("a", worktree)}, "", worktree).Cursor(""); got != 0 {
		t.Errorf("the cursor is at %d", got)
	}
}

func TestNames(t *testing.T) {
	const unnamed = "Window 58934eac"
	for _, c := range []struct {
		label, app, tab, folder string
		title, beside           string
	}{
		{"shell", "claude", "cart-total", "/w/x", "claude · cart-total", ""},
		{"", "pi", "docs", "/w/x", "pi · docs", ""},
		{"reviewer", "claude", unnamed, "/w/quiet-river-2210/", "reviewer · quiet-river-2210", "claude"},
		{"claude", "claude", "docs", "", "claude · docs", ""},
		{"shell", "claude", unnamed, "", "claude · " + unnamed, ""},
		{"shell", "claude", "", "", "claude", ""},
		{"shell", "claude", "Window seat", "/w/x", "claude · Window seat", ""},
		{"レビュー", "claude", "日本語", "/w/x", "レビュー · 日本語", "claude"},
		{" \x1b[31m\n", "cl\x1baude", "a\nb\u202e", "/w/x", "[31m · a b", "claude"},
		{"\x1b", "claude", unnamed, "/w/a\nb", `claude · "a\nb"`, ""},
		{"", "", "", "", "agent", ""},
	} {
		a := Agent{Label: c.label, App: c.app, Tab: c.tab, Folder: c.folder, FolderKnown: c.folder != ""}
		if got, app := a.Title().String(), a.AppBeside().String(); got != c.title || app != c.beside {
			t.Errorf("%q %q %q %q is %q with %q beside, want %q with %q", c.label, c.app, c.tab, c.folder, got, app, c.title, c.beside)
		}
	}
	for state, want := range map[State]string{Blocked: "at a prompt", "idle": "idle", "err\x1bor": "error"} {
		if got := (Agent{State: state}).StateWords().String(); got != want {
			t.Errorf("%q is %q, want %q", state, got, want)
		}
	}
}
