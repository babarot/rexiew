package config

import (
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// span is where something is in the file: the line and the byte in it, both
// from 1, and how many bytes long it is. The zero span is nowhere.
type span struct{ line, col, width int }

// places are where the keys and the values of a file are, by their path (see
// at). The decoder tells only where a file does not parse.
type places struct {
	keys, values map[string]span
	items        map[string][]span // the values of a list
}

// at is a path as places has it: the names joined by a character no key of a
// config file has.
func at(path ...string) string { return strings.Join(path, "\x00") }

// placesOf reads a file that is known to parse.
func placesOf(src []byte) places {
	p := places{map[string]span{}, map[string]span{}, map[string][]span{}}
	var parser unstable.Parser
	parser.Reset(src)
	where := func(n *unstable.Node) span {
		if n.Raw.Length == 0 {
			return span{}
		}
		s := parser.Shape(n.Raw)
		if s.End.Line != s.Start.Line {
			return span{s.Start.Line, s.Start.Column, 1}
		}
		return span{s.Start.Line, s.Start.Column, s.End.Column - s.Start.Column}
	}
	// key notes the parts of a key under a table, and is the path of the last.
	// A table is where it is first named.
	key := func(n *unstable.Node, table []string) []string {
		path := append([]string{}, table...)
		for it := n.Key(); it.Next(); {
			path = append(path, string(it.Node().Data))
			if _, ok := p.keys[at(path...)]; !ok {
				p.keys[at(path...)] = where(it.Node())
			}
		}
		return path
	}
	var value func(kv *unstable.Node, table []string)
	value = func(kv *unstable.Node, table []string) {
		path := key(kv, table)
		v := kv.Value()
		s := where(v)
		if s.line == 0 {
			s = p.keys[at(path...)]
		}
		p.values[at(path...)] = s
		switch v.Kind {
		case unstable.InlineTable:
			for it := v.Children(); it.Next(); {
				value(it.Node(), path)
			}
		case unstable.Array:
			var items []span
			for it := v.Children(); it.Next(); {
				items = append(items, where(it.Node()))
			}
			p.items[at(path...)] = items
		}
	}
	var table []string
	for parser.NextExpression() {
		// The parser uses its nodes again for the next expression, so none is
		// kept.
		switch e := parser.Expression(); e.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = key(e, nil)
		case unstable.KeyValue:
			value(e, table)
		}
	}
	return p
}

// key is where the name at a path is.
func (p places) key(path ...string) span { return p.keys[at(path...)] }

// value is where the value at a path is, or its name when the parser does not
// tell, as for a list or a table.
func (p places) value(path ...string) span {
	if s, ok := p.values[at(path...)]; ok {
		return s
	}
	return p.key(path...)
}

// item is where the i-th value of the list at a path is.
func (p places) item(i int, path ...string) span {
	if items := p.items[at(path...)]; i >= 0 && i < len(items) && items[i].line > 0 {
		return items[i]
	}
	return p.value(path...)
}
