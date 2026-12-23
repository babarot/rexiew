package changes

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/markdown"
)

// Why a Markdown file is shown as its source only.
var (
	errNoText = errors.New("nothing to render: the file is gone")
	errBlank  = errors.New("nothing in this file renders")
	errSlow   = errors.New("markdown takes too long to render")
)

const (
	// renderTime is how long the two versions may take together. What makes a
	// text slow is refused by its size and its depth, so this is for a computer
	// that is busy.
	renderTime = 5 * time.Second
	// codeTime is how long all the pieces of code in a file may take to color.
	codeTime = 3 * time.Second
	// docFactor is about how much larger a text is as blocks, and blockSize
	// what each block takes besides.
	docFactor = 12
	blockSize = 300
)

// IsMarkdown reports whether a file is Markdown, by its name.
func IsMarkdown(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown", ".mdown", ".mdwn", ".mkd", ".mkdn", ".mkdown":
		return true
	}
	return false
}

// Markdown is the new version of a Markdown file in blocks, with what changed
// in each. It is never changed.
type Markdown struct {
	Doc   *markdown.Doc
	Items []markdown.Item
	// Why is the reason there are no blocks, in words for the user, and nil when
	// there are.
	Why error
}

type (
	docKey   struct{ id string }
	itemsKey struct{ content }
	codeKey  markdown.Code
)

// ReadyMarkdown is what is known of f as Markdown already, or nil. It does not
// block.
func (p *Preparer) ReadyMarkdown(f File) *Markdown {
	m, _ := lookUp[*Markdown](p, itemsKey{contentOf(f.File)})
	return m
}

// Markdown splits f, whose lines are t, into blocks. It can take a good part of
// a second. End ctx when f is no longer wanted; the error is its cause, and
// there is no other: Why tells of a file that cannot be rendered.
func (p *Preparer) Markdown(ctx context.Context, f File, t *Text) (*Markdown, error) {
	if m := p.ReadyMarkdown(f); m != nil {
		return m, nil
	}
	if f.New == (git.Version{}) || f.Skip != git.NotSkipped {
		return &Markdown{Why: errNoText}, nil
	}
	within, done := context.WithTimeoutCause(ctx, renderTime, errSlow)
	defer done()
	doc, err := p.doc(within, f.New)
	var old *markdown.Doc
	if err == nil {
		// Without the version before, less is known of what changed.
		old, _ = p.doc(within, f.Old)
	}
	switch {
	case ctx.Err() != nil:
		return nil, context.Cause(ctx)
	case within.Err() != nil:
		return &Markdown{Why: errSlow}, nil // the next time can go better
	case err != nil:
		p.log.Debug("cannot render a file", logging.KeyPath, f.Path, logging.KeyError, err)
	case doc.Empty():
		err = errBlank
	}
	m := &Markdown{Why: err}
	if err == nil {
		m.Doc, m.Items = doc, doc.Items(&t.Diff, old)
		for i := range m.Items {
			// The colors tell of a language, and its name can say nothing else.
			it := &m.Items[i]
			if it.OnlyLang && allKnown(doc.Blocks[it.Block].Code) {
				it.Unseen = false
			}
		}
	}
	p.keep(itemsKey{contentOf(f.File)}, m, bytesOf(m.Items)+1)
	return m, nil
}

func allKnown(code []markdown.Code) bool {
	return !slices.ContainsFunc(code, func(c markdown.Code) bool { return c.Lang != "" && !highlight.Known(c.Lang) })
}

// doc is one version in blocks. An agent writes to a file again and again, and
// the version before stays, so each is kept by itself.
func (p *Preparer) doc(ctx context.Context, v git.Version) (*markdown.Doc, error) {
	key := docKey{v.ID}
	if d, ok := lookUp[*markdown.Doc](p, key); ok {
		return d, nil
	}
	d, err := markdown.Parse(ctx, v.Text)
	if err != nil {
		return nil, err
	}
	p.keep(key, d, docFactor*len(v.Text)+blockSize*len(d.Blocks))
	return d, nil
}

// Code are the colors of the pieces of code in a Markdown file. A nil Code has
// none. It is never changed.
type Code struct {
	of map[markdown.Code]highlight.Lines
}

// Lines are the parts of a piece of code.
func (c *Code) Lines(of markdown.Code) highlight.Lines {
	if c == nil {
		return nil
	}
	return c.of[of]
}

// ReadyCode are the colors that are known already of the code in m, and whether
// that is all of them. It does not block. What stays the same while the file is
// written to keeps its colors by it.
func (p *Preparer) ReadyCode(m *Markdown) (c *Code, all bool) {
	c, all = &Code{map[markdown.Code]highlight.Lines{}}, true
	for piece := range m.code() {
		if l, ok := lookUp[highlight.Lines](p, codeKey(piece)); ok {
			c.of[piece] = l
		} else {
			all = false
		}
	}
	return c, all
}

// Code finds the colors of all code in m. It can take seconds, so draw m
// without them meanwhile. The error is the cause of ctx, and there is no other.
func (p *Preparer) Code(ctx context.Context, m *Markdown) (*Code, error) {
	within, done := context.WithTimeout(ctx, codeTime)
	defer done()
	c := &Code{map[markdown.Code]highlight.Lines{}}
	for piece := range m.code() {
		l, ok := lookUp[highlight.Lines](p, codeKey(piece))
		if !ok && within.Err() == nil {
			var err error
			l, err = p.hl.Code(within, piece.Lang, piece.Text)
			if err != nil {
				p.log.Debug("not all of a piece of code has colors", logging.KeyError, err)
			}
			if within.Err() == nil {
				p.keep(codeKey(piece), l, bytesOfAll(l)+len(piece.Text))
			}
		}
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		c.of[piece] = l
	}
	return c, nil
}

// code goes over the pieces of code that say their language.
func (m *Markdown) code() func(yield func(markdown.Code) bool) {
	return func(yield func(markdown.Code) bool) {
		if m == nil || m.Doc == nil {
			return
		}
		for _, b := range m.Doc.Blocks {
			for _, c := range b.Code {
				if c.Lang != "" && !yield(c) {
					return
				}
			}
		}
	}
}
