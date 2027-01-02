package comment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/replace"
)

const (
	// pollEvery is the time between two looks at the file.
	pollEvery = time.Second
	// lockWait is how long another rexiew may hold the lock. It takes some
	// milliseconds to write, so one that holds it longer hangs.
	lockWait = 10 * time.Second
	// keepFor is how long the comments of a worktree that is gone are kept
	// after they were last written.
	keepFor = 30 * 24 * time.Hour

	lockName = ".lock"
	tmpStart = ".tmp-"
	ending   = ".json"
	badMark  = ".bad"
	sendMark = ".sending"
	sentMark = ".sent"
)

// ErrNewer is the error for a file that a newer rexiew wrote. It is left as it
// is: the comments are only kept in memory, and what becomes of them cannot be
// told to that rexiew, so sending them could send them twice.
var ErrNewer = errors.New("a newer rexiew keeps the comments of this worktree")

// Store is the file with the comments of one worktree. Several rexiew share
// it. All methods read or write files, and wait for each other and for the
// other rexiew, so none is to be called where a screen is drawn. They can be
// called at the same time.
//
// The file is the truth, not what was read last: every save reads it first
// and changes only what the user changed. A change that nobody was told of
// does no harm for that reason.
type Store struct {
	dir, worktree, name string
	format              int
	// now is set for the comments that were sent, which are dropped some time
	// after that.
	now func() time.Time
	// most is how many bytes that file may have.
	most int

	turn chan struct{} // holds one while a method runs, which guards these:
	n    int           // counts the Results
	// seen is how the file was when it was last read or written.
	seen   stamp
	looked bool // that seen is set
	// known are the comments of the file as it was then, by how they are
	// written, so that only new ones are read.
	known map[string]record
	// bad is how many files were set aside by then, and lost the number of the
	// Result that first told of the last of them.
	bad, lost int
	// done has the number of the last change written. A change can be given
	// twice, and by the second time another rexiew may have sent the comment.
	done   map[changed]int
	failed string // the failure Next last told of

	// sent is set when what other rexiew left in their drafts is to be taken in.
	sent *Store
	// unreadable are the drafts that could not be read, and leftFailed is as
	// failed for taking them in.
	unreadable map[string]bool
	leftFailed string

	every time.Duration // between two looks
	// step is called before each step of a write, for tests. An error ends
	// the write there.
	step func(name string) error
	// sync has a file or a folder on the disk. Tests that need no disk leave it
	// out, as it takes most of the time of a write.
	sync func(*os.File) error
}

// changed is a comment as one Set changes it.
type changed struct {
	by *owner
	id string
}

// Result is what is in the file after a call. Give every one to Set.Take, also
// one that comes with an error.
type Result struct {
	// Bad is where a file that could not be read was put, when this call did
	// so. It is set also when the call failed after that.
	Bad string

	n        int
	comments []Comment
	saved    map[string]change
	// lost is the number of the last Result that came after a file was set
	// aside: a comment that is not in that one was not deleted by anyone.
	lost int
}

// Len is how many comments are in the file.
func (r Result) Len() int { return len(r.comments) }

// Open is the store of a worktree, given by the real path of its top folder,
// in rexiew's state directory. It touches no file.
func Open(stateDir, worktree string) *Store {
	sum := sha256.Sum256([]byte(worktree))
	return &Store{
		dir:      filepath.Join(stateDir, "comments"),
		worktree: worktree,
		name:     hex.EncodeToString(sum[:16]) + ending,
		format:   format,
		turn:     make(chan struct{}, 1),
		done:     map[changed]int{},
		every:    pollEvery,
		step:     func(string) error { return nil },
		sync:     (*os.File).Sync,
	}
}

// OpenSent is the store of the comments of a worktree that were sent, beside that
// of Open. They are kept for thirty days, and the latest of them when they are
// many. now is the clock, which is time.Now but for tests.
func OpenSent(stateDir, worktree string, now func() time.Time) *Store {
	s := Open(stateDir, worktree)
	s.name = strings.TrimSuffix(s.name, ending) + sentMark + ending
	s.format, s.now, s.most = formatSent, now, maxSentBytes
	return s
}

func (s *Store) path() string { return filepath.Join(s.dir, s.name) }

func (s *Store) take(ctx context.Context) error {
	select {
	case s.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (s *Store) leave() { <-s.turn }

// Load reads the comments. It blocks for a read, and needs the lock only for a
// file that cannot be understood: that one is put aside under another name,
// and the Result is as if there was none. One of a newer rexiew is ErrNewer.
func (s *Store) Load(ctx context.Context) (Result, error) {
	if err := s.take(ctx); err != nil {
		return Result{}, err
	}
	defer s.leave()
	_ = s.takeLeft(ctx) // Next tries it again, and tells of it
	clear(s.unreadable)
	return s.load(ctx)
}

func (s *Store) load(ctx context.Context) (Result, error) {
	d, at, err := s.read()
	if errors.Is(err, errBroken) {
		return s.exchange(ctx, Changes{})
	}
	s.seen, s.looked = at, true
	if err != nil {
		return Result{}, err
	}
	if s.now != nil {
		d.expire(s.now()) // the next write has them out of the file
	}
	return s.result(d, nil), nil
}

// Save writes what the user changed, and gives all there is then. It blocks
// for a read, a write that is on the disk when it returns, and up to ten
// seconds for another rexiew that is writing. End ctx to wait less, as when
// the program is to end.
//
// Comments are told apart by ID, and only those in c are touched. One that the
// user deleted stays when another rexiew rewrote it to something the user has
// not seen, or when it got a reply since. The file is removed with its last comment.
//
// After an error the file is as it was, unless it could not be understood and
// was put aside: the Result tells the Set, which then has all of its comments
// to be saved. The Set still has the changes, so the next save tries them
// again; no save is needed for the comments to be sent.
func (s *Store) Save(ctx context.Context, c Changes) (Result, error) {
	if err := s.take(ctx); err != nil {
		return Result{}, err
	}
	defer s.leave()
	return s.exchange(ctx, c)
}

// exchange reads the file, puts c in it and writes it, with the lock.
func (s *Store) exchange(ctx context.Context, c Changes) (r Result, err error) {
	unlock, err := lock(ctx, s.dir)
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	s.sweep()
	d, at, err := s.read()
	bad := ""
	if errors.Is(err, errBroken) {
		if err := s.step("aside"); err != nil {
			return Result{}, err
		}
		if bad, err = setAside(s.path()); err != nil {
			return Result{}, err
		}
		d, at, err = &document{}, stamp{}, nil
	}
	s.seen, s.looked = at, true
	if err != nil {
		return Result{Bad: bad}, err
	}
	differs := d.apply(c, s.done)
	if s.now != nil {
		differs = d.expire(s.now()) || differs
	}
	if differs {
		if err := s.write(d); err != nil {
			if bad == "" {
				return Result{}, err
			}
			r = s.result(&document{}, nil) // there is no file now
			r.Bad = bad
			return r, err
		}
	}
	saved := make(map[string]change, len(c.byID))
	for id, ch := range c.byID {
		saved[id] = ch
		key := changed{ch.by, id}
		s.done[key] = max(s.done[key], ch.n)
	}
	r = s.result(d, saved)
	r.Bad = bad
	return r, nil
}

// result remembers what is in the file, and tells it.
func (s *Store) result(d *document, saved map[string]change) Result {
	s.n++
	s.failed = ""
	r := Result{n: s.n, saved: saved, comments: make([]Comment, len(d.records))}
	s.known = make(map[string]record, len(d.records))
	for i, rec := range d.records {
		r.comments[i] = rec.comment
		s.known[string(rec.raw)] = rec
	}
	// With the file set aside by another rexiew, all that is seen of it here
	// is that the comments are gone.
	bad := s.setAsides()
	if bad > s.bad {
		s.lost = s.n
	}
	r.lost, s.bad = s.lost, bad
	return r
}

func (s *Store) setAsides() int {
	n := 0
	entries, _ := os.ReadDir(s.dir) // none when there is no folder
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), s.name+badMark) {
			n++
		}
	}
	return n
}

// Next waits until another rexiew changed the file, and gives what is in it
// then. It blocks until that happens, and gives no answer for what this Store
// wrote itself. What happens while no one waits is not lost: the next call
// finds it.
//
// It looks once a second and not by what the system can notify of, which gets
// lost at times. A failure is told of once, and does not end anything: call
// Next again, unless ctx has ended.
func (s *Store) Next(ctx context.Context) (Result, error) {
	for {
		r, ok, err := s.look(ctx)
		if ok { // told only once, so also when ctx has just ended
			return r, nil
		}
		if ctx.Err() != nil {
			return Result{}, context.Cause(ctx)
		}
		if err != nil {
			return r, err
		}
		t := time.NewTimer(s.every)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return Result{}, context.Cause(ctx)
		}
	}
}

func (s *Store) look(ctx context.Context) (r Result, changed bool, err error) {
	if err := s.take(ctx); err != nil {
		return Result{}, false, err
	}
	defer s.leave()
	lerr := s.takeLeft(ctx)
	if lerr == nil {
		s.leftFailed = ""
	}
	at, err := stampOf(s.path())
	if err == nil {
		if s.looked && at.same(s.seen) {
			if lerr == nil || ctx.Err() != nil || lerr.Error() == s.leftFailed {
				return Result{}, false, nil
			}
			s.leftFailed = lerr.Error()
			return Result{}, false, lerr
		}
		if r, err = s.load(ctx); err == nil {
			return r, true, nil
		}
	}
	if ctx.Err() != nil || err.Error() == s.failed {
		return Result{}, false, nil
	}
	s.failed = err.Error()
	return r, false, err
}

// stamp tells one version of the file from another. The zero stamp is for no
// file. As every write is a new file, one with the same size and time is told
// apart too.
type stamp struct{ info fs.FileInfo }

func (a stamp) same(b stamp) bool {
	if a.info == nil || b.info == nil {
		return a.info == b.info
	}
	return os.SameFile(a.info, b.info) && a.info.Size() == b.info.Size() && a.info.ModTime().Equal(b.info.ModTime())
}

func stampOf(path string) (stamp, error) {
	fi, err := replace.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return stamp{}, nil
	}
	return stamp{fi}, err
}

// read is what is in the file, which is nothing when there is none.
func (s *Store) read() (*document, stamp, error) {
	at, err := stampOf(s.path())
	if err != nil {
		return nil, stamp{}, err
	}
	if at.info == nil {
		return &document{}, at, nil
	}
	if !at.info.Mode().IsRegular() { // reading a pipe could wait for ever
		return nil, at, fmt.Errorf("%s: not a regular file", s.path())
	}
	// When it is replaced right here, the stamp is that of the one before, and
	// the next look reads it once more.
	b, err := replace.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return &document{}, stamp{}, nil
	}
	if err != nil {
		return nil, at, err
	}
	d, err := decode(b, s.known, s.format)
	if err != nil {
		return nil, at, fmt.Errorf("%s: %w", s.path(), err)
	}
	return d, at, nil
}

// setAside gives a file another name, one that is free, and returns it.
func setAside(path string) (string, error) {
	for n := 1; ; n++ {
		bad := path + badMark
		if n > 1 {
			bad += fmt.Sprintf(".%d", n)
		}
		// A link fails on a name that is taken, where a rename replaces it.
		err := os.Link(path, bad)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return bad, replace.Remove(path)
	}
}

// write puts d in the place of the file, or removes the file when d has no
// comment. It is on the disk when this returns, and whoever reads meanwhile
// finds the old file or the new one, whole.
func (s *Store) write(d *document) error {
	if len(d.records) == 0 {
		if err := s.step("remove"); err != nil {
			return err
		}
		if err := replace.Remove(s.path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		s.seen = stamp{}
		s.syncDir()
		return nil
	}
	b, err := d.encode(s.worktree, s.format)
	if err == nil && s.now != nil && len(b) > s.most {
		d.fit(s.most, s.worktree, s.format)
		if len(d.records) == 0 {
			return s.write(d)
		}
		b, err = d.encode(s.worktree, s.format)
	}
	if err != nil {
		return err
	}
	if err := s.step("create"); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, tmpStart+"*") // for the user alone
	if err != nil {
		return err
	}
	err = s.fill(tmp, b)
	var at stamp
	if err == nil { // after it is closed, as only then Windows tells the time
		at, err = stampOf(tmp.Name())
	}
	if err == nil {
		if err = s.step("rename"); err == nil {
			err = replace.Rename(tmp.Name(), s.path())
		}
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	s.seen = at
	_ = s.step("done")
	s.syncDir()
	return nil
}

func (s *Store) fill(f *os.File, b []byte) error {
	half := len(b) / 2
	_, err := f.Write(b[:half])
	if err == nil {
		err = s.step("write")
	}
	if err == nil {
		_, err = f.Write(b[half:])
	}
	if err == nil {
		err = s.step("sync")
	}
	if err == nil {
		// Without it, a power cut could leave the new name on an empty file.
		err = s.sync(f)
	}
	return errors.Join(err, f.Close())
}

// syncDir has the names of the files on the disk. Not every file system can,
// and what is there without it is one of the two versions.
func (s *Store) syncDir() {
	if d, err := os.Open(s.dir); err == nil {
		_ = s.sync(d)
		_ = d.Close()
	}
}

// sweep removes what a write that was cut off left. With the lock, no one is
// writing.
func (s *Store) sweep() {
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tmpStart) {
			_ = os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
}

// Clean removes the files of worktrees that are gone, of comments that were sent
// too, and that nobody wrote for
// thirty days before now. That a folder is not there is not enough: it can be
// on a disk that is not connected. A file that cannot be understood, a newer
// rexiew's and one that was set aside stay.
//
// It blocks for the lock and for reading those files. Run it once, some time
// after the start.
func (s *Store) Clean(ctx context.Context, now time.Time) error {
	if err := s.take(ctx); err != nil {
		return err
	}
	defer s.leave()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	old := func(path string) bool {
		fi, err := os.Lstat(path)
		return err == nil && fi.Mode().IsRegular() && now.Sub(fi.ModTime()) > keepFor
	}
	derr := s.cleanDrafts(old)
	entries = slices.DeleteFunc(entries, func(e fs.DirEntry) bool {
		return !strings.HasSuffix(e.Name(), ending) || e.Name() == s.name || !old(filepath.Join(s.dir, e.Name()))
	})
	if len(entries) == 0 {
		return derr
	}
	unlock, err := lock(ctx, s.dir)
	if err != nil {
		return err
	}
	defer unlock()
	errs := []error{derr}
	for _, e := range entries {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		path := filepath.Join(s.dir, e.Name())
		if !old(path) { // written while the lock was not here yet
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		most := format
		if strings.HasSuffix(e.Name(), sentMark+ending) {
			most = formatSent
		}
		worktree, err := worktreeOf(b, most)
		if err != nil {
			continue
		}
		if _, err := os.Stat(worktree); errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, os.Remove(path))
		}
	}
	return errors.Join(errs...)
}

// apply puts what the user changed in d, but for what done has already, and
// tells whether d is another one then.
func (d *document) apply(c Changes, done map[changed]int) bool {
	differs := false
	ids := slices.SortedFunc(maps.Keys(c.byID), func(a, b string) int { return c.byID[a].n - c.byID[b].n })
	for _, id := range ids {
		ch := c.byID[id]
		if ch.n <= done[changed{ch.by, id}] {
			continue
		}
		at := slices.IndexFunc(d.records, func(r record) bool { return r.comment.ID == id })
		switch {
		case ch.deleted && at < 0:
		case ch.deleted:
			if slices.ContainsFunc(ch.seen, func(c Comment) bool { return c.sawAll(d.records[at].comment) }) {
				d.records = slices.Delete(d.records, at, at+1)
				differs = true
			}
		case at < 0:
			d.records = append(d.records, record{comment: ch.comment})
			differs = true
		default:
			// It may have got a reply that the Set has not read.
			d.records[at] = record{comment: ch.comment.with(d.records[at].comment.replies())}
			differs = true
		}
	}
	return differs
}
