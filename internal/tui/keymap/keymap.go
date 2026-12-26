// Package keymap binds keys to actions by name. The screen asks which action
// a key press is, in the pane it is pressed in, and never compares keys
// itself, so every key but the fixed ones can be changed in the config file.
//
// A key is a string as Bubble Tea's KeyPressMsg.String gives it: "a", "A",
// "space", "ctrl+u", "shift+tab". This package needs nothing else of Bubble
// Tea, so it does not import it.
package keymap

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/babarot/rexiew/internal/near"
)

// Map is the keys of every action. It does not change once made, so it can be
// copied and read from anywhere. Default makes one; the zero value has only
// the fixed keys.
type Map struct{ keys map[Action][]string }

// Default is the map with the default keys.
func Default() Map {
	m := Map{keys: map[Action][]string{}}
	for _, d := range Defs() {
		m.keys[d.Action] = d.Keys
	}
	return m
}

// Lookup tells which action the press of key is in a place. The fixed keys
// come first, then the table of the place, then [keys].
func (m Map) Lookup(key string, in Place) (Action, bool) {
	for _, f := range fixedIn(in) {
		if f.Key == key {
			return f.Action, true
		}
	}
	if in.writes() {
		return "", false
	}
	var anywhere Action
	for _, d := range Defs() {
		if !slices.Contains(m.keys[d.Action], key) {
			continue
		}
		switch {
		case d.own(in):
			return d.Action, true
		case d.Table == Keys && !d.InKeyList:
			anywhere = d.Action
		}
	}
	return anywhere, anywhere != ""
}

// writes reports whether a letter is text there.
func (p Place) writes() bool { return p == InText || p == InFilter }

// fixedIn are the keys the config file does not change in a place.
func fixedIn(in Place) []FixedKey {
	out := slices.DeleteFunc(Fixed(), func(f FixedKey) bool {
		return f.InKeyList && in != InKeyList || in.writes() && !f.inText()
	})
	switch in {
	case InFilter:
		out = append(out, filterMoves...)
	case InSettings:
		out = append(out, settingsKeys...)
	case InComments:
		out = append(out, commentsKeys...)
	}
	return out
}

// own reports whether d is of the place itself rather than of anywhere.
func (d Def) own(in Place) bool {
	switch in {
	case InDiff:
		return d.Table == KeysDiff
	case InList:
		return d.Table == KeysList
	case InKeyList:
		return d.InKeyList
	case InComments:
		return d.Action == Edit || d.Action == Delete || d.Action == ScrollLeft || d.Action == ScrollRight
	case InCommits:
		return d.Action == Select
	case InSettings:
		return d.Action == ScrollLeft || d.Action == ScrollRight
	}
	return false
}

// inText reports whether a fixed key works in a text box: not one that writes
// a character there, nor tab, since leaving the box could lose sight of it.
func (f FixedKey) inText() bool { return len([]rune(f.Key)) > 1 && f.Action != Focus }

// Is reports whether the press of key is action a in a place.
func (m Map) Is(key string, a Action, in Place) bool {
	got, ok := m.Lookup(key, in)
	return ok && got == a
}

// Bound are the keys given to an action, whether or not they work in every
// place.
func (m Map) Bound(a Action) []string { return slices.Clone(m.keys[a]) }

// Live are the keys that do action a in a place, for the hints and the list
// of keys: those of Bound that nothing takes first there, or the fixed key.
func (m Map) Live(a Action, in Place) []string {
	var out []string
	for _, f := range fixedIn(in) {
		if f.Action == a && m.Is(f.Key, a, in) {
			out = append(out, f.Key)
		}
	}
	if in.writes() {
		return out
	}
	for _, k := range m.keys[a] {
		if m.Is(k, a, in) {
			out = append(out, k)
		}
	}
	return out
}

// Hint is the first key that does action a in a place, as a hint shows it,
// and empty when there is none, so that no hint is shown.
func (m Map) Hint(a Action, in Place) string {
	if ks := m.Live(a, in); len(ks) > 0 {
		return Label(ks[0])
	}
	return ""
}

// Equal reports whether both have the same keys for every action.
func (m Map) Equal(n Map) bool { return maps.EqualFunc(m.keys, n.keys, slices.Equal) }

// Changed reports whether an action has other keys than Bind gives it by itself.
func (m Map) Changed(a Action) bool {
	want := Default().keys[a]
	if slices.Contains(later(), a) {
		want = slices.DeleteFunc(want, func(k string) bool { return m.takes(k, a) })
	}
	return !slices.Equal(m.keys[a], want)
}

// Shadow is a key of [keys] that does something else in a pane, since the
// pane's table has it too and is read first. It is allowed, and told to the
// user, who may wonder why the key does nothing there.
type Shadow struct {
	Key string
	In  Place
	// By is the pane's action, which the key does there, and Hidden the
	// action of [keys].
	By, Hidden Def
}

// Shadows are the keys of [keys] that the tables of the panes hide.
func (m Map) Shadows() []Shadow {
	var out []Shadow
	defs := Defs()
	for _, by := range defs {
		in := InDiff
		switch by.Table {
		case Keys:
			continue
		case KeysList:
			in = InList
		}
		for _, k := range m.keys[by.Action] {
			for _, hidden := range defs {
				if hidden.Table == Keys && !hidden.InKeyList && slices.Contains(m.keys[hidden.Action], k) {
					out = append(out, Shadow{k, in, by, hidden})
				}
			}
		}
	}
	return out
}

// Binding is the keys the config file gives an action. An empty list takes
// every key away from it.
type Binding struct {
	Table Table
	Name  string
	Keys  []string
}

// Problem is a mistake in the bindings.
type Problem struct {
	// Name is the setting that is not used: keys.diff.comment.
	Name string
	// Binding is the index of the binding to look at, and Key the index of the
	// key in it, or -1 for all of it. AtName is set when the name is wrong
	// rather than the keys. The binding is another action's when Name is left
	// at its default, and that action took its key.
	Binding, Key int
	AtName       bool
	// Reason says what is wrong. DidYouMean is what to write instead, or
	// empty.
	Reason, DidYouMean string
}

// Bind is the default map with the bindings in place of the default keys. An
// action with a mistake keeps its default keys. When one of those is a key
// that another action was given, that one goes back to its default as well,
// since each key does one thing, and is a problem of its own.
func Bind(bindings []Binding) (Map, []Problem) {
	b := binder{m: Default(), from: map[Action]int{}, told: map[Action]bool{}}
	for i, bd := range bindings {
		b.bind(i, bd)
	}
	b.giveWay()
	for first := true; b.settle(bindings, first); first = false {
	}
	b.giveWay() // what took a key can have its default again
	return b.m, b.problems
}

// later are the actions that came after the config files people have.
func later() []Action { return []Action{FoldFile, FoldFiles} }

// giveWay takes a default key from an action of later when the file gave that key to
// another one that the diff reads: a new version is not to break what someone chose.
func (b *binder) giveWay() {
	def := Default()
	for _, a := range later() {
		if _, ok := b.from[a]; !ok {
			b.m.keys[a] = slices.DeleteFunc(def.Bound(a), func(k string) bool { return b.m.takes(k, a) })
		}
	}
}

// takes reports whether the diff has a key for an action that is not a.
func (m Map) takes(key string, a Action) bool {
	return slices.ContainsFunc(Defs(), func(d Def) bool {
		return d.Action != a && d.Table != KeysList && !d.InKeyList && slices.Contains(m.keys[d.Action], key)
	})
}

type binder struct {
	m Map
	// from is the binding each action has its keys from; an action not in it
	// has its default ones.
	from map[Action]int
	// told are the actions with a problem, to tell of each once.
	told     map[Action]bool
	problems []Problem
}

func (b *binder) report(a Action, p Problem) {
	b.told[a] = true
	b.problems = append(b.problems, p)
}

// bind gives an action its keys, when they are all right by themselves.
func (b *binder) bind(i int, bd Binding) {
	name := string(bd.Table) + "." + bd.Name
	defs := Defs()
	at := slices.IndexFunc(defs, func(d Def) bool { return d.Table == bd.Table && string(d.Action) == bd.Name })
	if at < 0 {
		reason, mean := unknown(bd, defs)
		b.problems = append(b.problems, Problem{Name: name, Binding: i, Key: -1, AtName: true, Reason: reason, DidYouMean: mean})
		return
	}
	d, ok := defs[at], true
	for j, k := range bd.Keys {
		reason, mean := checkKey(k)
		if reason == "" && slices.Contains(bd.Keys[:j], k) {
			reason = strconv.Quote(k) + " is in the list twice"
		}
		if reason == "" && d.InKeyList {
			for _, f := range Fixed() {
				if f.InKeyList && f.Key == k {
					reason = "its key is a fixed key: " + k + " " + f.Does
				}
			}
		}
		if reason != "" && ok { // one problem for an action, at its first bad key
			b.report(d.Action, Problem{Name: name, Binding: i, Key: j, Reason: reason, DidYouMean: mean})
			ok = false
		}
	}
	if ok {
		b.m.keys[d.Action] = slices.Clone(bd.Keys)
		b.from[d.Action] = i
	}
}

// unknown tells what is wrong with a name that is no action of its table.
func unknown(bd Binding, defs []Def) (reason, didYouMean string) {
	for _, f := range Fixed() {
		if string(f.Action) == bd.Name && !f.InKeyList {
			return f.Key + " " + f.Does + ", and cannot be changed", ""
		}
	}
	var names []string
	for _, d := range defs {
		if string(d.Action) == bd.Name { // in another table
			return "not an action of [" + string(bd.Table) + "]", d.Name()
		}
		if d.Table == bd.Table {
			names = append(names, string(d.Action))
		}
	}
	if n, ok := near.Closest(bd.Name, names); ok {
		didYouMean = string(bd.Table) + "." + n
	}
	return "not an action", didYouMean
}

// clash is a key two actions have where one press would be both.
type clash struct {
	key  string
	a, b Def
}

func (b *binder) clashes() []clash {
	var out []clash
	defs := Defs()
	for i, x := range defs {
		for _, y := range defs[i+1:] {
			if !meet(x, y) {
				continue
			}
			for _, k := range b.m.keys[x.Action] {
				if slices.Contains(b.m.keys[y.Action], k) {
					out = append(out, clash{k, x, y})
				}
			}
		}
	}
	return out
}

// meet reports whether one press can be both actions: those of one table, but
// for an action of the list of keys, which meets only what else is read
// there.
func meet(x, y Def) bool {
	if x.InKeyList != y.InKeyList {
		other := x
		if x.InKeyList {
			other = y
		}
		return slices.Contains(keyListMoves, other.Action)
	}
	return x.Table == y.Table
}

// settle finds the clashes and sets the actions in them back to their default
// keys. It reports whether there were any: a default key may clash in turn.
// The default keys do not clash with each other, so every clash has an action
// that was given its keys, and this ends.
//
// The first time, both actions of a clash are a problem, also one the file
// does not name. After that only those that lose what the file gave them are.
func (b *binder) settle(bindings []Binding, first bool) bool {
	type fall struct {
		d       Def
		reasons []string
		at, key int
	}
	var falls []*fall
	add := func(d, other Def, key, where string) {
		at, ok := b.from[d.Action]
		if !ok {
			if at, ok = b.from[other.Action]; !ok {
				return
			}
		}
		i := slices.IndexFunc(falls, func(f *fall) bool { return f.d.Action == d.Action })
		if i < 0 {
			i = len(falls)
			falls = append(falls, &fall{d: d, at: at, key: slices.Index(bindings[at].Keys, key)})
		}
		falls[i].reasons = append(falls[i].reasons, fmt.Sprintf("%q is also %s%s", key, other.Name(), where))
	}
	clashes := b.clashes()
	for _, c := range clashes {
		x, y := c.a, c.b
		if x.InKeyList == y.InKeyList {
			add(x, y, c.key, "")
			add(y, x, c.key, "")
			continue
		}
		// Only one of the two is wrong here, as the same key is fine in the
		// panes: the action of the list of keys, or the other when that one
		// was not changed.
		if y.InKeyList {
			x, y = y, x
		}
		if _, ok := b.from[x.Action]; !ok {
			x, y = y, x
		}
		add(x, y, c.key, " in the list of keys")
	}
	def := Default()
	for _, f := range falls {
		_, given := b.from[f.d.Action]
		if !b.told[f.d.Action] && (first || given) {
			b.report(f.d.Action, Problem{Name: f.d.Name(), Binding: f.at, Key: f.key,
				Reason: "its key is taken in the same table: " + strings.Join(f.reasons, ", ")})
		}
		b.m.keys[f.d.Action] = def.keys[f.d.Action]
		delete(b.from, f.d.Action)
	}
	return len(clashes) > 0
}
