package keymap

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestDefaultKeys(t *testing.T) {
	want := map[string]string{
		"keys.down": "j down", "keys.up": "k up", "keys.send": "s", "keys.send-to": "S", "keys.copy": "y",
		"keys.settings": ",", "keys.quit-discard": "Q", "keys.next-file": "f", "keys.prev-file": "F",
		"keys.split": "|", "keys.wrap": "w", "keys.rendered": "m",
		"keys.list-position": "p", "keys.list-hide": "z", "keys.list-grow": "<", "keys.list-shrink": ">",
		"keys.tab-changes": "1", "keys.tab-all-files": "2", "keys.tab-pr": "3", "keys.scope-next": "shift+tab",
		"keys.page-up": "pgup", "keys.page-down": "pgdown", "keys.half-up": "ctrl+u", "keys.half-down": "ctrl+d",
		"keys.comments": "C", "keys.search": "/", "keys.refresh": "r", "keys.open-pr": "o",
		"keys.base-pick": "B", "keys.commit-pick": "G", "keys.whats-new": "w",
		"keys.diff.comment": "c", "keys.diff.edit": "e", "keys.diff.delete": "d",
		"keys.diff.next-change": "]", "keys.diff.prev-change": "[", "keys.diff.next-comment": "n", "keys.diff.prev-comment": "N",
		"keys.diff.goto-line": ":", "keys.diff.find": "ctrl+f", "keys.diff.select": "v", "keys.diff.select-down": "space",
		"keys.diff.scroll-left": "h left", "keys.diff.scroll-right": "l right",
		"keys.diff.fold-file": "x", "keys.diff.fold-files": "Z",
		"keys.list.fold": "h left", "keys.list.unfold": "l right",
	}
	m := Default()
	for _, d := range Defs() {
		if got := strings.Join(m.Bound(d.Action), " "); got != want[d.Name()] {
			t.Errorf("%s = %q, want %q", d.Name(), got, want[d.Name()])
		}
		if d.Does == "" {
			t.Errorf("%s does not tell what it does", d.Name())
		}
		delete(want, d.Name())
	}
	for name := range want {
		t.Errorf("%s is not an action", name)
	}
}

func TestEqual(t *testing.T) {
	m, _ := Bind([]Binding{{Keys, "wrap", []string{"w"}}})
	if !m.Equal(Default()) {
		t.Error("the default keys, written out, are not equal to themselves")
	}
	if m, _ = Bind([]Binding{{Keys, "wrap", nil}}); m.Equal(Default()) {
		t.Error("a map is equal to one that has a key more")
	}
}

// The default keys, bound as if the file had them all, are no mistake, and
// none hides another.
func TestDefaultKeysAreRight(t *testing.T) {
	var bs []Binding
	for _, d := range Defs() {
		bs = append(bs, Binding{d.Table, string(d.Action), d.Keys})
	}
	m, ps := Bind(bs)
	if len(ps) > 0 || len(m.Shadows()) > 0 {
		t.Errorf("problems %+v, hidden keys %+v", ps, m.Shadows())
	}
}

func TestLookup(t *testing.T) {
	m, ps := Bind([]Binding{
		{Keys, "next-file", []string{"n", "f"}}, // n is the diff's next-comment
		{KeysList, "fold", []string{"s"}},       // s is send
	})
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	for _, tt := range []struct {
		key  string
		in   Place
		want Action
	}{
		{"j", InDiff, Down}, {"down", InList, Down}, {"j", InPopup, Down}, {"j", InKeyList, Down},
		// A pane takes its own keys and never the other's.
		{"c", InDiff, Comment}, {"c", InList, ""}, {"c", InPopup, ""},
		{"l", InDiff, ScrollRight}, {"l", InList, Unfold},
		// A pane's key hides that of [keys] in that pane only.
		{"n", InDiff, NextComment}, {"n", InList, NextFile}, {"n", InPopup, NextFile}, {"f", InDiff, NextFile},
		{"s", InDiff, Send}, {"s", InList, Fold}, {"s", InPopup, Send},
		{"h", InList, ""},
		// Nothing takes the cursor out of a text box by mistake.
		{"tab", InDiff, Focus}, {"tab", InText, ""}, {"esc", InText, Escape},
		// The list of keys has two keys and an action of its own.
		{"w", InDiff, Wrap}, {"w", InKeyList, WhatsNew},
		{"z", InDiff, ListHide}, {"z", InKeyList, FoldSection},
		{"space", InDiff, SelectDown}, {"space", InKeyList, ScrollPage},
		// The fixed keys work everywhere, but where they write a character.
		{"q", InList, Quit}, {"?", InDiff, KeyList}, {"tab", InDiff, Focus}, {"ctrl+c", InPopup, Interrupt},
		{"enter", InText, Enter}, {"shift+enter", InText, NewLine}, {"esc", InText, Escape}, {"ctrl+c", InText, Interrupt},
		{"q", InText, ""}, {"?", InText, ""}, {"s", InText, ""}, {"ctrl+u", InText, ""},
		// The list of commits stretches a range as the diff does. Above the list
		// of branches a letter is text, and the arrows move below it.
		{"v", InCommits, Select}, {"v", InPopup, ""}, {"j", InCommits, Down}, {"c", InCommits, ""},
		{"j", InFilter, ""}, {"down", InFilter, Down}, {"pgup", InFilter, PageUp}, {"down", InText, ""},
		{"q", InFilter, ""}, {"tab", InFilter, ""}, {"esc", InFilter, Escape}, {"ctrl+u", InFilter, ""},
		// The settings change a value to the side, and have letters of their own.
		{"l", InSettings, ScrollRight}, {"left", InSettings, ScrollLeft}, {"j", InSettings, Down}, {",", InSettings, Settings},
		{"s", InSettings, SaveSettings}, {"r", InSettings, RevertSettings}, {"e", InSettings, EditConfig}, {"y", InSettings, Copy}, {"c", InSettings, ""},
		{"Y", InDiff, ""}, {"", InDiff, ""},
	} {
		got, ok := m.Lookup(tt.key, tt.in)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("Lookup(%q, %d) = %q, %v; want %q", tt.key, tt.in, got, ok, tt.want)
		}
		if tt.want != "" && !m.Is(tt.key, tt.want, tt.in) {
			t.Errorf("Is(%q, %q, %d) is false", tt.key, tt.want, tt.in)
		}
	}

	if got := m.Live(NextFile, InDiff); !slices.Equal(got, []string{"f"}) {
		t.Errorf("the keys of next-file in the diff are %q", got)
	}
	if got := m.Live(Send, InList); len(got) > 0 || m.Hint(Send, InList) != "" {
		t.Errorf("send has the keys %q in the list, all hidden", got)
	}
	if got := m.Live(Up, InFilter); !slices.Equal(got, []string{"up"}) {
		t.Errorf("the keys that go up below a filter are %q", got)
	}
	if got := m.Hint(ScopeNext, InDiff) + " " + m.Hint(Quit, InDiff); got != "⇧tab q" {
		t.Errorf("the hints are %q", got)
	}
	var hidden []string
	for _, s := range m.Shadows() {
		hidden = append(hidden, s.Key+" "+s.By.Name()+" "+s.Hidden.Name())
	}
	if want := []string{"n keys.diff.next-comment keys.next-file", "s keys.list.fold keys.send"}; !slices.Equal(hidden, want) {
		t.Errorf("the hidden keys are %q, want %q", hidden, want)
	}
	if !m.Changed(NextFile) || m.Changed(Send) {
		t.Error("Changed does not tell the action that was bound")
	}
}

func TestZeroMap(t *testing.T) {
	var m Map
	if a, _ := m.Lookup("q", InDiff); a != Quit {
		t.Errorf("q is %q", a)
	}
	if a, ok := m.Lookup("j", InDiff); ok {
		t.Errorf("j is %q", a)
	}
}

func TestUnbind(t *testing.T) {
	m, ps := Bind([]Binding{
		{Keys, "quit-discard", []string{}},
		{KeysDiff, "edit", []string{"Q"}},
	})
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if a, _ := m.Lookup("Q", InList); a != "" {
		t.Errorf("Q is %q in the list", a)
	}
	if a, _ := m.Lookup("Q", InDiff); a != Edit {
		t.Errorf("Q is %q in the diff", a)
	}
}

func TestBindProblems(t *testing.T) {
	one := func(name string, keys ...string) []Binding {
		table, action := Keys, strings.TrimPrefix(name, "keys.")
		for _, t := range []Table{KeysDiff, KeysList} {
			if a, ok := strings.CutPrefix(name, string(t)+"."); ok {
				table, action = t, a
			}
		}
		return []Binding{{table, action, keys}}
	}
	all := func(bs ...[]Binding) []Binding { return slices.Concat(bs...) }
	for _, tt := range []struct {
		name string
		give []Binding
		// want is each problem: its name, the binding and key it is at, and a
		// part of the reason or the suggestion.
		want []string
		// keys are what some actions have in the end.
		keys map[Action]string
	}{
		{"unknown", one("keys.snd", "x"), []string{"keys.snd 0 -1 not an action|keys.send"}, nil},
		{"in another table", one("keys.comment", "x"), []string{"keys.comment 0 -1 not an action of [keys]|keys.diff.comment"}, nil},
		{"a fixed action", one("keys.quit", "x"), []string{"keys.quit 0 -1 cannot be changed|"}, nil},
		{"a fixed key", one("keys.send", "x", "q"), []string{"keys.send 0 1 its key is a fixed key: q quits|"}, map[Action]string{Send: "s"}},
		{"another fixed key", one("keys.send", "shift+enter"), []string{"keys.send 0 0 its key is a fixed key|"}, nil},
		{"twice", one("keys.send", "x", "x"), []string{"keys.send 0 1 in the list twice|"}, map[Action]string{Send: "s"}},
		{"the other pane's key", one("keys.list.fold", "c"), nil, map[Action]string{Fold: "c"}},
		{"a key of [keys]", one("keys.diff.comment", "j"), nil, map[Action]string{Comment: "j", Down: "j down"}},

		// Both are told, also the one that is not in the file.
		{"the same table", one("keys.diff.edit", "c"),
			[]string{"keys.diff.comment 0 0 taken in the same table|", "keys.diff.edit 0 0 taken in the same table|"},
			map[Action]string{Edit: "e", Comment: "c"}},
		{"swapped", all(one("keys.diff.edit", "c"), one("keys.diff.comment", "e")), nil, map[Action]string{Edit: "c", Comment: "e"}},
		{"both in the file", all(one("keys.diff.edit", "x"), one("keys.diff.comment", "y", "x")),
			[]string{"keys.diff.comment 1 1 taken|", "keys.diff.edit 0 0 taken|"}, map[Action]string{Edit: "e", Comment: "c", FoldFile: "x"}},

		// edit is back at e, which find was given.
		{"a default that is taken", all(one("keys.diff.edit", "enter"), one("keys.diff.find", "e")),
			[]string{"keys.diff.edit 0 0 a fixed key|", "keys.diff.find 1 0 \"e\" is also keys.diff.edit|"},
			map[Action]string{Edit: "e", Find: "ctrl+f"}},
		// edit and comment fall first, and then find and select.
		{"defaults that are taken in turn", all(one("keys.diff.edit", "x"), one("keys.diff.comment", "x"), one("keys.diff.find", "e", "y"), one("keys.diff.select", "ctrl+f")),
			[]string{"keys.diff.comment 1 0 taken|", "keys.diff.edit 0 0 taken|", "keys.diff.find 2 0 taken|", "keys.diff.select 3 0 taken|"},
			map[Action]string{Edit: "e", Comment: "c", Find: "ctrl+f", Select: "v"}},

		// Those that came later leave a key to what the file has it do.
		{"a key of a later action", one("keys.diff.comment", "x"), nil, map[Action]string{Comment: "x", FoldFile: "", FoldFiles: "Z"}},
		{"and in any pane", one("keys.send", "Z", "s"), nil, map[Action]string{Send: "Z s", FoldFile: "x", FoldFiles: ""}},
		{"but in the list", one("keys.list.fold", "x"), nil, map[Action]string{Fold: "x", FoldFile: "x"}},
		{"a later action and another", all(one("keys.diff.comment", "x"), one("keys.diff.fold-file", "x")),
			[]string{"keys.diff.comment 0 0 taken|", "keys.diff.fold-file 1 0 taken|"}, map[Action]string{Comment: "c", FoldFile: "x"}},

		// whats-new meets only what the list of keys reads.
		{"whats-new and a pane", one("keys.whats-new", "s"), nil, map[Action]string{WhatsNew: "s", Send: "s"}},
		{"whats-new and a move", one("keys.whats-new", "j"), []string{"keys.whats-new 0 0 \"j\" is also keys.down in the list of keys|"}, map[Action]string{WhatsNew: "w", Down: "j down"}},
		{"whats-new and the list's own", one("keys.whats-new", "space"), []string{"keys.whats-new 0 0 a fixed key|"}, nil},
		{"whats-new and a fixed key", one("keys.whats-new", "?"), []string{"keys.whats-new 0 0 a fixed key|"}, nil},
		{"a move on whats-new", all(one("keys.wrap", "x"), one("keys.down", "w")), []string{"keys.down 1 0 also keys.whats-new in the list of keys|"}, map[Action]string{Down: "j down", Wrap: "x"}},
		{"a move on the list's own", one("keys.down", "space"), nil, map[Action]string{Down: "space"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, ps := Bind(tt.give)
			if len(ps) != len(tt.want) {
				t.Fatalf("got the problems %+v, want %d", ps, len(tt.want))
			}
			slices.SortFunc(ps, func(a, b Problem) int { return strings.Compare(a.Name, b.Name) })
			for i, p := range ps {
				f := strings.SplitN(tt.want[i], " ", 4)
				reason, mean, _ := strings.Cut(f[3], "|")
				at := strings.Join([]string{p.Name, strconv.Itoa(p.Binding), strconv.Itoa(p.Key)}, " ")
				if at != strings.Join(f[:3], " ") || !strings.Contains(p.Reason, reason) || p.DidYouMean != mean {
					t.Errorf("got %+v, want %q", p, tt.want[i])
				}
			}
			for a, want := range tt.keys {
				if got := strings.Join(m.Bound(a), " "); got != want {
					t.Errorf("%s has %q, want %q", a, got, want)
				}
			}
			for _, d := range Defs() {
				if len(m.Bound(d.Action)) == 0 && !slices.Contains(later(), d.Action) {
					t.Errorf("%s has no key", d.Name())
				}
			}
		})
	}
}

func TestCheckKey(t *testing.T) {
	for _, tt := range []struct {
		key  string
		ok   bool
		mean string
	}{
		{"a", true, ""}, {"A", true, ""}, {"[", true, ""}, {"+", true, ""}, {"-", true, ""}, {"é", true, ""},
		{"space", true, ""}, {"f12", true, ""}, {"pgup", true, ""},
		{"ctrl+u", true, ""}, {"alt+left", true, ""}, {"shift+tab", true, ""}, {"ctrl++", true, ""}, {"ctrl+shift+y", true, ""},

		{"", false, ""},
		{" ", false, `"space"`},
		{"PageUp", false, `"pgup"`}, {"PgDn", false, `"pgdown"`}, {"page-down", false, `"pgdown"`},
		{"shift+y", false, `"Y"`}, {"shift+Y", false, `"Y"`},
		{"ctrl+Y", false, `"ctrl+shift+y"`}, {"shift+ctrl+u", false, `"ctrl+shift+u"`},
		{"Ctrl+u", false, `"ctrl+u"`}, {"ctrl-u", false, `"ctrl+u"`}, {"ctrl--", false, `"ctrl+-"`}, {"option+x", false, `"alt+x"`},
		{"spcae", false, `"space"`},
		{"ctrl+i", false, ""}, {"ctrl+m", false, ""}, {"ctrl+[", false, ""},
		{"shift+1", false, ""}, // what it types depends on the keyboard
		{"cmd+s", false, ""}, {"ctrl+ctrl+a", false, ""}, {"gg", false, ""}, {"\t", false, ""}, {"\u0301", false, ""}, {"\xff", false, ""},

		{"enter", false, ""}, {"Escape", false, ""}, {"return", false, ""}, {"q", false, ""},
		{"ctrl+C", false, `"ctrl+shift+c"`}, // not the fixed key
	} {
		reason, mean := checkKey(tt.key)
		if (reason == "") != tt.ok || mean != tt.mean {
			t.Errorf("checkKey(%q) = %q, %q; want ok=%v, %q", tt.key, reason, mean, tt.ok, tt.mean)
		}
	}
}

func TestLabel(t *testing.T) {
	for key, want := range map[string]string{
		"shift+tab": "⇧tab", "shift+enter": "⇧⏎", "enter": "enter", "up": "↑", "ctrl+left": "ctrl+←", "ctrl+shift+y": "ctrl+⇧y",
		"j": "j", "ctrl+u": "ctrl+u", "+": "+", "ctrl++": "ctrl++", "pgup": "pgup", "": "",
	} {
		if got := Label(key); got != want {
			t.Errorf("Label(%q) = %q, want %q", key, got, want)
		}
	}
}
