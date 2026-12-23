package comment

import (
	"context"
	"strings"

	"github.com/babarot/rexiew/internal/diff"
)

// CodeLine is a line a comment is on, without its number: that of a line which
// was deleted may be of no use any more.
type CodeLine struct {
	Kind diff.Kind
	Text string
}

// CodeNow is the code each of items is on, in their order, for telling someone
// who has the files as they are now. nows are what the items were followed to.
//
// A comment that found its lines has them as they are now, along with
// those that came in between. Lines that were folded away when it was written
// stay out. One that is stale, or that nows do not tell of, has its code as it was
// written: that is what the comment is about.
//
// It computes as Follow does, and its error is as that of Follow.
func CodeNow(ctx context.Context, items []Item, nows ...Now) ([][]CodeLine, error) {
	sights, t, kinds := sightsOf(nows), tracks{}, map[*File]*lineKinds{}
	out := make([][]CodeLine, len(items))
	for at, i := range items {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		var f *File
		s := sightFor(sights, i)
		if s != nil {
			f = s.byPath[i.Place.Path]
		}
		if f != nil && !i.Place.Stale {
			var known *lineKinds
			if i.Code.View == s.view && f.Old.known() && f.New.known() {
				if known = kinds[f]; known == nil {
					known = newLineKinds(f)
					kinds[f] = known
				}
			}
			out[at] = i.codeIn(f, known, t)
		}
		if out[at] == nil {
			for _, r := range i.Code.Rows {
				out[at] = append(out[at], CodeLine{r.Kind, r.Text})
			}
		}
	}
	return out, nil
}

func (v Version) known() bool { return !v.Unread }

// lineKinds is what a view shows each line of a file as, by its number.
type lineKinds struct{ old, new []diff.Kind }

func newLineKinds(f *File) *lineKinds {
	k := &lineKinds{old: make([]diff.Kind, 1), new: make([]diff.Kind, 1)}
	for _, r := range diff.Compare(f.Old.Text, f.New.Text).Rows {
		if r.Old != 0 {
			k.old = append(k.old, r.Kind)
		}
		if r.New != 0 {
			k.new = append(k.new, r.Kind)
		}
	}
	return k
}

// codeIn is the lines of i as they are in f, and nil when i is not where f has
// them. kinds can be nil, when it is not known what they are in the view the
// comment is from.
func (i Item) codeIn(f *File, kinds *lineKinds, t tracks) []CodeLine {
	written, place, from := i.Code.Range().New, i.Place.New, i.Code.New
	kindOf := func(_ int, or diff.Kind) diff.Kind { return or }
	came := diff.Added // what a line that is new here is, unless kinds tells
	if kinds != nil {
		kindOf = func(line int, _ diff.Kind) diff.Kind { return kinds.new[line] }
	}
	if !i.Code.Now() {
		written, place, from = i.Code.Range().Old, i.Place.Old, i.Code.Old
		came = diff.Same
		if kinds != nil {
			kindOf = func(line int, _ diff.Kind) diff.Kind { return kinds.old[line] }
		}
	}
	to := i.version(*f)
	if !to.There || to.Unread {
		return nil
	}
	tr := t.get(from, to.Text)
	if at, stale, ok := tr.lines(written); !ok || stale || at != place {
		return nil
	}

	was := map[int]bool{} // the lines that were there, folded or not
	for n := written.Start; n <= written.End; n++ {
		was[tr.line(n).to] = true
	}
	type shown struct {
		before []CodeLine // the deleted lines above it
		CodeLine
	}
	rows := map[int]shown{}
	var gone []CodeLine
	for _, r := range i.Code.Rows {
		n := r.New
		if !i.Code.Now() {
			n = r.Old
		} else if r.Kind == diff.Deleted {
			if !i.Place.Old.None() { // else the deletion is in no version any more
				gone = append(gone, CodeLine{r.Kind, r.Text})
			}
			continue
		}
		at := tr.line(n).to
		rows[at] = shown{gone, CodeLine{kindOf(at, r.Kind), r.Text}}
		gone = nil
	}
	var out []CodeLine
	n := 0
	for l := range strings.Lines(to.Text) {
		if n++; n > place.End {
			break
		}
		if n < place.Start {
			continue
		}
		if s, ok := rows[n]; ok {
			out = append(append(out, s.before...), s.CodeLine)
		} else if !was[n] {
			l = strings.TrimSuffix(strings.TrimSuffix(l, "\n"), "\r")
			out = append(out, CodeLine{kindOf(n, came), l})
		}
	}
	return append(out, gone...)
}
