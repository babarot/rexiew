package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/near"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// Show is s as a config file, or with onlyChanged only what is not at its
// default, which is empty when all is.
func Show(s Settings, onlyChanged bool) string {
	var b strings.Builder
	def := Default()
	for _, t := range Tables() {
		var lines []string
		for _, d := range settingsOf(t.Name) {
			v := d.Get(s)
			if v == d.Get(def) && (onlyChanged || d.Optional) {
				continue
			}
			_, key := d.split()
			lines = append(lines, key+" = "+literal(v))
		}
		for _, d := range actionsOf(t.Name) {
			if !onlyChanged || s.Keys.Changed(d.Action) {
				lines = append(lines, string(d.Action)+" = "+literal(s.Keys.Bound(d.Action)))
			}
		}
		writeTable(&b, t.Name, "", lines)
	}
	return b.String()
}

// writeTable adds a table to a file, with nothing for one without lines.
func writeTable(b *strings.Builder, name, comment string, lines []string) {
	if len(lines) == 0 {
		return
	}
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	b.WriteString(comment + "[" + name + "]\n" + strings.Join(lines, "\n") + "\n")
}

func settingsOf(table string) []Setting {
	return slices.DeleteFunc(All(), func(d Setting) bool { t, _ := d.split(); return t != table })
}

func actionsOf(table string) []keymap.Def {
	return slices.DeleteFunc(keymap.Defs(), func(d keymap.Def) bool { return string(d.Table) != table })
}

// Reference tells what the settings do, as a config file that has each at its
// default. name narrows it to a table or to one setting, as in diff or
// diff.view; it is all of them when name is empty.
func Reference(name string) (string, error) {
	var b strings.Builder
	var names []string
	for _, t := range Tables() {
		names = append(names, t.Name)
		whole := name == "" || t.Name == name || strings.HasPrefix(t.Name, name+".")
		var lines []string
		for _, d := range settingsOf(t.Name) {
			names = append(names, d.Name)
			if whole || d.Name == name {
				if len(lines) > 0 {
					lines = append(lines, "")
				}
				lines = append(lines, d.reference())
			}
		}
		for _, d := range actionsOf(t.Name) {
			names = append(names, d.Name())
			if whole || d.Name() == name {
				lines = append(lines, fmt.Sprintf("%s = %s  # %s", d.Action, literal(d.Keys), d.Does))
			}
		}
		does := t.Does
		if t.Name == string(keymap.Keys) {
			does += " " + howToBind()
		}
		if !whole {
			does = ""
		}
		writeTable(&b, t.Name, comment(does), lines)
	}
	if b.Len() > 0 {
		return b.String(), nil
	}
	p := Problem{Setting: name, Reason: "not a setting"}
	if table, key, ok := strings.Cut(name, "."); ok {
		p.DidYouMean = similar(table, key)
	} else {
		p.DidYouMean = similar("", name)
	}
	if p.DidYouMean == "" || !slices.Contains(names, p.DidYouMean) {
		p.DidYouMean, _ = near.Closest(name, names)
	}
	return "", errors.New(p.Message())
}

// howToBind tells how the keys of an action are written.
func howToBind() string {
	var fixed []string
	for _, f := range keymap.Fixed() {
		if !f.InKeyList {
			fixed = append(fixed, f.Key)
		}
	}
	return `Each action has a list of keys, such as ["a", "A", "ctrl+u", "space", "pgup"], and [] leaves it without one. ` +
		"These keys are fixed: " + strings.Join(fixed, " ") + "."
}

// reference is the setting at its default, below what it does.
func (d Setting) reference() string {
	does := d.Does
	switch d.Kind {
	case Choice:
		does += " One of " + strings.Join(d.Values, ", ") + "."
	case Int:
		does += fmt.Sprintf(" A whole number, %d or more.", d.Min)
	case Bool, Text:
		// The value shows it.
	}
	_, key := d.split()
	line := key + " = " + literal(d.Get(Default()))
	if d.Optional {
		line = "# " + key + " = " + literal(d.Min)
	}
	return comment(does) + line
}

// comment is s as lines of comments, wrapped, with a line end after each.
func comment(s string) string {
	const width = 78
	var b strings.Builder
	line := "#"
	for w := range strings.FieldsSeq(s) {
		if len(line) > 1 && len(line)+1+len(w) > width {
			b.WriteString(line + "\n")
			line = "#"
		}
		line += " " + w
	}
	if len(line) > 1 {
		b.WriteString(line + "\n")
	}
	return b.String()
}

// Schema is the JSON Schema of the config file, by which an editor completes
// and checks it. It is of draft 7, which the editors know. It says less than
// Parse, as it knows nothing of keys that clash or of the commands.
func Schema() []byte {
	type object = map[string]any
	table := func(does string, properties object) object {
		return object{"type": "object", "description": does, "additionalProperties": false, "properties": properties}
	}
	tables := object{}
	for _, t := range Tables() {
		properties := object{}
		for _, d := range settingsOf(t.Name) {
			_, key := d.split()
			properties[key] = d.schema()
		}
		for _, d := range actionsOf(t.Name) {
			properties[string(d.Action)] = object{
				"description": d.Does, "default": d.Keys,
				"type": []string{"array", "string"}, "minLength": 1,
				"items": object{"type": "string", "minLength": 1}, "uniqueItems": true,
			}
		}
		parent := tables
		name := t.Name
		if outer, inner, ok := strings.Cut(t.Name, "."); ok { // comes after the outer one
			outside, _ := tables[outer].(object)
			parent, _ = outside["properties"].(object)
			name = inner
		}
		parent[name] = table(t.Does, properties)
	}
	root := table("The settings of rexiew.", tables)
	root["$schema"] = "http://json-schema.org/draft-07/schema#"
	root["$id"] = SchemaURL
	root["title"] = "rexiew " + FileName

	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		panic(err) // strings, numbers and maps of them always encode
	}
	return b.Bytes()
}

func (d Setting) schema() map[string]any {
	s := map[string]any{"description": d.Does}
	switch d.Kind {
	case Choice:
		s["type"], s["enum"] = "string", d.Values
	case Bool:
		s["type"] = "boolean"
	case Int:
		s["type"], s["minimum"] = "integer", d.Min
	case Text:
		s["type"] = "string"
	}
	if !d.Optional {
		s["default"] = d.Get(Default())
	}
	return s
}
