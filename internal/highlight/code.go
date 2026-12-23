package highlight

import (
	"context"
	"slices"
	"strings"
)

// maxLang is the longest name of a language looked up. What is longer is no
// name.
const maxLang = 64

// Code is Lines for a piece of code that is not a file, as one in a text. lang
// is what the text calls its language: a name such as "go" or "Python", or the
// ending its files have. Code in no known language has no spans, and that is no
// error.
func (h *Highlighter) Code(ctx context.Context, lang, src string) (Lines, error) {
	lang = strings.TrimSpace(lang)
	if lang == "" || len(lang) > maxLang {
		return nil, nil
	}
	if len(src) > maxBytes {
		return nil, ErrTooLarge
	}
	return h.read(ctx, called(lang), src)
}

// Known reports whether lang is a name of a language, and not only something
// that is colored as one, as the name of a file is.
func Known(lang string) bool {
	if len(lang) > maxLang {
		return false
	}
	l := called(lang)
	return l != nil && slices.ContainsFunc(append([]string{l.Config().Name}, l.Config().Aliases...), func(s string) bool { return strings.EqualFold(s, lang) })
}

// Offsets tells where the bytes of a line are when it is drawn, as tabs and
// what cannot be seen take more there than in the source. drawn is how many
// bytes a part of src is drawn as. Ask for one offset after the other: it goes
// on from the last one.
func Offsets(src string, drawn func(part string) int) func(at int) int {
	at, there := 0, 0
	return func(to int) int {
		to = min(max(to, 0), len(src))
		for to > 0 && to < len(src) && src[to]&0xc0 == 0x80 { // not inside a character
			to--
		}
		if to < at {
			at, there = 0, 0
		}
		there += drawn(src[at:to])
		at = to
		return there
	}
}
