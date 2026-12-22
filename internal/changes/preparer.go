package changes

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"unsafe"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/logging"
)

const (
	// contextLines is how many lines that did not change are shown around a
	// change, as in git diff.
	contextLines = 3
	// maxKept is the memory for what was prepared. A file of the
	// largest takes about 10 MB with its colors and one of a few hundred lines
	// about 70 KB, so this holds several of the one or nearly a thousand of the
	// other, and is half of what the texts of all the files may take.
	maxKept = 64 << 20
)

// Text is the lines of a file, ready to draw but for their colors. It has no
// rows when the text of the file is left out. It is never changed, and can be
// used by several goroutines at once.
type Text struct {
	diff.Diff
	// Hunks are the parts to show. What is between them, before the first and
	// after the last is folded; the rows of it are in Rows.
	Hunks []diff.Hunk

	// pair is, for each row, one more than the index of the row that took its
	// place or that it took the place of, and 0 where there is none. It is nil
	// when no row has one.
	pair []int32

	mu    sync.Mutex
	words map[int][]diff.Span // by row, of those asked for
}

// Pair is the row that took the place of row, or that row took the place of,
// and -1 when there is none.
func (t *Text) Pair(row int) int {
	if t.pair == nil {
		return -1
	}
	return int(t.pair[row]) - 1
}

// Words are the words to mark in Rows[row]: those that differ from the line
// it took the place of, or that took its place. They are found when they are
// first asked for, since in the hardest files it takes seconds to find all.
func (t *Text) Words(row int) []diff.Span {
	other := t.Pair(row)
	if other < 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if w, ok := t.words[row]; ok {
		return w
	}
	from, to := row, other
	if from > to { // the deleted line comes first
		from, to = to, from
	}
	if t.words == nil {
		t.words = map[int][]diff.Span{}
	}
	t.words[from], t.words[to] = diff.Inline(t.Rows[from].Text, t.Rows[to].Text)
	return t.words[row]
}

// Colors are the parts of the code of a file. A nil Colors has none, and so
// has the zero one. It is never changed.
type Colors struct{ old, new highlight.Lines }

// Row is the parts of the line in row, a row of the Text of the same file.
func (c *Colors) Row(row diff.Row) []highlight.Span {
	if c == nil {
		return nil
	}
	if row.New != 0 {
		return c.new.At(row.New)
	}
	return c.old.At(row.Old)
}

// Preparer makes files ready to draw, and keeps what it made. All of it goes
// by the content of a file and not by its name or time, so what is kept is
// right for as long as it is kept: a read that changed other files costs
// nothing here. It can be used by several goroutines at once.
type Preparer struct {
	hl  *highlight.Highlighter
	log *slog.Logger

	mu   sync.Mutex
	kept kept
}

// NewPreparer makes a Preparer that has nothing yet.
func NewPreparer(hl *highlight.Highlighter, log *slog.Logger) *Preparer {
	return &Preparer{hl: hl, log: log, kept: kept{limit: maxKept}}
}

// Ready is what is known of f already, nil for each that is not. It does not
// block, so a file seen before can be drawn at once.
func (p *Preparer) Ready(f File) (*Text, *Colors) {
	if f.Skip != git.NotSkipped {
		return &Text{}, &Colors{}
	}
	t, _ := lookUp[*Text](p, contentOf(f.File))
	from, to, ok := p.knownColors(f)
	if !ok {
		return t, nil
	}
	return t, &Colors{from, to}
}

// Text is the lines of f. It takes a few milliseconds, and a second for a large
// file made to be hard. End ctx when f is no longer wanted; the error is its
// cause, and there is no other.
func (p *Preparer) Text(ctx context.Context, f File) (*Text, error) {
	if f.Skip != git.NotSkipped {
		return &Text{}, nil
	}
	key := contentOf(f.File)
	if t, ok := lookUp[*Text](p, key); ok {
		return t, nil
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	t := &Text{Diff: *diff.Compare(f.Old.Text, f.New.Text)}
	t.Hunks = t.Diff.Hunks(contextLines)
	t.findPairs()
	p.keep(key, t, t.size()+len(f.Old.Text)+len(f.New.Text))
	return t, nil
}

func (t *Text) findPairs() {
	if t.Added == 0 || t.Deleted == 0 {
		return
	}
	t.pair = make([]int32, len(t.Rows))
	for _, h := range t.Hunks {
		for _, p := range t.Pairs(h.Start, h.End) {
			if p.Old >= 0 && p.New >= 0 && p.Old != p.New {
				t.pair[p.Old], t.pair[p.New] = int32(p.New+1), int32(p.Old+1)
			}
		}
	}
}

// size is about how many bytes t takes, without the texts. The words are left
// out: they are few, being only those of the lines that were on the screen.
func (t *Text) size() int {
	return bytesOf(t.Rows) + bytesOf(t.Hunks) + bytesOf(t.pair)
}

// Colors are the parts of the code of f. It can take seconds, so draw the
// Text without them meanwhile. A file that is in no known language, is too
// large or is too hard to read has none, or has them down to some line only.
// End ctx when f is no longer wanted; the error is its cause, and there is no
// other.
func (p *Preparer) Colors(ctx context.Context, f File) (*Colors, error) {
	from, to := colored(f)
	var c Colors
	var wg sync.WaitGroup
	wg.Go(func() { c.old = p.lines(ctx, from) })
	wg.Go(func() { c.new = p.lines(ctx, to) })
	wg.Wait()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return &c, nil
}

// version is one version of a file to find the colors of. The name is for
// telling the language.
type version struct {
	key  versionKey
	text string
}

type versionKey struct{ name, id string }

// colored are the versions of f that need colors. The old one is seen only in
// the lines deleted. Each is kept by itself, so an edit costs only the new one.
func colored(f File) (from, to version) {
	name := f.OldPath
	if name == "" {
		name = f.Path
	}
	if f.Deleted > 0 {
		from = version{versionKey{name, f.Old.ID}, f.Old.Text}
	}
	return from, version{versionKey{f.Path, f.New.ID}, f.New.Text}
}

func (p *Preparer) knownColors(f File) (from, to highlight.Lines, ok bool) {
	a, b := colored(f)
	from, okFrom := p.knownLines(a)
	to, okTo := p.knownLines(b)
	return from, to, okFrom && okTo
}

func (p *Preparer) knownLines(v version) (highlight.Lines, bool) {
	if v.text == "" {
		return nil, true
	}
	return lookUp[highlight.Lines](p, v.key)
}

func (p *Preparer) lines(ctx context.Context, v version) highlight.Lines {
	if l, ok := p.knownLines(v); ok {
		return l
	}
	l, err := p.hl.Lines(ctx, v.key.name, v.text)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		p.log.Debug("not all of a file has colors", logging.KeyPath, v.key.name, logging.KeyError, err)
		// With no line at all in the time there was, other files had the
		// processors, so the next time can go better.
		if errors.Is(err, highlight.ErrTooSlow) && len(l) == 0 {
			return nil
		}
	}
	p.keep(v.key, l, bytesOfAll(l)+len(v.text))
	return l
}

func lookUp[T any](p *Preparer, key any) (T, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.kept.get(key).(T)
	return v, ok
}

func (p *Preparer) keep(key, value any, size int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.kept.put(key, value, size)
}

func bytesOf[T any](s []T) int {
	var zero T
	return cap(s) * int(unsafe.Sizeof(zero))
}

func bytesOfAll[S ~[][]T, T any](ss S) int {
	n := bytesOf(ss)
	for _, s := range ss {
		n += bytesOf(s)
	}
	return n
}
