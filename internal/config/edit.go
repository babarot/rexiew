package config

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// Change is a setting to save.
type Change struct {
	// Name is the setting, as diff.view.
	Name string
	// Value is what Setting.Get returns, or nil to take the setting out of the
	// file, which leaves it at its default.
	Value any
}

// ErrNotTOML is the error of Save for a file that does not parse. Where a
// setting belongs in it cannot be told, so it is left to the user.
var ErrNotTOML = errors.New("it has a mistake that keeps it from being read as TOML; correct that first")

// edit is src with the changes in it and every other byte as it was. A setting
// that the file does not have and that gets its default is not added.
func edit(src []byte, changes []Change) ([]byte, error) {
	mark := []byte("\ufeff")
	src, marked := bytes.CutPrefix(src, mark)
	want, err := decode(src)
	if err != nil {
		return nil, ErrNotTOML
	}
	out := src
	for _, c := range changes {
		d, ok := Find(c.Name)
		if !ok {
			return nil, fmt.Errorf("%s: not a setting that can be saved", c.Name)
		}
		if c.Value != nil {
			s := Default()
			if err := d.Set(&s, c.Value); err != nil {
				return nil, err
			}
		}
		if out, err = d.edit(out, c.Value); err != nil {
			return nil, err
		}
		if !d.expect(want, c.Value) {
			return nil, d.byHand()
		}
	}
	// What is written must read as the file did but for the changes. This
	// holds for every file known; if not, better write nothing.
	got, err := decode(out)
	if err != nil || !same(got, want) {
		return nil, errors.New("the change does not fit into it; make it by hand")
	}
	if marked {
		out = slices.Concat(mark, out)
	}
	return out, nil
}

func decode(src []byte) (map[string]any, error) {
	doc := map[string]any{}
	err := toml.Unmarshal(src, &doc)
	return doc, err
}

// expect makes the change in doc, a decoded file.
func (d Setting) expect(doc map[string]any, v any) bool {
	table, key := d.split()
	if doc[table] == nil {
		doc[table] = map[string]any{}
	}
	t, ok := doc[table].(map[string]any)
	if !ok {
		return false
	}
	_, there := t[key]
	switch {
	case v == nil:
		delete(t, key)
	case there || v != d.Get(Default()):
		t[key] = asRead(v)
	}
	return true
}

// same compares two decoded files. Whether an empty table is there makes no
// difference. They are compared as text, since nan is not equal to itself.
func same(a, b map[string]any) bool {
	for _, doc := range []map[string]any{a, b} {
		for name, v := range doc {
			if t, ok := v.(map[string]any); ok && len(t) == 0 {
				delete(doc, name)
			}
		}
	}
	return fmt.Sprintf("%#v", a) == fmt.Sprintf("%#v", b)
}

// byHand is the error for a file that has something else where the setting
// goes. What the user meant there is for them to say.
func (d Setting) byHand() error {
	return fmt.Errorf("%s cannot be put into it, as it has something else there; correct that by hand", d.Name)
}

// part is a range of bytes of the file.
type part struct{ start, end int }

// spot is where a setting is in a file, or where it would go.
type spot struct {
	// value is the value of the setting, and entry the key with it.
	value, entry part
	found        bool

	// line is a line to put the setting below, and dotted tells that its table
	// is written into each key there, as in diff.view.
	line   part
	dotted bool
	below  bool

	// inline is a table in braces, by its opening one, and entries what is in
	// it. When the setting was found there, at is its index.
	inline  int
	entries []part
	at      int
	braces  bool
}

// find looks for the setting in a file that parses. It is false when the file
// has something else in the place of the setting or of its table.
func (d Setting) find(src []byte) (s spot, ok bool) {
	table, key := d.split()
	own := []string{table, key}
	var parser unstable.Parser
	parser.Reset(src)
	of := func(r unstable.Range) part { return part{int(r.Offset), int(r.Offset + r.Length)} }
	names := func(n *unstable.Node) (path []string, last part) {
		for it := n.Key(); it.Next(); {
			path, last = append(path, string(it.Node().Data)), of(it.Node().Raw)
		}
		return path, last
	}
	hasPrefix := func(path, prefix []string) bool {
		return len(path) >= len(prefix) && slices.Equal(path[:len(prefix)], prefix)
	}
	// take notes the setting itself, unless it is not one value.
	take := func(kv *unstable.Node) bool {
		s.found, s.entry, s.value = true, of(kv.Raw), of(kv.Value().Raw)
		return kv.Value().Kind != unstable.Array && kv.Value().Kind != unstable.InlineTable
	}
	var in []string
	for parser.NextExpression() {
		e := parser.Expression()
		if e.Kind != unstable.KeyValue {
			path, last := names(e)
			if hasPrefix(path, own) || e.Kind == unstable.ArrayTable && slices.Equal(path, own[:1]) {
				return s, false
			}
			if in = path; slices.Equal(in, own[:1]) {
				s.line, s.below, s.dotted = last, true, false
			}
			continue
		}
		path, _ := names(e)
		path = slices.Concat(in, path)
		switch {
		case slices.Equal(path, own):
			if !take(e) {
				return s, false
			}
		case hasPrefix(path, own):
			return s, false
		case slices.Equal(path, own[:1]):
			if e.Value().Kind != unstable.InlineTable {
				return s, false
			}
			s.braces, s.inline = true, int(e.Value().Raw.Offset)
			for it := e.Value().Children(); it.Next(); {
				inner, _ := names(it.Node())
				inner = slices.Concat(path, inner)
				if slices.Equal(inner, own) {
					if !take(it.Node()) {
						return s, false
					}
					s.at = len(s.entries)
				} else if hasPrefix(inner, own) {
					return s, false
				}
				s.entries = append(s.entries, of(it.Node().Raw))
			}
		case hasPrefix(path, own[:1]) && len(in) < 2: // not in [diff.other]
			s.line, s.below, s.dotted = of(e.Raw), true, len(in) == 0
		}
	}
	return s, true
}

// edit is src with the setting at v, or without it when v is nil.
func (d Setting) edit(src []byte, v any) ([]byte, error) {
	s, ok := d.find(src)
	if !ok {
		return nil, d.byHand()
	}
	table, key := d.split()
	put := func(at part, text string) []byte { return slices.Concat(src[:at.start], []byte(text), src[at.end:]) }
	entry := key + " = " + literal(v)
	switch {
	case v == nil && !s.found:
		return src, nil
	case v == nil && s.braces:
		return s.cutInline(src), nil
	case v == nil:
		return s.cutLine(src), nil

	case s.found:
		old := Default()
		if reason, _ := d.set(&old, decodeValue(src[s.value.start:s.value.end])); reason == "" && d.Get(old) == v {
			return src, nil // written in another way, maybe, and meant so
		}
		return put(s.value, literal(v)), nil
	case v == d.Get(Default()):
		return src, nil

	case s.braces && len(s.entries) > 0:
		end := s.entries[len(s.entries)-1].end
		return put(part{end, end}, ", "+entry), nil
	case s.braces:
		return put(part{s.inline + 1, s.inline + 1}, " "+entry+" "), nil
	case s.below:
		if s.dotted {
			entry = table + "." + entry
		}
		start, end := lineOf(src, s.line)
		indent := src[start : start+len(src[start:])-len(bytes.TrimLeft(src[start:], " \t"))]
		entry = string(indent) + entry
		if src[end-1] != '\n' {
			return put(part{end, end}, eol(src)+entry), nil
		}
		return put(part{end, end}, entry+eol(src[start:end])), nil
	}
	nl := eol(src)
	gap := ""
	if len(src) > 0 && src[len(src)-1] != '\n' {
		gap = nl
	}
	if last := bytes.TrimRight(src, " \t\r\n"); len(last) > 0 && bytes.Count(src[len(last):], []byte("\n")) < 2 {
		gap += nl
	}
	return put(part{len(src), len(src)}, gap+"["+table+"]"+nl+entry+nl), nil
}

// decodeValue is one value as the decoder gives it.
func decodeValue(src []byte) any {
	doc, err := decode(slices.Concat([]byte("v = "), src))
	if err != nil {
		return nil
	}
	return doc["v"]
}

// eol is how lines end in src.
func eol(src []byte) string {
	if i := bytes.IndexByte(src, '\n'); i > 0 && src[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// lineOf is the lines that p is in, with the end of the last.
func lineOf(src []byte, p part) (start, end int) {
	start = bytes.LastIndexByte(src[:p.start], '\n') + 1
	if i := bytes.IndexByte(src[p.end:], '\n'); i >= 0 {
		return start, p.end + i + 1
	}
	return start, len(src)
}

// cutLine takes the setting out of its table, with its line unless there is a
// comment after it. That stays, as it can say more than what the value was.
func (s spot) cutLine(src []byte) []byte {
	start, end := lineOf(src, s.entry)
	if after := src[s.entry.end:end]; len(bytes.TrimSpace(after)) > 0 {
		start, end = s.entry.start, end-len(bytes.TrimLeft(after, " \t"))
	}
	return slices.Concat(src[:start], src[end:])
}

// cutInline takes the setting out of a table in braces, with the one comma that
// is then too many.
func (s spot) cutInline(src []byte) []byte {
	start, end := s.entry.start, s.entry.end
	last := s.at == len(s.entries)-1
	if s.at > 0 && last {
		before := s.entries[s.at-1].end
		if c := comma(src[before:start]); c >= 0 {
			c += before
			return slices.Concat(src[:c], src[c+1:start], src[end:])
		}
	}
	rest := src[end:]
	if c := comma(rest); c >= 0 {
		if c == 0 { // the space after it was between the two
			rest = bytes.TrimLeft(rest[1:], " \t")
		} else {
			rest = slices.Concat(rest[:c], rest[c+1:])
		}
	}
	return slices.Concat(src[:start], rest)
}

// comma is the index of a comma that has only space and comments before it, or
// -1.
func comma(src []byte) int {
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case ',':
			return i
		case '#':
			n := bytes.IndexByte(src[i:], '\n')
			if n < 0 {
				return -1
			}
			i += n
		case ' ', '\t', '\r', '\n':
		default:
			return -1
		}
	}
	return -1
}
