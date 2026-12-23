package markdown

import (
	"slices"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	mdtext "github.com/yuin/goldmark/v2/text"
)

// unseen is a part of the source that says something and is not drawn, while
// the block it is in can be.
type unseen struct {
	from, to int
	// stays keeps it in Doc.Source, as what is seen needs it.
	stays bool
	// url is where a link definition goes, which stays when a link that is
	// seen uses it.
	url string
	// lang tells that it is the language of a piece of code.
	lang bool
}

// use is what of the text goes to an address by a definition.
type use struct {
	pieces []int
	seen   bool // while the folds are closed
}

// leave notes that the bytes from up to to of the whole text are not drawn.
func (b *builder) leave(u unseen) {
	if u.from < u.to && strings.TrimSpace(b.src[u.from:u.to]) != "" {
		b.doc.unseen = append(b.doc.unseen, u)
	}
}

// leaveValue is leave for a value the parser found in the chunk.
func (b *builder) leaveValue(v interface {
	IsOwned() bool
	Indices() []mdtext.Index
}, stays bool) {
	if at := v.Indices(); !v.IsOwned() && len(at) > 0 {
		b.leave(unseen{from: b.base + at[0].Start, to: b.base + at[len(at)-1].Stop, stays: stays})
	}
}

// places tells where in the whole text the bytes of a string are that the
// parser put together from several lines.
type places []place

type place struct{ at, src, padding int }

func (b *builder) placesOf(lines mdtext.Lines) places {
	var out places
	at := 0
	for _, s := range lines.Segments() {
		out = append(out, place{at, b.base + s.Start, s.Padding})
		at += len(s.Str(b.text))
	}
	return out
}

func (b *builder) placesIn(indices []mdtext.Index) places {
	var out places
	at := 0
	for _, i := range indices {
		out = append(out, place{at, b.base + i.Start, 0})
		at += i.Stop - i.Start
	}
	return out
}

func (p places) of(at int) int {
	i, found := slices.BinarySearchFunc(p, at, func(l place, at int) int { return l.at - at })
	if !found {
		i--
	}
	if i < 0 {
		return 0
	}
	return p[i].src + max(at-p[i].at-p[i].padding, 0)
}

// end is where what ends before byte at does.
func (p places) end(at int) int { return p.of(at-1) + 1 }

// leaveIn is leave for bytes of a string.
func (b *builder) leaveIn(p places, from, to int, stays bool) {
	if from < to {
		b.leave(unseen{from: p.of(from), to: p.end(to), stays: stays})
	}
}

// leaveTag notes what is not drawn of the tag or the comment t: all of one
// that nothing is made of, else the attributes other than those shown. at is
// where the string that t was found in starts, in the one of p.
func (b *builder) leaveTag(p places, at int, t token, shown ...string) {
	if t.name == commentName || !strings.Contains(blockTags+inlineTags+otherTags, " "+t.name+" ") {
		b.leaveIn(p, at+t.start, at+t.end, false)
		return
	}
	for a := range t.attrs() {
		if i := slices.Index(shown, strings.ToLower(a.name)); i >= 0 {
			shown = slices.Delete(slices.Clone(shown), i, i+1) // the first one counts
			if (strings.EqualFold(a.name, "href") || strings.EqualFold(a.name, "src")) && !isShown(a.value) {
				b.leaveIn(p, at+t.start+a.start, at+t.start+a.end, true)
			}
			continue
		}
		b.leaveIn(p, at+t.start+a.start, at+t.start+a.end, false)
	}
}

// isShown reports whether all of an address is shown.
func isShown(url string) bool { return !isFragment(squeeze(url)) && len(url) <= maxURL }

// isFragment reports whether an address is a place in the same document.
func isFragment(url string) bool { return strings.HasPrefix(url, "#") }

// definition notes a link definition. The links that use it show where it
// goes, but not its title.
func (b *builder) definition(n *ast.LinkReferenceDefinition) {
	label, url, title := n.Label.Indices(), n.Destination.Index(), n.Title.Indices()
	if len(label) == 0 {
		return
	}
	to := url.Stop
	if len(title) > 0 {
		to = title[len(title)-1].Stop + 1
		b.leaveValue(n.Title, false)
	}
	if to < len(b.text) && b.text[to] == '>' {
		to++
	}
	b.leave(unseen{from: b.base + label[0].Start - 1, to: b.base + max(to, label[len(label)-1].Stop), url: shortURL(n.Destination.Str(b.text))})
}

// info notes what stands after the opening of a piece of code. The language
// stays, for the colors.
func (b *builder) info(n *ast.CodeBlock, lang string) {
	if n.Info.IsEmpty() || n.Info.IsOwned() {
		return
	}
	at := n.Info.Index()
	end := at.Start + strings.IndexAny(string(b.text[at.Start:at.Stop])+" ", " \t")
	b.leave(unseen{from: b.base + at.Start, to: b.base + end, stays: lang != "", lang: lang != ""})
	b.leave(unseen{from: b.base + end, to: b.base + at.Stop})
}

// extraCells notes the cells of a row past the columns of the table, which
// the parser drops.
func (b *builder) extraCells(row ast.Node) {
	last, ok := row.LastChild().(ast.BlockNode)
	if !ok || len(last.Source()) == 0 {
		return
	}
	from := b.base + last.Source()[0].Stop
	to := b.lineEnd(last.Source()[0].Stop)
	if rest := b.src[from:to]; strings.Trim(rest, "| \t\r") != "" {
		// The line between this cell and the first one that is dropped stays.
		b.leave(unseen{from: from + strings.IndexByte(rest, '|') + 1, to: to})
	}
}

// usesURL notes that the piece made next has a link by a definition.
func (b *builder) usesURL(url string) {
	u := b.doc.uses[url]
	u.pieces = append(u.pieces, len(b.pieces))
	b.doc.uses[url] = u
}
