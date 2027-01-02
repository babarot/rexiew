// Package config reads rexiew's config file. It holds the one table of the
// settings, with the default and the allowed values of each.
//
// A mistake never keeps rexiew from starting: it runs in a pane that a layout
// opened, where a program that stopped would leave an empty pane that tells
// nothing. The setting with the mistake takes its default, the rest of the
// file is used, and the mistake is kept as a Problem to show.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/babarot/rexiew/internal/near"
	"github.com/babarot/rexiew/internal/tui/keymap"

	"github.com/babarot/rexiew/internal/replace"
)

// FileName is the config file in rexiew's config directory.
const FileName = "config.toml"

// SchemaURL is the JSON Schema of the config file, for editors. It is that of the
// last release: the one in main can have settings that no release knows yet, and
// one of a certain release would be left behind by an update.
const SchemaURL = "https://github.com/babarot/rexiew/releases/latest/download/config.schema.json"

const (
	// FirstNewFile is what NewFile was up to v0.3.0.
	FirstNewFile = "#:schema https://raw.githubusercontent.com/babarot/rexiew/main/docs/config.schema.json\n"
	// NewFile is a config file with no settings in it. It says where to find the
	// names of them, for an editor that does not know the schema.
	NewFile = "#:schema " + SchemaURL + "\n# All settings and keys, with their defaults:\n#   rexiew config reference\n"
)

// maxBytes is more than any config file needs. Finding the places in a much
// larger one would keep the screen waiting.
const maxBytes = 64 << 10

// File is a config file as read.
type File struct {
	// Settings are ready to use whatever is wrong with the file.
	Settings Settings
	// Problems are in the order of the file.
	Problems Problems
	// Missing is set when there is no file, which is no mistake.
	Missing bool
	// Reading counts what a Follower tells, from 1. Of two that come out of
	// order, the higher one is how the file is.
	Reading int
}

// Problems are what is wrong with a file.
type Problems []Problem

// Errors counts the mistakes, without the warnings.
func (ps Problems) Errors() int {
	n := 0
	for _, p := range ps {
		if !p.Warning {
			n++
		}
	}
	return n
}

// Problem is something wrong in the file. What it quotes from the file is not
// fit to draw as it is; that is for the text package.
type Problem struct {
	// Setting is the setting that is not used, as diff.view, or empty when it
	// is the whole file.
	Setting string
	// Reason says what is wrong. DidYouMean is what to write instead, or
	// empty.
	Reason, DidYouMean string
	// Warning is set for what is allowed and used, but may surprise.
	Warning bool
	// Line and Column are from 1, the column in bytes, and 0 when the problem
	// has no place in the file. Width is how many bytes it is about, and
	// Source the line itself.
	Line, Column, Width int
	Source              string
}

// Message is the problem in one line, without its place.
func (p Problem) Message() string {
	s := p.Reason
	if p.Setting != "" {
		s = p.Setting + ": " + s
	}
	if p.DidYouMean != "" {
		s += "; did you mean " + p.DidYouMean + "?"
	}
	return s
}

// Load reads the config file at path. With no file there, every setting is at
// its default.
func Load(path string) File { return loaded(read(path)) }

// loaded is the file from what read gave.
func loaded(src []byte, err error) File {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return File{Settings: Default(), Missing: true}
	case err != nil:
		return File{Settings: Default(), Problems: Problems{{Reason: "cannot be read, " + useDefaults + ": " + err.Error()}}}
	}
	return Parse(src)
}

// What is used in place of a file that cannot be read at all: at the start, and
// while rexiew runs.
const (
	useDefaults = "so the defaults are used"
	useLast     = "so the settings from before are used"
)

// errDangling is for a path where settings were meant to be, so it is not a
// missing file.
var errDangling = errors.New("it is a link to a file that is not there")

// read reads a regular file: another, such as a pipe, could keep rexiew
// waiting before there is a screen.
func read(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, lerr := os.Lstat(path); lerr == nil {
			return nil, errDangling
		}
	}
	if err != nil {
		return nil, reason(err)
	}
	if fi.IsDir() {
		return nil, errors.New("it is a directory")
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("it is not a regular file")
	}
	if fi.Size() > maxBytes {
		return nil, errors.New("it is too large")
	}
	src, err := replace.ReadFile(path)
	return src, reason(err)
}

// reason is err without its paths, which are told anyway.
func reason(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}
	if le, ok := errors.AsType[*os.LinkError](err); ok { // of a rename
		return le.Err
	}
	return err
}

// Parse reads the contents of a config file. When it is not TOML, no setting
// of it is used.
func Parse(src []byte) File {
	src = bytes.TrimPrefix(src, []byte("\ufeff")) // some editors put it first
	r := reader{f: File{Settings: Default()}, lines: strings.Split(string(src), "\n")}
	var doc map[string]any
	if err := toml.Unmarshal(src, &doc); err != nil {
		p, s := Problem{Reason: err.Error()}, span{}
		if de, ok := errors.AsType[*toml.DecodeError](err); ok {
			p.Reason = de.Error()
			s.line, s.col = de.Position()
			s.width = 1
		}
		p.Reason = "not TOML, " + useDefaults + ": " + strings.TrimPrefix(p.Reason, "toml: ")
		r.report(p, s)
		return r.f
	}
	r.at = placesOf(src)
	r.settings(doc)
	if v, ok := doc["keys"]; ok {
		r.keys(v)
	}
	slices.SortStableFunc(r.f.Problems, func(a, b Problem) int {
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return a.Column - b.Column
	})
	return r.f
}

type reader struct {
	f     File
	at    places
	lines []string
}

func (r *reader) report(p Problem, s span) {
	p.Line, p.Column, p.Width = s.line, s.col, s.width
	if s.line > 0 && s.line <= len(r.lines) {
		p.Source = strings.TrimSuffix(r.lines[s.line-1], "\r")
	}
	r.f.Problems = append(r.f.Problems, p)
}

// settings reads every table but [keys].
func (r *reader) settings(doc map[string]any) {
	all := All()
	for _, table := range slices.Sorted(maps.Keys(doc)) {
		if table == "keys" {
			continue
		}
		v := doc[table]
		if !slices.Contains(keysOf(""), table) {
			r.report(Problem{Setting: name(table), Reason: "not a setting", DidYouMean: similar("", table)}, r.at.key(table))
			continue
		}
		t, ok := v.(map[string]any)
		if !ok {
			r.report(Problem{Setting: table, Reason: "must be a table of settings, not " + show(v)}, r.at.value(table))
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(t)) {
			i := slices.IndexFunc(all, func(d Setting) bool { return d.Name == table+"."+key })
			if i < 0 {
				r.report(Problem{Setting: name(table, key), Reason: "not a setting", DidYouMean: similar(table, key)}, r.at.key(table, key))
				continue
			}
			if reason, mean := all[i].set(&r.f.Settings, t[key]); reason != "" {
				r.report(Problem{Setting: all[i].Name, Reason: reason, DidYouMean: mean}, r.at.value(table, key))
			}
		}
	}
}

// similar is the setting meant by a name that is none: one spelled nearly so
// in the same table, or the same name in another.
func similar(table, key string) string {
	if n, ok := near.Closest(key, keysOf(table)); ok {
		if table == "" {
			return n
		}
		return table + "." + n
	}
	for _, d := range All() {
		if strings.HasSuffix(d.Name, "."+key) {
			return d.Name
		}
	}
	return ""
}

// keys reads [keys] and the tables in it.
func (r *reader) keys(v any) {
	t, ok := v.(map[string]any)
	if !ok {
		r.report(Problem{Setting: "keys", Reason: "must be a table of keys, not " + show(v)}, r.at.value("keys"))
		return
	}
	var bindings []keymap.Binding
	var paths [][]string
	add := func(table keymap.Table, t map[string]any, path ...string) {
		for _, action := range slices.Sorted(maps.Keys(t)) {
			full := append(slices.Clone(path), action)
			if _, ok := t[action].(map[string]any); ok && table == keymap.Keys {
				continue // read below
			}
			keys, i, reason, mean := keyList(t[action])
			if reason != "" {
				r.report(Problem{Setting: name(full...), Reason: reason, DidYouMean: mean}, r.at.item(i, full...))
				continue
			}
			bindings = append(bindings, keymap.Binding{Table: table, Name: action, Keys: keys})
			paths = append(paths, full)
		}
	}
	panes := map[string]keymap.Table{"diff": keymap.KeysDiff, "list": keymap.KeysList}
	rest := maps.Clone(t)
	for _, sub := range slices.Sorted(maps.Keys(t)) {
		inner, isTable := t[sub].(map[string]any)
		table, isPane := panes[sub]
		switch {
		case isPane && isTable:
			add(table, inner, "keys", sub)
		case isPane:
			r.report(Problem{Setting: name("keys", sub), Reason: "must be a table of keys, not " + show(t[sub])}, r.at.value("keys", sub))
		case isTable:
			p := Problem{Setting: name("keys", sub), Reason: "must be a list of keys, not a table"}
			if !slices.ContainsFunc(keymap.Defs(), func(d keymap.Def) bool { return d.Table == keymap.Keys && string(d.Action) == sub }) {
				p.Reason = "not a table of keys, only keys.diff and keys.list are"
				if n, ok := near.Closest(sub, []string{"diff", "list"}); ok {
					p.DidYouMean = "keys." + n
				}
			}
			r.report(p, r.at.key("keys", sub))
		default:
			continue
		}
		delete(rest, sub)
	}
	add(keymap.Keys, rest, "keys")

	m, problems := keymap.Bind(bindings)
	r.f.Settings.Keys = m
	for _, p := range problems {
		path := paths[p.Binding]
		s := r.at.item(p.Key, path...)
		if p.AtName {
			s = r.at.key(path...)
		}
		setting := p.Name
		if p.AtName {
			setting = name(path...)
		}
		r.report(Problem{Setting: setting, Reason: p.Reason, DidYouMean: p.DidYouMean}, s)
	}
	for _, sh := range m.Shadows() {
		// At the pane's key when the file has it, else at the one it hides.
		s := r.at.item(slices.Index(m.Bound(sh.By.Action), sh.Key), strings.Split(sh.By.Name(), ".")...)
		if s.line == 0 {
			s = r.at.item(slices.Index(m.Bound(sh.Hidden.Action), sh.Key), strings.Split(sh.Hidden.Name(), ".")...)
		}
		pane := "the diff"
		if sh.In == keymap.InList {
			pane = "the list of files"
		}
		r.report(Problem{Setting: sh.Hidden.Name(), Warning: true,
			Reason: fmt.Sprintf("%q does %s in %s, which reads its own keys first", sh.Key, sh.By.Name(), pane)}, s)
	}
}

// keyList reads the keys of an action: a list of them, or one alone. When it
// is neither, i is the item that is wrong, or -1.
func keyList(v any) (keys []string, i int, reason, didYouMean string) {
	switch v := v.(type) {
	case string:
		return []string{v}, -1, "", ""
	case []any:
		keys = []string{}
		for i, item := range v {
			k, ok := item.(string)
			if !ok {
				if n, ok := item.(int64); ok && n >= 0 && n <= 9 {
					didYouMean = strconv.Quote(strconv.FormatInt(n, 10)) // [1] for the key 1
				}
				return nil, i, "must be a key in quotes, not " + show(item), didYouMean
			}
			keys = append(keys, k)
		}
		return keys, -1, "", ""
	}
	return nil, -1, "must be a list of keys, not " + show(v), ""
}

var bare = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// name is a path as TOML writes it.
func name(path ...string) string {
	out := make([]string, len(path))
	for i, p := range path {
		if out[i] = p; !bare.MatchString(p) {
			out[i] = strconv.Quote(p)
		}
	}
	return strings.Join(out, ".")
}
