package field

import "slices"

// op is what a key does to the text or the cursor.
type op uint8

const (
	left op = iota
	right
	up
	down
	wordLeft
	wordRight
	lineStart
	lineEnd
	pageUp
	pageDown
	textStart
	textEnd
	deleteLeft
	deleteRight
	cutWordLeft
	cutWordRight
	cutLineLeft
	cutLineRight
	putBack
	newLine
)

// Key is what some keys do in a field, for a list of the keys.
type Key struct {
	op   op
	Keys []string // the first is the one to tell people of
	Does string
}

// Keys are the keys a field reads, by the names Bubble Tea gives them. They
// cannot be changed: they are those of the shell, and of fields elsewhere. All
// but the arrows and a few names have several, since what a terminal sends for
// a key differs, as for the one with "option" or "command".
func Keys() []Key {
	return []Key{
		{left, []string{"left", "ctrl+b", "shift+left"}, "a character back"},
		{right, []string{"right", "ctrl+f", "shift+right"}, "a character on"},
		{up, []string{"up", "ctrl+p", "shift+up"}, "a row up"},
		{down, []string{"down", "ctrl+n", "shift+down"}, "a row down"},
		{wordLeft, []string{"alt+left", "alt+b", "ctrl+left"}, "a word back"},
		{wordRight, []string{"alt+right", "alt+f", "ctrl+right"}, "a word on"},
		{lineStart, []string{"ctrl+a", "home", "super+left"}, "the start of the line"},
		{lineEnd, []string{"ctrl+e", "end", "super+right"}, "the end of the line"},
		{pageUp, []string{"pgup"}, "a page up"},
		{pageDown, []string{"pgdown"}, "a page down"},
		{textStart, []string{"ctrl+home", "alt+<", "super+up", "alt+up"}, "the start of the text"},
		{textEnd, []string{"ctrl+end", "alt+>", "super+down", "alt+down"}, "the end of the text"},
		{deleteLeft, []string{"backspace", "ctrl+h", "shift+backspace"}, "deletes the character before"},
		{deleteRight, []string{"delete", "ctrl+d", "shift+delete"}, "deletes the character after"},
		{cutWordLeft, []string{"ctrl+w", "alt+backspace", "ctrl+backspace"}, "cuts the word before"},
		{cutWordRight, []string{"alt+d", "alt+delete", "ctrl+delete"}, "cuts the word after"},
		{cutLineLeft, []string{"ctrl+u", "super+backspace"}, "cuts to the start of the line"},
		{cutLineRight, []string{"ctrl+k", "super+delete"}, "cuts to the end of the line"},
		{putBack, []string{"ctrl+y"}, "puts back what was cut"},
		{newLine, []string{"ctrl+j", "alt+enter", "shift+enter"}, "a new line"},
	}
}

// ofLines are the keys that do nothing in a field of one line.
func (o op) ofLines() bool {
	switch o {
	case up, down, pageUp, pageDown, newLine:
		return true
	}
	return false
}

// Key does what a key does in a field, by the name Bubble Tea gives the
// key. It reports false for a key that is none of a field's, which is then for
// whoever shows it. A key that writes something is no such name: give its text
// to Insert, and do that first, since what an input method writes can be the
// name of a key.
func (f *Field) Key(name string) bool {
	i := slices.IndexFunc(Keys(), func(k Key) bool { return slices.Contains(k.Keys, name) })
	if i < 0 {
		return false
	}
	o := Keys()[i].op
	if f.line && o.ofLines() {
		return false
	}
	f.do(o)
	return true
}

func (f *Field) do(o op) {
	last := len(f.stops) - 1
	switch o {
	case deleteLeft:
		f.remove(max(f.cursor-1, 0), false)
	case deleteRight:
		f.remove(min(f.cursor+1, last), false)
	case cutWordLeft:
		f.remove(f.wordLeft(), true)
	case cutWordRight:
		f.remove(f.wordRight(), true)
	case cutLineLeft:
		to := f.lineStart()
		if to == f.cursor { // at the start of the line, the newline before it
			to = max(to-1, 0)
		}
		f.remove(to, true)
	case cutLineRight:
		to := f.lineEnd()
		if to == f.cursor {
			to = min(to+1, last)
		}
		f.remove(to, true)
	case putBack:
		f.Insert(f.taken)
	case newLine:
		f.Insert("\n")
	default:
		f.cutting = false
		f.move(o)
	}
}

func (f *Field) move(o op) {
	page := max(f.Height()-1, 1)
	switch o {
	case left:
		f.goTo(max(f.cursor-1, 0))
	case right:
		f.goTo(min(f.cursor+1, len(f.stops)-1))
	case up:
		f.vertical(-1)
	case down:
		f.vertical(1)
	case pageUp:
		f.vertical(-page)
	case pageDown:
		f.vertical(page)
	case wordLeft:
		f.goTo(f.wordLeft())
	case wordRight:
		f.goTo(f.wordRight())
	case lineStart:
		f.goTo(f.lineStart())
	case lineEnd:
		f.goTo(f.lineEnd())
	case textStart:
		f.goTo(0)
	case textEnd:
		f.goTo(len(f.stops) - 1)
	}
}
