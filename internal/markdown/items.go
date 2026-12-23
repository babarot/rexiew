package markdown

import (
	"cmp"
	"slices"
	"sort"
	"strings"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/text"
)

// Change is how a part of the text differs from the version before.
type Change uint8

const (
	Same    Change = iota
	Added          // lines were added, and none was there before
	Changed        // lines were rewritten or taken out from between others, or the same ones read differently
	Removed        // lines were removed, and nothing is in their place
)

// Item is what the view of a file has, one below the other: a block, or a
// place where lines were removed.
type Item struct {
	// Block is the index in Doc.Blocks, and -1 where lines were removed.
	Block  int
	Change Change
	// Hidden tells that the lines of the block changed and that there is
	// nothing to see of it, as with a comment. What to say instead is up to
	// the caller, as it names the key that shows the source.
	Hidden bool
	// Unseen tells that the block is drawn, and that something in it changed
	// that is not: it was put in, taken out or rewritten. That is
	//   - comments, scripts and styles
	//   - tags that nothing is made of, and attributes
	//   - the titles of links and images, and addresses that are left out or
	//     shown only in part
	//   - what follows the opening of a piece of code, the language as well
	//   - the cells of a row past the columns of its table
	//   - link definitions
	// Markup that only says how text looks, white space and the numbers in a
	// list are none of it.
	Unseen bool
	// OnlyLang tells that the languages of code are all that Unseen is about,
	// in a block that was added. A caller that knows them as such can leave
	// them out, or it would tell of every piece of code that is new.
	OnlyLang bool
	// Count is how many lines were removed, or changed and are hidden. Blank
	// ones count only in a block.
	Count int
	// Lost is how many lines of a hidden block did not change themselves and
	// were drawn before, as with all below a comment that is not closed.
	Lost int
	// First and Last are the lines in the new version, from 1. Where lines
	// were removed both are the line before, or 0 at the top.
	First, Last int
	// From and To are the first and the last of the rows of the diff.
	From, To int
}

// Items are the blocks with what changed in each, by the lines of df, the
// diff from the version before to this one, and where lines were removed
// between them. A block with nothing to see is left out unless it changed.
//
// old is the version before. A block whose lines are the same can still read
// differently, by a blank line next to it that is gone or a definition that
// goes elsewhere, and is told as changed too. The numbers of a list are not
// looked at: a new item would change all after it. Without old only the lines
// count, and Unseen is true for every block that changed, as it is not known
// what was left out of it before.
//
// Without a diff nothing has changed, and From and To are 0.
func (d *Doc) Items(df *diff.Diff, old *Doc) []Item {
	var c changed
	var unseen, more map[int]bool
	if df != nil {
		c = d.changes(df)
		if old != nil {
			unseen, more = d.unseenIn(df, old, &c)
		}
	}
	out := make([]Item, 0, len(d.Blocks)+len(c.gone))
	gone := c.gone
	removed := func(before int) {
		// What is removed between the same two blocks is told once.
		var it *Item
		for ; len(gone) > 0 && gone[0].at < before; gone = gone[1:] {
			g := gone[0]
			if g.count == 0 {
				continue
			}
			if it == nil {
				out = append(out, Item{Block: -1, Change: Removed, First: g.at, Last: g.at, From: g.from})
				it = &out[len(out)-1]
			}
			it.Count += g.count
			it.To = g.to
		}
	}
	for i := range d.Blocks {
		b := &d.Blocks[i]
		removed(b.First)
		it := Item{Block: i, First: b.First, Last: b.Last}
		if df != nil {
			it.From, it.To = c.row(b.First), c.row(b.Last)
			added := c.added[min(b.Last, len(c.added)-1)] - c.added[min(b.First, len(c.added))-1]
			if added > 0 {
				it.Change = Added
			}
			if c.rewritten[min(b.Last, len(c.added)-1)] > c.rewritten[min(b.First, len(c.added))-1] {
				it.Change = Changed
			}
			it.Count = added
			for ; len(gone) > 0 && gone[0].at < b.Last; gone = gone[1:] {
				it.Change = Changed
				if added == 0 {
					it.Count += gone[0].count + gone[0].blank
				}
			}
			if it.Change == Same && old != nil && len(df.Rows) > 0 && (unseen[i] || !old.has(b, df.Rows[it.From].Old, df.Rows[it.To].Old)) {
				it.Change = Changed
				it.Count = b.Last - b.First + 1
			}
			it.Unseen = it.Change != Same && !b.Empty(true) && (old == nil || unseen[i])
			it.OnlyLang = it.Unseen && it.Change == Added && old != nil && !more[i]
		}
		it.Hidden = b.Empty(true) && it.Change != Same
		switch {
		case !it.Hidden:
			it.Count = 0
		case old != nil:
			it.Lost = d.lost(b, df, old, &c)
		}
		if it.Hidden || !b.Empty(true) {
			out = append(out, it)
		}
	}
	removed(len(d.starts) + 2)
	return out
}

// lost counts the lines of b, of which nothing is seen, that are the same as
// before and were seen in old.
func (d *Doc) lost(b *Block, df *diff.Diff, old *Doc, c *changed) int {
	n := 0
	for line := b.First; line <= b.Last && line < len(c.rows); line++ {
		row := df.Rows[c.rows[line]]
		if row.Kind != diff.Same || isBlank(row.Text) {
			continue
		}
		i := sort.Search(len(old.Blocks), func(i int) bool { return old.Blocks[i].Last >= row.Old })
		if i < len(old.Blocks) && old.Blocks[i].First <= row.Old && !old.Blocks[i].Empty(true) {
			n++
		}
	}
	return n
}

// has reports whether the lines first to last are a block that is drawn as b.
func (d *Doc) has(b *Block, first, last int) bool {
	i := sort.Search(len(d.Blocks), func(i int) bool { return d.Blocks[i].First >= first })
	return i < len(d.Blocks) && d.Blocks[i].First == first && d.Blocks[i].Last == last && b.looksAs(&d.Blocks[i])
}

// changed is a diff by the lines of the new version.
type changed struct {
	rows []int // the row of each line, from 1
	// added and rewritten count the lines up to each that were added, and of
	// those the ones that are not blank and in the place of a line before.
	added, rewritten []int
	gone             []removal
}

// removal is lines that were removed after line at, with nothing added there
// but blank lines. count is how many of them are not blank, and blank how
// many are.
type removal struct {
	at, count, blank int
	from, to         int // rows of the diff, of those that are not blank
}

func (c *changed) row(line int) int { return c.rows[min(line, len(c.rows)-1)] }

func (d *Doc) changes(df *diff.Diff) changed {
	n := len(d.starts) + 1
	c := changed{rows: make([]int, 1, n), added: make([]int, 1, n), rewritten: make([]int, 1, n)}
	for i := 0; i < len(df.Rows); {
		// One run of changes: what was deleted, then what was added.
		g := removal{at: len(c.rows) - 1}
		for ; i < len(df.Rows) && df.Rows[i].Kind == diff.Deleted; i++ {
			if isBlank(df.Rows[i].Text) {
				g.blank++
				continue
			}
			if g.count == 0 {
				g.from = i
			}
			g.count++
			g.to = i
		}
		added := 0
		for ; i < len(df.Rows) && df.Rows[i].Kind == diff.Added; i++ {
			a, r := c.added[len(c.added)-1]+1, c.rewritten[len(c.rewritten)-1]
			if !isBlank(df.Rows[i].Text) {
				if added++; added <= g.count {
					r++
				}
			}
			c.rows, c.added, c.rewritten = append(c.rows, i), append(c.added, a), append(c.rewritten, r)
		}
		if g.count+g.blank > 0 && added == 0 {
			c.gone = append(c.gone, g)
		}
		for ; i < len(df.Rows) && df.Rows[i].Kind == diff.Same; i++ {
			c.rows = append(c.rows, i)
			c.added = append(c.added, c.added[len(c.added)-1])
			c.rewritten = append(c.rewritten, c.rewritten[len(c.rewritten)-1])
		}
	}
	return c
}

// unseenIn are the blocks in which something changed that is not drawn, and
// more those where that is not only the language of code.
func (d *Doc) unseenIn(df *diff.Diff, old *Doc, c *changed) (all, more map[int]bool) {
	// Two are the same when they have the same text and start on the same
	// line, or anywhere in one run of changes.
	type key struct {
		run  int
		text string
	}
	if len(df.Rows) == 0 {
		return nil, nil
	}
	runs := make([]int, len(df.Rows)) // the first row of the run each is in
	// The line that is in the place of a deleted one. When there is none it is
	// the line before, below 0.
	to := make([]int, len(df.Rows))
	rows := make([]int, 1, len(df.Rows)+1) // of the lines of old, from 1
	for i := 0; i < len(df.Rows); {
		if df.Rows[i].Kind == diff.Same {
			runs[i], to[i] = i, df.Rows[i].New
			rows = append(rows, i)
			i++
			continue
		}
		from, added := i, 0
		for ; i < len(df.Rows) && df.Rows[i].Kind == diff.Deleted; i++ {
			runs[i] = from
			rows = append(rows, i)
		}
		deleted := i - from
		for ; i < len(df.Rows) && df.Rows[i].Kind == diff.Added; i++ {
			runs[i] = from
			added++
		}
		for n := range deleted {
			if added > 0 {
				to[from+n] = df.Rows[from+deleted+min(n, added-1)].New
			} else if from > 0 {
				to[from+n] = -df.Rows[from-1].New
			}
		}
	}
	keyOf := func(d *Doc, u unseen, row int) key {
		return key{runs[row], squeeze(strings.TrimSpace(d.src[u.from:u.to]))}
	}
	before := map[key]int{}
	for _, u := range old.unseen {
		before[keyOf(old, u, rows[min(old.lineOf(u.from), len(rows)-1)])]++
	}
	out, more := map[int]bool{}, map[int]bool{}
	mark := func(line int, lang bool) {
		if i := sort.Search(len(d.Blocks), func(i int) bool { return d.Blocks[i].Last >= line }); i < len(d.Blocks) && d.Blocks[i].First <= line {
			out[i] = true
			if !lang {
				more[i] = true
			}
		}
	}
	for _, u := range d.unseen {
		line := d.lineOf(u.from)
		if k := keyOf(d, u, c.row(line)); before[k] > 0 {
			before[k]--
		} else {
			mark(line, u.lang)
		}
	}
	for _, u := range old.unseen {
		row := rows[min(old.lineOf(u.from), len(rows)-1)]
		k := keyOf(old, u, row)
		if before[k] == 0 {
			continue
		}
		before[k]--
		if to[row] > 0 {
			mark(to[row], false)
			continue
		}
		// Taken out with nothing in its place. Between two blocks the lines
		// are told as removed.
		at := -to[row]
		if i := sort.Search(len(d.Blocks), func(i int) bool { return d.Blocks[i].Last > at }); i < len(d.Blocks) && d.Blocks[i].First <= at {
			out[i], more[i] = true, true
		}
	}
	return out, more
}

// ItemAt is the item to go to for a line of the new version: the one it is
// in, else the next one, else the last. It is -1 when there is none.
func ItemAt(items []Item, line int) int {
	i := sort.Search(len(items), func(i int) bool { return items[i].Last >= line })
	// Removed lines come after the line they are told to be at.
	for i < len(items)-1 && items[i].Change == Removed {
		i++
	}
	return min(i, len(items)-1)
}

// ItemAtRow is the item to go to for a row of the diff, the same way. A row
// that was removed between blocks leads to where that is told.
func ItemAtRow(items []Item, row int) int {
	return min(sort.Search(len(items), func(i int) bool { return items[i].To >= row }), len(items)-1)
}

// Source is what is shown of a message, as it was written, for quoting it.
// What the reader has not seen is not to be passed on in their name, so these
// are taken out: what is folded with its summary, unless open, and what
// Item.Unseen lists. Some of that stays, as what is seen needs it: the
// language of code, all of an address of which a part or nothing is shown, and
// the definitions of the links that are seen, without their titles.
func (d *Doc) Source(open bool) text.Prose {
	var cuts [][2]int
	for _, f := range d.folds {
		if f.folds && !open {
			cuts = append(cuts, [2]int{f.from, f.to})
		}
	}
	for _, u := range d.unseen {
		used := d.uses[u.url]
		if !u.stays && (u.url == "" || !used.seen && (!open || len(used.pieces) == 0)) {
			cuts = append(cuts, [2]int{u.from, u.to})
		}
	}
	slices.SortFunc(cuts, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	var b strings.Builder
	at := 0
	for _, c := range cuts {
		if c[0] > at {
			b.WriteString(d.src[at:c[0]])
		}
		at = max(at, c[1])
	}
	b.WriteString(d.src[at:])
	return text.Clean(b.String())
}
