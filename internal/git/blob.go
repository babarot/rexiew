package git

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/babarot/rexiew/internal/run"
)

// blob is a version of a file in the object database.
type blob struct {
	Content
	id     string
	read   bool // whether Text, Lines and binary are known
	binary bool
	wanted bool // whether a file of this Diff shows it
}

// skip is why b is left out, now that it was read.
func (b *blob) skip() Skip {
	switch {
	case b.binary:
		return Binary
	case b.Lines > MaxFileLines:
		return TooManyLines
	}
	return NotSkipped
}

// fill reads the texts of files, which are sorted, and leaves out what is over
// a limit. The sizes are asked for first: which files are left out then
// depends on the files alone, and nothing large is read.
func (r *Repo) fill(ctx context.Context, files []File) error {
	blobs, err := r.lookUp(ctx, files)
	if err != nil {
		return err
	}
	of := func(v Version) *blob { return blobs[v.ID] } // nil for a submodule or no file

	var total int64
	var unread []*blob
	for i := range files {
		f := &files[i]
		var size int64
		for _, v := range []*Version{&f.Old, &f.New} {
			b := of(*v)
			if b == nil {
				continue
			}
			v.Size = b.Size
			size += b.Size
			if b.Size > MaxFileBytes {
				f.Skip = TooManyBytes
			}
		}
		if f.Skip != NotSkipped {
			continue
		}
		if total+size > r.limits.diffBytes {
			f.Skip = NoRoom
			continue
		}
		total += size
		for _, v := range []Version{f.Old, f.New} {
			if b := of(v); b != nil && !b.wanted {
				b.wanted = true
				if !b.read {
					unread = append(unread, b)
				}
			}
		}
	}
	if err := r.readBlobs(ctx, unread); err != nil {
		return err
	}
	for i := range files {
		fillFile(&files[i], of)
	}
	r.remember(blobs)
	return nil
}

func fillFile(f *File, of func(Version) *blob) {
	if f.Skip == NotSkipped {
		for _, v := range []*Version{&f.Old, &f.New} {
			b := of(*v)
			if b == nil {
				continue
			}
			v.Content = b.Content
			// Binary says more than a number of lines.
			if s := b.skip(); s != NotSkipped && f.Skip != Binary {
				f.Skip = s
			}
		}
	}
	if f.Skip != NotSkipped {
		f.Old.Text, f.New.Text = "", ""
	}
}

// lookUp is the blobs of files by ID, each with its size. The ones the last
// Diff read come with their text.
func (r *Repo) lookUp(ctx context.Context, files []File) (map[string]*blob, error) {
	r.blobMu.Lock()
	last := r.blobs
	r.blobMu.Unlock()
	blobs := map[string]*blob{}
	var ask []*blob
	for _, f := range files {
		for _, v := range []Version{f.Old, f.New} {
			if v.ID == "" || v.Mode == gitlink || blobs[v.ID] != nil {
				continue
			}
			b := &blob{id: v.ID}
			if l := last[v.ID]; l != nil {
				*b = *l // a copy, since another Diff may be reading l
				b.wanted = false
			} else {
				ask = append(ask, b)
			}
			blobs[v.ID] = b
		}
	}
	return blobs, r.askSizes(ctx, ask)
}

// remember keeps blobs for the next Diff, with the texts of only those shown,
// so that no more than the limit stays in memory.
func (r *Repo) remember(blobs map[string]*blob) {
	for _, b := range blobs {
		if !b.wanted {
			*b = blob{id: b.id, Content: Content{Size: b.Size}}
		}
	}
	r.blobMu.Lock()
	r.blobs = blobs
	r.blobMu.Unlock()
}

func (r *Repo) askSizes(ctx context.Context, blobs []*blob) error {
	if len(blobs) == 0 {
		return nil
	}
	return r.catFile(ctx, "--batch-check", blobs, func(*bufio.Reader, *blob) error { return nil })
}

// Decompressing takes most of the time, so many blobs are read by several
// gits at once.
const (
	maxReaders     = 8
	minPerReader   = 128
	copyBufferSize = 32 << 10
)

func (r *Repo) readBlobs(ctx context.Context, blobs []*blob) error {
	if len(blobs) == 0 {
		return nil
	}
	n := max(1, min(runtime.GOMAXPROCS(0), maxReaders, len(blobs)/minPerReader))
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	var once sync.Once
	var first error // the one that stopped the others
	for k := range n {
		part := blobs[k*len(blobs)/n : (k+1)*len(blobs)/n]
		wg.Go(func() {
			buf := make([]byte, copyBufferSize)
			err := r.catFile(ctx, "--batch", part, func(br *bufio.Reader, b *blob) error {
				return b.readFrom(br, buf)
			})
			if err != nil {
				once.Do(func() { first = err; cancel(err) })
			}
		})
	}
	wg.Wait()
	return first
}

// readFrom reads the text of b, of which the size is known, and the newline
// after it.
func (b *blob) readFrom(br *bufio.Reader, buf []byte) error {
	var text strings.Builder
	text.Grow(int(b.Size))
	n, err := io.CopyBuffer(&text, io.LimitReader(br, b.Size), buf)
	if err != nil {
		return err
	}
	if n < b.Size {
		return errCut(io.EOF)
	}
	if _, err := br.Discard(1); err != nil {
		return errCut(err)
	}
	b.read = true
	b.Text, b.Lines, b.binary = text.String(), countLines(text.String()), isBinary(text.String())
	if b.skip() != NotSkipped {
		b.Text = ""
	}
	return nil
}

// catFile runs git cat-file in one of its batch modes for blobs. It takes the
// size of each from the line git writes about it, and then calls body, which
// reads what follows the line.
func (r *Repo) catFile(ctx context.Context, mode string, blobs []*blob, body func(*bufio.Reader, *blob) error) error {
	var ids strings.Builder
	for _, b := range blobs {
		ids.WriteString(b.id + "\n")
	}
	c := r.cmd("cat-file", mode, "--buffer")
	c.Stdin = strings.NewReader(ids.String())
	return run.Stream(ctx, c, func(out io.Reader) error {
		br := bufio.NewReader(out)
		for _, b := range blobs {
			line, err := br.ReadString('\n')
			if err != nil {
				return errCut(err)
			}
			// "<ID> <type> <size>", or "<ID> missing". A file whose text is
			// missing must not be shown as empty.
			f := strings.Fields(line)
			if len(f) != 3 || f[1] != "blob" {
				return fmt.Errorf("cannot read an object: %s", strings.TrimSpace(line))
			}
			if b.Size, err = strconv.ParseInt(f[2], 10, 64); err != nil {
				return err
			}
			if err := body(br, b); err != nil {
				return err
			}
		}
		return nil
	})
}

func isBinary(s string) bool { return strings.IndexByte(s, 0) >= 0 }

// countLines counts a last line with no newline too.
func countLines(s string) int {
	n := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}
