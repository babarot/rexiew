package comment

import (
	"cmp"
	"crypto/rand"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/diff"
)

// Box is a comment on the rows of a file: From and To are the first and the
// last row it is about, and it is drawn below To.
type Box struct {
	Item
	From, To int
}

// Page is the comments of one file as one view shows it. It is a picture of
// the Set: make a new one after the Set, the view or the file changed. It
// takes about as long as looking at every row once.
type Page struct {
	set  *Set
	view View
	file File
	rows []diff.Row

	// Boxes are in the order they are drawn from the top down.
	Boxes []Box
}

// Page is the comments v shows in f. rows are all lines of f as v compares
// them, those that are folded away included. The Places of the Set must be
// from the same versions, so take both in at once.
func (s *Set) Page(v View, f File, rows []diff.Row) *Page {
	p := &Page{set: s, view: v, file: f, rows: rows}
	var at *index
	for _, i := range s.items {
		if i.Place.Path != f.Path || !i.ShownIn(v) {
			continue
		}
		if at == nil {
			at = newIndex(rows)
		}
		if from, to, ok := at.find(v, *i); ok {
			p.Boxes = append(p.Boxes, Box{*i, from, to})
		}
	}
	slices.SortFunc(p.Boxes, func(a, b Box) int {
		return cmp.Or(cmp.Compare(a.To, b.To), byAge(a.Comment, b.Comment))
	})
	return p
}

// index has the row of each line.
type index struct {
	rows     []diff.Row
	old, new []int // by the number of the line less one
}

func newIndex(rows []diff.Row) *index {
	x := &index{rows: rows}
	for n, r := range rows {
		if r.Old != 0 {
			x.old = append(x.old, n)
		}
		if r.New != 0 {
			x.new = append(x.new, n)
		}
	}
	return x
}

func (x *index) find(v View, i Item) (from, to int, ok bool) {
	old := i.Place.Old
	if i.Code.View != v {
		old = Lines{}
	}
	if i.Place.New.None() {
		return span(x.old, old)
	}
	if from, to, ok = span(x.new, i.Place.New); !ok {
		return 0, 0, false
	}
	// The deleted lines it was written on are beside the others, unless what
	// is around them changed.
	mine := func(n int) bool {
		return n >= 0 && n < len(x.rows) && x.rows[n].Kind == diff.Deleted && old.has(x.rows[n].Old)
	}
	for mine(from - 1) {
		from--
	}
	for mine(to + 1) {
		to++
	}
	return from, to, true
}

func span(at []int, l Lines) (from, to int, ok bool) {
	if l.None() || l.Start > len(at) {
		return 0, 0, false
	}
	return at[l.Start-1], at[min(l.End, len(at))-1], true
}

// At is the comment on exactly these rows.
func (p *Page) At(from, to int) (Box, bool) {
	for _, b := range p.Boxes {
		if b.From == from && b.To == to {
			return b, true
		}
	}
	return Box{}, false
}

// On is the first comment with row among its rows.
func (p *Page) On(row int) (Box, bool) {
	for _, b := range p.Boxes {
		if b.From <= row && row <= b.To {
			return b, true
		}
	}
	return Box{}, false
}

// Next is the comment after the box the cursor is on, whose ID is id. With an
// empty id the cursor is on row, and it is the first box from there down. ok
// is false when there is none below.
func (p *Page) Next(row int, id string) (b Box, ok bool) {
	n := p.index(id)
	if n >= 0 {
		n++
	} else if n = slices.IndexFunc(p.Boxes, func(b Box) bool { return b.To >= row }); n < 0 {
		return Box{}, false
	}
	if n >= len(p.Boxes) {
		return Box{}, false
	}
	return p.Boxes[n], true
}

// Prev is the comment before, as Next is the one after.
func (p *Page) Prev(row int, id string) (b Box, ok bool) {
	n := p.index(id)
	if n < 0 {
		n = len(p.Boxes)
		for n > 0 && p.Boxes[n-1].To >= row {
			n--
		}
	}
	if n == 0 {
		return Box{}, false
	}
	return p.Boxes[n-1], true
}

func (p *Page) index(id string) int {
	return slices.IndexFunc(p.Boxes, func(b Box) bool { return b.ID == id })
}

// Start begins a comment on the rows from from to to, both included. When
// there is one on exactly those already, it is that one that is rewritten: the
// same lines do not get two. Other rows get their own, also where they
// overlap.
//
// folded tells which rows are not in sight. They are left out of the code of
// the comment. It can be nil when all rows are in sight.
func (p *Page) Start(from, to int, folded func(row int) bool) Draft {
	if b, ok := p.At(from, to); ok {
		return p.edit(b, folded)
	}
	return Draft{Code: p.code(from, to, folded), fresh: rand.Text()}
}

// Quote begins a comment that starts with text, which quotes what has the ID
// quote elsewhere. It is a comment of its own also when there is one on the same
// rows: what the user wrote there stays as it is. All of the rows are its code,
// since someone else chose them.
func (p *Page) Quote(from, to int, text, quote string) Draft {
	return Draft{Text: below(text), Quote: quote, Code: p.code(from, to, nil), fresh: rand.Text()}
}

// below is text with room for the words of the user when it ends with a quote:
// an empty line, or else they would be a part of it, and the line to write in.
func below(text string) string {
	text = strings.TrimRight(text, " \n")
	if last := text[strings.LastIndexByte(text, '\n')+1:]; strings.HasPrefix(last, ">") {
		text += "\n\n"
	}
	return text
}

// Edit begins to rewrite the comment with this ID, on the lines it is on now.
func (p *Page) Edit(id string, folded func(row int) bool) (Draft, bool) {
	n := p.index(id)
	if n < 0 {
		return p.set.Edit(id)
	}
	return p.edit(p.Boxes[n], folded), true
}

func (p *Page) edit(b Box, folded func(row int) bool) Draft {
	return Draft{ID: b.ID, Text: b.toEdit(), Quote: b.Quote, Code: p.code(b.From, b.To, folded), was: b.Code, base: b.Comment}
}

func (p *Page) code(from, to int, folded func(row int) bool) *Code {
	var rows []diff.Row
	for n := from; n <= to; n++ {
		if folded == nil || !folded(n) {
			rows = append(rows, p.rows[n])
		}
	}
	if len(rows) == 0 { // a comment is on something
		rows = p.rows[from : to+1]
	}
	return newCode(p.view, p.file, rows)
}
