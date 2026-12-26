package keyhelp

import (
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

type sectionID uint8

const (
	none sectionID = iota
	diffPane
	fileList
	anywhere
	writing
	popup
	thisList
	mouse
)

// section is the keys of one place. When they do not work where the popup was
// opened, why tells the reason.
type section struct {
	id         sectionID
	title, why string
	rows       []row
}

// row is what one key does, or several keys do.
type row struct {
	keys []string
	does string
	// changed is set when the keys are not the default ones, and notes tell
	// why they are not those of the config file, or do nothing here.
	changed bool
	notes   []string
}

func here(k Keys) sectionID {
	if k.From == keymap.InList && !k.Narrow {
		return fileList
	}
	return diffPane
}

// place is the pane whose keys are read first.
func (k Keys) place() keymap.Place {
	if here(k) == fileList {
		return keymap.InList
	}
	return keymap.InDiff
}

// sections are the sections with anything in them, the one of the pane first.
//
// What an action does is told by the table of the actions. Here are only the
// words for what has no action of its own: the fixed keys, which do another
// thing in each place, and the mouse.
func (k Keys) sections() []section {
	at := here(k)
	all := []section{
		{id: diffPane, title: "the diff pane", rows: append(k.table(keymap.KeysDiff),
			k.fixed([]string{"enter"}, part{"comment on the lines chosen, or the line", keymap.Comment}, part{"open a fold", ""})...)},
		{id: fileList, title: "the file list", rows: slices.Concat(k.table(keymap.KeysList),
			k.fixed(k.moves(keymap.InList), part{"move, opening the file", ""}),
			k.fixed([]string{"enter"}, part{"a folder: fold or unfold", ""}, part{"a file: go to its diff", ""}))},
		{id: anywhere, title: "anywhere", rows: slices.Concat(k.anywhere(),
			k.focus(),
			k.named(keymap.KeyList, "?", part{"this list", ""}),
			k.named(keymap.Quit, "q", part{"quit", ""}, part{"unsent comments are kept", keymap.Comment}),
			k.named(keymap.Escape, "esc", part{"clear, close, cancel", ""}),
			k.named(keymap.Interrupt, "ctrl+c", part{"quit at once", ""}))},
		{id: writing, title: "writing a comment", rows: slices.Concat(
			k.fixed([]string{"enter"}, part{"save", keymap.Comment}),
			k.fixed([]string{"shift+enter"}, part{"new line", keymap.Comment}),
			k.fixed([]string{"esc"}, part{"cancel", keymap.Comment}))},
		{id: popup, title: "a popup", rows: slices.Concat(
			k.fixed(k.moves(keymap.InPopup), part{"move", ""}),
			k.fixed([]string{"enter"}, part{"choose", ""}),
			k.fixed([]string{"1-9"}, part{"choose by number", keymap.SendTo}),
			k.fixed(k.Map.Bound(keymap.Select), part{"commits: a range of them", keymap.CommitPick}),
			k.fixed(k.first(keymap.InSettings, keymap.ScrollLeft, keymap.ScrollRight), part{"settings: change the value", keymap.Settings}),
			k.fixed([]string{"s"}, part{"settings: save", keymap.Settings}),
			k.fixed([]string{"r"}, part{"settings: drop what is not saved", keymap.Settings}),
			k.fixed([]string{"e"}, part{"settings: edit the file", keymap.Settings}),
			k.fixed(k.first(keymap.InComments, keymap.ScrollRight, keymap.ScrollLeft), part{"comments: open a reply, fold it", keymap.Comments}),
			k.fixed([]string{"D"}, part{"comments: dismiss all that were sent", keymap.Comments}),
			k.fixed([]string{"type"}, part{"base branch: filter, or a revision", keymap.BasePick}),
			k.fixed([]string{"esc"}, part{"close", ""}))},
		{id: thisList, title: "this list", rows: slices.Concat(
			k.fixed(k.moves(keymap.InKeyList), part{"scroll", ""}),
			k.fixed(append([]string{"space"}, k.first(keymap.InKeyList, keymap.PageDown)...), part{"ten rows down", ""}),
			k.fixed(k.first(keymap.InKeyList, keymap.PageUp), part{"ten rows up", ""}),
			k.fixed(k.first(keymap.InKeyList, keymap.HalfDown), part{"five rows down", ""}),
			k.fixed(k.first(keymap.InKeyList, keymap.HalfUp), part{"five rows up", ""}),
			k.fixed([]string{"z", "enter"}, part{"fold or unfold a section", ""}),
			k.inKeyList(),
			k.fixed([]string{"esc", "?", "q"}, part{"close", ""}))},
		{id: mouse, title: "mouse", rows: slices.Concat(
			k.fixed([]string{"click"}, part{"a row: cursor", ""}, part{"a pane: focus", keymap.Focus}, part{"a header: tab, scope", keymap.ScopeNext}),
			k.twice(),
			k.fixed([]string{"click a fold"}, part{"open its lines", ""}),
			k.fixed([]string{"click a comment"}, part{"the cursor on it", keymap.Comment}, part{"again: edit it", keymap.Comment}),
			k.fixed([]string{"drag"}, part{"line numbers: select lines", keymap.Select}, part{"text: copy", DragCopy},
				part{"the border of a pane: resize", DragBorder}),
			k.fixed([]string{"click a link"}, part{"where it goes", ""}, part{"again: open it", ""}),
			k.fixed([]string{"wheel"}, part{"a text: scroll", ""}, part{"a list: choose", ""}, part{"with shift: sideways", ""}),
			k.fixed([]string{"scrollbar"}, part{"↑ ↓: a line", ""}, part{"the track: jump, drag", ""}),
			k.fixed([]string{"click outside"}, part{"a popup: close", ""}))},
	}
	for i := range all {
		all[i].why = k.why(all[i].id)
	}
	slices.SortStableFunc(all, func(a, b section) int {
		switch {
		case a.id == at && b.id != at:
			return -1
		case b.id == at && a.id != at:
			return 1
		}
		return 0
	})
	return slices.DeleteFunc(all, func(s section) bool { return len(s.rows) == 0 })
}

// why is why the keys of a section do nothing where the popup was opened, and
// empty when they work.
func (k Keys) why(id sectionID) string {
	switch id {
	case here(k), anywhere, thisList, mouse:
		return ""
	case writing:
		return "only while writing"
	case popup:
		return "only in a popup"
	case fileList:
		if k.Narrow {
			return "not on a narrow screen"
		}
	}
	return "not in this pane"
}

// part is a part of what a row tells, when there is such an action. There
// always is for "", and for Focus where there are two panes to go between.
type part struct {
	does string
	of   keymap.Action
}

// fixed is a row for keys that no action is named for, and none when there is
// nothing to tell or no key.
func (k Keys) fixed(keys []string, parts ...part) []row {
	var does []string
	for _, p := range parts {
		if k.Narrow && (p.of == DragCopy || p.of == DragBorder) || !k.panes() && p.of == keymap.Focus {
			continue // only a wide screen has these
		}
		if p.of == "" || p.of == keymap.Focus || k.Exists(p.of) {
			does = append(does, p.does)
		}
	}
	if len(does) == 0 || len(keys) == 0 {
		return nil
	}
	return []row{{keys: keys, does: strings.Join(does, "; ")}}
}

// named is fixed for a fixed key that the config file may have tried to
// change.
func (k Keys) named(a keymap.Action, key string, parts ...part) []row {
	rows := k.fixed([]string{key}, parts...)
	for i := range rows {
		rows[i].notes = k.mistakes([]string{key}, func(p config.Problem) bool { return p.Setting == "keys."+string(a) })
	}
	return rows
}

// first is the first key of each action in a place, for rows that tell of
// several.
func (k Keys) first(in keymap.Place, actions ...keymap.Action) []string {
	var out []string
	for _, a := range actions {
		if live := k.Map.Live(a, in); len(live) > 0 {
			out = append(out, live[0])
		}
	}
	return out
}

func (k Keys) moves(in keymap.Place) []string { return k.first(in, keymap.Down, keymap.Up) }

// panes reports whether there is another pane to go to with the keys.
func (k Keys) panes() bool { return !k.Narrow && !k.Pull }

// twice is the row of the double click.
func (k Keys) twice() []row {
	parts := []part{{"a row: comment", keymap.Comment}}
	if k.Pull && !k.Narrow {
		parts = append(parts, part{"in the PR: to the line", ""})
	}
	return k.fixed([]string{"double click"}, parts...)
}

// focus is the row of the key to the other pane.
func (k Keys) focus() []row {
	if !k.panes() {
		return nil
	}
	return k.named(keymap.Focus, "tab", part{"the other pane", ""})
}

// table are the rows of the actions of a pane's table.
func (k Keys) table(t keymap.Table) []row {
	var out []row
	for _, d := range keymap.Defs() {
		if d.Table == t {
			out = append(out, k.action(d, k.Map.Bound(d.Action))...)
		}
	}
	return out
}

func (k Keys) inKeyList() []row {
	var out []row
	for _, d := range keymap.Defs() {
		if d.InKeyList {
			out = append(out, k.action(d, k.Map.Live(d.Action, keymap.InKeyList))...)
		}
	}
	return out
}

// anywhere are the rows of [keys], with the keys as they work in the pane. The
// tabs are one row after the first movements.
func (k Keys) anywhere() []row {
	var out, tabs []row
	var names []string
	after := 0
	for _, d := range keymap.Defs() {
		if d.Table != keymap.Keys || d.InKeyList {
			continue
		}
		if k.Narrow { // one pane, never side by side, and the list is a popup
			switch d.Action {
			case keymap.Split, keymap.ListPosition, keymap.ListGrow, keymap.ListShrink:
				continue
			case keymap.ListHide:
				d.Does = "open the file list"
			}
		}
		if k.Pull {
			beside := "info pane"
			if k.Narrow {
				beside = "list of the PR"
			}
			d.Does = strings.Replace(d.Does, "file list", beside, 1)
		}
		rows := k.action(d, k.Map.Live(d.Action, k.place()))
		switch d.Action {
		case keymap.TabChanges, keymap.TabAllFiles, keymap.TabPR:
			tabs = append(tabs, rows...)
			if len(rows) > 0 {
				names = append(names, strings.TrimSuffix(d.Does, " tab"))
			}
			continue
		}
		out = append(out, rows...)
		if d.Action == keymap.Down || d.Action == keymap.Up {
			after = len(out)
		}
	}
	// Each has a row of its own when one row could not tell which key is whose,
	// or which one a mark or a note is about.
	plain := !slices.ContainsFunc(tabs, func(r row) bool {
		return len(r.keys) != 1 || len(r.notes) > 0 || r.changed != tabs[0].changed
	})
	if plain && len(tabs) > 1 {
		one := row{does: strings.Join(names, ", ") + " tab", changed: tabs[0].changed}
		for _, t := range tabs {
			one.keys = append(one.keys, t.keys...)
		}
		tabs = []row{one}
	}
	return slices.Insert(out, after, tabs...)
}

// action is the row of an action with the keys that do it here, and none for
// one that has no keys, unless the config file has a mistake about it.
func (k Keys) action(d keymap.Def, live []string) []row {
	if !k.Exists(d.Action) {
		return nil
	}
	bound := k.Map.Bound(d.Action)
	notes := k.mistakes(bound, func(p config.Problem) bool {
		return p.Setting == d.Name() || p.DidYouMean == d.Name()
	})
	if len(bound) == 0 && len(notes) == 0 {
		return nil
	}
	for _, s := range k.Map.Shadows() {
		if s.Hidden.Action == d.Action && s.In == k.place() {
			pane := "the diff pane"
			if s.In == keymap.InList {
				pane = "the file list"
			}
			notes = append(notes, s.Key+" here is "+string(s.By.Action)+" ("+pane+" reads its own keys first)")
		}
	}
	return []row{{keys: live, does: d.Does, changed: k.Map.Changed(d.Action), notes: notes}}
}

// mistakes are the notes on the mistakes in the config file that are about a
// key, with the keys that are used in place of what is written there.
func (k Keys) mistakes(used []string, about func(config.Problem) bool) []string {
	var out []string
	for _, p := range k.Problems {
		if p.Warning || !about(p) { // the warnings are the keys a pane takes, told as such
			continue
		}
		note := "config.toml: " + p.Setting + ": " + p.Reason
		switch len(used) {
		case 0:
			note += "; it has no key"
		case 1:
			note += "; " + used[0] + " is used"
		default:
			note += "; " + strings.Join(used, " and ") + " are used"
		}
		if p.DidYouMean != "" {
			note += " (did you mean " + p.DidYouMean + "?)"
		}
		out = append(out, note)
	}
	return out
}
