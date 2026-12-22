package keymap

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/near"
)

// named are the keys that are not a character, as Bubble Tea writes them.
var named = []string{
	"enter", "space", "tab", "backspace", "esc",
	"up", "down", "left", "right", "home", "end", "pgup", "pgdown", "insert", "delete",
	"f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12",
}

// alias are other names people give keys. They are not read, only told what
// to write instead, so that a key is written in one way.
var alias = map[string]string{
	" ": "space", "return": "enter", "escape": "esc", "del": "delete", "ins": "insert",
	"pageup": "pgup", "page-up": "pgup", "pagedown": "pgdown", "page-down": "pgdown", "pgdn": "pgdown",
	"control": "ctrl", "option": "alt", "opt": "alt",
}

// sameByte are the keys that send the same byte as a fixed key, unless the
// terminal has a newer way to report keys.
var sameByte = map[string]string{"ctrl+i": "tab", "ctrl+m": "enter", "ctrl+[": "esc"}

// modifiers are in the order Bubble Tea writes them.
var modifiers = []string{"ctrl", "alt", "shift"}

// canonical is s as Bubble Tea reports the press of the key it means, and
// false when it means none.
func canonical(s string) (string, bool) {
	mods, base := splitKey(s, "+")
	if len(mods) == 0 && utf8.RuneCountInString(s) > 1 {
		if _, ok := plain(s); !ok {
			mods, base = splitKey(s, "-") // ctrl-u
		}
	}
	has := map[string]bool{}
	for _, m := range mods {
		m = strings.ToLower(m)
		if a, ok := alias[m]; ok {
			m = a
		}
		if !slices.Contains(modifiers, m) || has[m] {
			return "", false
		}
		has[m] = true
	}
	key, ok := plain(base)
	if !ok {
		return "", false
	}
	if r, _ := utf8.DecodeRuneInString(key); !slices.Contains(named, key) {
		switch {
		case has["ctrl"] || has["alt"]:
			// With these, a letter comes in lower case and shift by its name.
			if unicode.IsUpper(r) {
				has["shift"] = true
				key = string(unicode.ToLower(r))
			}
		case has["shift"]:
			// Shift alone comes as the character it makes, which is known
			// only for a letter: the keyboard decides what shift+1 is.
			if !unicode.IsLetter(r) {
				return "", false
			}
			delete(has, "shift")
			key = string(unicode.ToUpper(r))
		}
	}
	var b strings.Builder
	for _, m := range modifiers {
		if has[m] {
			b.WriteString(m + "+")
		}
	}
	return b.String() + key, true
}

// splitKey takes the modifiers off s. The separator is a key too, so one at
// the end is left: ctrl++.
func splitKey(s, sep string) (mods []string, base string) {
	for {
		i := strings.Index(s, sep)
		if i <= 0 || i == len(s)-1 {
			return mods, s
		}
		mods, s = append(mods, s[:i]), s[i+1:]
	}
}

// plain is a key without modifiers: a named one, or one character that can
// be seen.
func plain(s string) (string, bool) {
	lower := strings.ToLower(s)
	if a, ok := alias[lower]; ok && slices.Contains(named, a) {
		return a, true
	}
	if slices.Contains(named, lower) {
		return lower, true
	}
	r, n := utf8.DecodeRuneInString(s)
	ok := n > 0 && n == len(s) && r != utf8.RuneError && unicode.IsPrint(r) && !unicode.IsSpace(r) && !unicode.IsMark(r)
	return s, ok
}

// checkKey tells what is wrong with a key as it is written in the config
// file, and what to write instead. The reason is empty for a key that can be
// bound.
func checkKey(s string) (reason, didYouMean string) {
	if s == "" {
		return "an empty key", ""
	}
	c, ok := canonical(s)
	if !ok {
		if n, ok := near.Closest(s, named); ok && len(s) > 1 {
			didYouMean = strconv.Quote(n)
		}
		return strconv.Quote(s) + " is not a key", didYouMean
	}
	if t, ok := sameByte[c]; ok {
		return "many terminals report " + c + " as " + t + ", a fixed key", ""
	}
	for _, f := range Fixed() {
		if f.Key == c && !f.InKeyList {
			return "its key is a fixed key: " + c + " " + f.Does, ""
		}
	}
	if c != s {
		return strconv.Quote(s) + " is not how the key is written", strconv.Quote(c)
	}
	return "", ""
}

// Label is a key as a hint shows it, short: ⇧tab, ⇧⏎, ↑. Keys with no sign
// of their own are shown as they are written.
func Label(key string) string {
	if key == "shift+enter" {
		return "⇧⏎"
	}
	i := strings.LastIndex(key[:max(0, len(key)-1)], "+") + 1
	mods, base := key[:i], key[i:]
	switch base {
	case "up":
		base = "↑"
	case "down":
		base = "↓"
	case "left":
		base = "←"
	case "right":
		base = "→"
	}
	if m, ok := strings.CutSuffix(mods, "shift+"); ok {
		mods = m + "⇧"
	}
	return mods + base
}
