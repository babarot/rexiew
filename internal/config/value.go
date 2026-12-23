package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Find is the setting of that name, as diff.view.
func Find(name string) (Setting, bool) {
	all := All()
	i := slices.IndexFunc(all, func(d Setting) bool { return d.Name == name })
	if i < 0 {
		return Setting{}, false
	}
	return all[i], true
}

// Get is what the setting is in s: a string, a bool or an int. An Optional one
// that is left out is 0.
func (d Setting) Get(s Settings) any {
	switch p := d.field(&s).(type) {
	case *bool:
		return *p
	case *int:
		return *p
	case *string:
		return *p
	}
	return nil
}

// Set gives the setting the value v, as Get returns it. With one that the
// config file could not have either, it is an error and s stays as it was.
func (d Setting) Set(s *Settings, v any) error {
	if t, ok := v.(string); ok && !utf8.ValidString(t) {
		return fmt.Errorf("%s: must be UTF-8", d.Name)
	}
	if reason, didYouMean := d.set(s, asRead(v)); reason != "" {
		return errors.New(Problem{Setting: d.Name, Reason: reason, DidYouMean: didYouMean}.Message())
	}
	return nil
}

// split is the table of the setting and its key in it.
func (d Setting) split() (table, key string) {
	table, key, _ = strings.Cut(d.Name, ".")
	return table, key
}

// asRead is v as the decoder gives it.
func asRead(v any) any {
	if n, ok := v.(int); ok {
		return int64(n)
	}
	return v
}

// literal is a value as TOML writes it: of a setting, or the keys of an
// action.
func literal(v any) string {
	switch v := v.(type) {
	case string:
		return quoted(v)
	case []string:
		items := make([]string, len(v))
		for i, s := range v {
			items[i] = quoted(s)
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	return fmt.Sprint(v)
}

// quoted is s in quotes. What cannot be seen is escaped, so that the text is
// fit to print too.
func quoted(s string) string {
	hidden := func(r rune) bool { return !unicode.IsPrint(r) }
	if strings.ContainsAny(s, `"\`) && !strings.Contains(s, "'") && !strings.ContainsFunc(s, hidden) {
		return "'" + s + "'" // commands have quotes in them, and read better so
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteRune('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case !hidden(r):
			b.WriteRune(r)
		case r > 0xffff:
			fmt.Fprintf(&b, `\U%08X`, r)
		default:
			fmt.Fprintf(&b, `\u%04X`, r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
