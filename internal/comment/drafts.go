package comment

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/flock"
	"github.com/babarot/rexiew/internal/replace"
)

// Where a program can be ended with no word to it, as on Windows when its
// terminal is closed, what is not in the file of the comments yet would be lost.
// So each rexiew also keeps that in a file of its own, its drafts. It is not put
// among the comments, as another rexiew would send a half-written one.
//
// The file is <worktree>.draft-<id>, and beside it is one with the ending .lock,
// whose lock the rexiew has as long as it runs. A file whose lock is free was
// left behind, and the next rexiew on the worktree takes in what is in it.

const (
	draftMark   = ".draft-"
	draftLock   = ".lock"
	draftNew    = ".new"
	draftFormat = 1
)

// Drafts is the file of what one rexiew has not saved yet. Its methods block, and
// can be called at the same time.
type Drafts struct {
	store *Store

	mu     sync.Mutex
	id     string   // empty until there is a file
	lock   *os.File // held from before the file is made
	texts  map[string]string
	last   int // the number of the last Keep
	filled bool
	closed bool
}

// Drafts has s take in what a rexiew that was ended left, and gives the file for
// the drafts of this one. sent is the store of the comments that were sent. Call
// it before s is used.
func (s *Store) Drafts(sent *Store) *Drafts {
	s.sent, s.unreadable = sent, map[string]bool{}
	return &Drafts{store: s}
}

// Keep writes what is not saved in the place of what was there, and removes the
// file when it is nothing. Comments that were deleted do not count. n is to be
// higher each time: a call that comes after one with a higher number does
// nothing.
func (d *Drafts) Keep(n int, c Changes) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || n <= d.last {
		return nil
	}
	left := leftOf(c)
	if len(left) == 0 {
		d.last = n
		return d.empty()
	}
	if err := d.begin(); err != nil {
		return err
	}
	b, texts, err := encodeLeft(left, d.store.worktree, d.texts)
	if err != nil {
		return err
	}
	path := d.store.draft(d.id)
	// It need not be on the disk: what is to be outlived is the program.
	if err := os.WriteFile(path+draftNew, b, 0o600); err != nil {
		return err
	}
	if err := replace.Rename(path+draftNew, path); err != nil {
		return err
	}
	d.texts, d.last, d.filled = texts, n, true
	return nil
}

// Close is for the end. What was kept last and is not empty stays for the next
// rexiew.
func (d *Drafts) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	d.closed = true
	if d.lock == nil {
		return
	}
	_ = d.lock.Close()
	if !d.filled {
		_ = os.Remove(d.lock.Name())
	}
}

func (d *Drafts) empty() error {
	if !d.filled {
		return nil
	}
	if err := emptyDraft(d.store.draft(d.id)); err != nil {
		return err
	}
	d.filled, d.texts = false, nil
	return nil
}

// emptyDraft has nothing in the file any more. It is emptied first, which also
// works when it cannot be removed.
func emptyDraft(path string) error {
	err := os.Truncate(path, 0)
	if rerr := replace.Remove(path); rerr == nil || errors.Is(rerr, fs.ErrNotExist) {
		return nil
	}
	return err
}

// begin makes the file for the lock and takes that.
func (d *Drafts) begin() error {
	if d.lock != nil {
		return nil
	}
	if err := os.MkdirAll(d.store.dir, 0o700); err != nil {
		return err
	}
	for {
		id := rand.Text()
		f, err := os.OpenFile(d.store.draft(id)+draftLock, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		ok, err := flock.Try(f)
		if ok && there(f) {
			d.id, d.lock = id, f
			return nil
		}
		// Another rexiew found it before it was locked, and takes it away.
		_ = f.Close()
		if err != nil {
			_ = os.Remove(f.Name())
			return err
		}
	}
}

// there tells whether f is still the file of its name.
func there(f *os.File) bool {
	mine, err := f.Stat()
	if err != nil {
		return false
	}
	now, err := os.Stat(f.Name())
	return err == nil && os.SameFile(mine, now)
}

// draft is the path of the drafts with this ID.
func (s *Store) draft(id string) string {
	return filepath.Join(s.dir, strings.TrimSuffix(s.name, ending)+draftMark+id)
}

// left is a comment as it was to be saved.
type left struct {
	comment Comment
	// seen are the versions it was written from, and none for a new comment.
	seen []version
	// other is the ID it gets when it cannot take the place of those.
	other string
}

// version is what Comment.same looks at.
type version struct {
	Text    string    `json:"text"` // its hash
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

func versionOf(c Comment) version { return version{hashOf(c.Text), c.Created, c.Updated} }

func (v version) is(c Comment) bool {
	return v.Text == hashOf(c.Text) && v.Created.Equal(c.Created) && v.Updated.Equal(c.Updated)
}

func leftOf(c Changes) []left {
	var out []left
	for _, id := range slices.SortedFunc(maps.Keys(c.byID), func(a, b string) int { return c.byID[a].n - c.byID[b].n }) {
		ch := c.byID[id]
		if ch.deleted {
			continue
		}
		l := left{comment: ch.comment, other: rand.Text()}
		for _, s := range ch.seen {
			l.seen = append(l.seen, versionOf(s))
		}
		out = append(out, l)
	}
	return out
}

type draftsJSON struct {
	Format   int     `json:"format"`
	Worktree anyText `json:"worktree"`
	// Comments is as the file of the comments.
	Comments json.RawMessage     `json:"comments"`
	Left     map[string]leftJSON `json:"left"` // by ID
}

type leftJSON struct {
	Seen  []version `json:"seen,omitempty"`
	Other string    `json:"other"`
}

// encodeLeft is the file for what is left. texts are the versions of files as they
// were written the last time, as to pack them takes the longest.
func encodeLeft(all []left, worktree string, texts map[string]string) ([]byte, map[string]string, error) {
	d := &document{texts: texts}
	f := draftsJSON{Format: draftFormat, Worktree: anyText(worktree), Left: map[string]leftJSON{}}
	for _, l := range all {
		d.records = append(d.records, record{comment: l.comment})
		f.Left[l.comment.ID] = leftJSON{l.seen, l.other}
	}
	var err error
	if f.Comments, err = d.encode(worktree, format); err != nil {
		return nil, nil, err
	}
	b, err := json.Marshal(f)
	return b, d.texts, err
}

func decodeLeft(b []byte) ([]left, string, error) {
	var f draftsJSON
	if json.Unmarshal(b, &f) != nil || f.Format != draftFormat {
		return nil, "", errBroken
	}
	d, err := decode(f.Comments, nil, format)
	if err != nil {
		return nil, "", err
	}
	var out []left
	for _, r := range d.records {
		l, ok := f.Left[r.comment.ID]
		if !ok || l.Other == "" {
			return nil, "", errBroken
		}
		out = append(out, left{r.comment, l.Seen, l.Other})
	}
	return out, string(f.Worktree), nil
}

// takeIn puts what was left in d, and tells whether d is another one then. Any of
// it can have been saved before its rexiew ended, and been sent or changed
// since, which must not bring it back. Taken in a second time, it changes
// nothing. sent are the comments that were sent.
func (d *document) takeIn(all []left, sent []record) bool {
	differs := false
	// was are the texts a comment was sent with.
	was := func(id string) (texts []string) {
		for _, r := range sent {
			if s := r.comment.Sent; s != nil && s.Origin == id {
				texts = append(texts, r.comment.Text)
			}
		}
		return texts
	}
	at := func(id string) int {
		return slices.IndexFunc(d.records, func(r record) bool { return r.comment.ID == id })
	}
	for _, l := range all {
		c, n, texts := l.comment, at(l.comment.ID), was(l.comment.ID)
		switch {
		case n >= 0 && d.records[n].comment.Text == c.Text, slices.Contains(texts, c.Text):
			continue // it was saved
		case n >= 0 && slices.ContainsFunc(l.seen, func(v version) bool { return v.is(d.records[n].comment) }):
			d.records[n] = record{comment: c}
		case len(l.seen) == 0 && (n >= 0 || len(texts) > 0):
			continue // it was saved, and changed or sent after that
		case len(l.seen) == 0:
			d.records = append(d.records, record{comment: c})
		case at(l.other) >= 0 || len(was(l.other)) > 0:
			continue // it was taken in
		default:
			// What it was written from is not there any more, and the text is not
			// to be lost.
			c.ID = l.other
			d.records = append(d.records, record{comment: c})
		}
		differs = true
	}
	return differs
}

// drafts are the IDs of the drafts of the worktrees whose files begin with start,
// with that start.
func (s *Store) drafts(start string) []string {
	entries, _ := os.ReadDir(s.dir) // none when there is no folder
	var out []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), draftLock)
		if !ok {
			name, _ = strings.CutSuffix(name, draftNew)
		}
		if strings.HasPrefix(name, start) && strings.Contains(name, draftMark) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// abandoned gives do the content of a file of drafts when no rexiew has it, and
// empties it when do tells to. The lock is held until then, so that no other
// rexiew does the same.
func (s *Store) abandoned(name string, do func(b []byte) (done bool, err error)) error {
	path := filepath.Join(s.dir, name)
	f, err := os.OpenFile(path+draftLock, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if ok, err := flock.Try(f); !ok || !there(f) {
		_ = f.Close()
		return err
	}
	b, err := replace.ReadFile(path)
	done := len(b) == 0
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err == nil && !done {
		done, err = do(b)
	}
	if err == nil && done {
		err = emptyDraft(path)
	}
	if err != nil || !done {
		_ = f.Close()
		return err
	}
	_ = os.Remove(path + draftNew)
	// While the lock is held, so that it is not that of another by then. Windows
	// removes no file that is open, and so none that another has the lock of.
	if os.Remove(f.Name()) == nil {
		return f.Close()
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	return nil
}

// takeLeft takes in what rexiew that were ended left.
func (s *Store) takeLeft(ctx context.Context) error {
	if s.sent == nil {
		return nil
	}
	var errs []error
	for _, name := range s.drafts(strings.TrimSuffix(s.name, ending) + draftMark) {
		if s.unreadable[name] {
			continue
		}
		errs = append(errs, s.abandoned(name, func(b []byte) (bool, error) {
			all, _, err := decodeLeft(b)
			if err != nil { // it stays, as it may be that of a newer rexiew
				s.unreadable[name] = true
				return false, err
			}
			return true, s.bringBack(ctx, all)
		}))
	}
	return errors.Join(errs...)
}

// bringBack writes what was left to the file of the comments.
func (s *Store) bringBack(ctx context.Context, all []left) error {
	unlock, err := lock(ctx, s.dir)
	if err != nil {
		return err
	}
	defer unlock()
	d, _, err := s.read()
	if err != nil {
		return err
	}
	// Not by its methods, which take the lock that is held here.
	sent, _, err := (&Store{dir: s.sent.dir, name: s.sent.name, format: s.sent.format}).read()
	if err != nil {
		return err
	}
	if !d.takeIn(all, sent.records) {
		return nil
	}
	err = s.write(d)
	s.looked = false // Next is to tell of it
	return err
}

// cleanDrafts is Clean for the drafts of other worktrees.
func (s *Store) cleanDrafts(old func(path string) bool) error {
	if s.sent == nil {
		return nil
	}
	var errs []error
	for _, name := range s.drafts("") {
		path := filepath.Join(s.dir, name)
		if strings.HasPrefix(name, strings.TrimSuffix(s.name, ending)+draftMark) || !old(path) {
			continue
		}
		errs = append(errs, s.abandoned(name, func(b []byte) (bool, error) {
			_, worktree, err := decodeLeft(b)
			if err != nil || worktree == "" {
				return false, nil
			}
			_, err = os.Stat(worktree)
			return errors.Is(err, fs.ErrNotExist), nil
		}))
	}
	return errors.Join(errs...)
}
