// Package match tells where the words one searches for are in a text. The
// search in one file, the one over all files and the marks on the screen go by
// the same rule, so that each shows what the others found.
package match

import (
	"strings"
	"unicode"
)

// CaseCounts reports whether words are looked for in the case they have: once
// one of their letters is a capital.
func CaseCounts(words string) bool { return strings.ContainsFunc(words, unicode.IsUpper) }

// Index is the byte of text at which words are found first, and -1 when they
// are not in it or empty. Without a capital in words the case of ASCII letters
// makes no difference; that of others always does, as for git grep.
func Index(text, words string) int {
	switch {
	case words == "" || len(words) > len(text):
		return -1
	case CaseCounts(words):
		return strings.Index(text, words)
	}
	return strings.Index(lower(text), words)
}

// All gives the bytes at which words are found, up to most of them and each
// after the end of the one before.
func All(text, words string, most int) []int {
	if words == "" {
		return nil
	}
	if !CaseCounts(words) {
		text = lower(text)
	}
	var out []int
	for at := 0; len(out) < most; {
		i := strings.Index(text[at:], words)
		if i < 0 {
			break
		}
		out = append(out, at+i)
		at += i + len(words)
	}
	return out
}

// lower is s with its ASCII letters in lower case. Every byte stays where it is.
func lower(s string) string {
	i := strings.IndexFunc(s, capital)
	if i < 0 {
		return s
	}
	b := []byte(s)
	for ; i < len(b); i++ {
		if capital(rune(b[i])) {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

func capital(r rune) bool { return 'A' <= r && r <= 'Z' }

// Letters gives the bytes of text at which the letters of words are, in their
// order with any others between them, and false when they are not all in it.
func Letters(text, words string) ([]int, bool) {
	if words == "" || len(words) > len(text) {
		return nil, false
	}
	if !CaseCounts(words) {
		text = lower(text)
	}
	out := make([]int, 0, len(words))
	at := 0
	for _, r := range words {
		// strings.IndexRune would find U+FFFD at a byte that is not UTF-8, which
		// is shorter
		letter := string(r)
		i := strings.Index(text[at:], letter)
		if i < 0 {
			return nil, false
		}
		out = append(out, at+i)
		at += i + len(letter)
	}
	return out, true
}
