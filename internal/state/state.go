// Package state keeps how the screen was left, for the next time it opens. It
// is not a setting: the config file says how things start, and this how they
// were last. Losing it does no harm, so whoever reads it goes on without.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/babarot/rexiew/internal/replace"
)

// fileName is the file in rexiew's state directory.
const fileName = "state.json"

// The names in the file.
const (
	listWidth  = "list_width"
	listHeight = "list_height"
)

// State is what was kept, 0 for what was not.
type State struct {
	// ListWidth is the columns of the file list when it is beside the diff,
	// and ListHeight its rows when it is above or below.
	ListWidth, ListHeight int
}

// Store is the state file. Several rexiew share it, one in each pane.
type Store struct {
	path string
	mu   sync.Mutex // one change at a time within this process
}

// Open is the store in dir, rexiew's state directory. It touches no file.
func Open(dir string) *Store { return &Store{path: filepath.Join(dir, fileName)} }

// Load reads what was kept. The error is only for the log: what could be read
// is returned with it.
func (s *Store) Load() (State, error) {
	doc, err := s.read()
	if err != nil {
		return State{}, err
	}
	w, werr := size(doc, listWidth)
	h, herr := size(doc, listHeight)
	return State{ListWidth: w, ListHeight: h}, errors.Join(werr, herr)
}

// SaveListWidth keeps the width of the file list.
func (s *Store) SaveListWidth(n int) error { return s.save(listWidth, n) }

// SaveListHeight keeps the height of the file list.
func (s *Store) SaveListHeight(n int) error { return s.save(listHeight, n) }

// errBroken is a file whose contents are not ours.
var errBroken = errors.New("not a JSON object")

// read is the file with each value as it is written, so that those of a newer
// rexiew are written back as they were. It is empty when there is no file.
func (s *Store) read() (map[string]json.RawMessage, error) {
	doc := map[string]json.RawMessage{}
	fi, err := os.Stat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() { // reading a pipe could wait for ever
		return nil, fmt.Errorf("%s: not a regular file", s.path)
	}
	b, err := replace.ReadFile(s.path)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w: %w", s.path, errBroken, err)
	}
	if doc == nil { // null
		return nil, fmt.Errorf("%s: %w", s.path, errBroken)
	}
	return doc, nil
}

func size(doc map[string]json.RawMessage, name string) (int, error) {
	raw, ok := doc[name]
	if !ok {
		return 0, nil
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return max(n, 0), nil
}

// save changes one value. The file is read again first, as another rexiew may
// have written it, and only this value is replaced. It is written whole under
// another name and renamed, so nobody reads half of it. Two that save at the
// very same moment can still lose the one's value, which is worth no lock.
//
// A file that cannot be read is left alone. One that is not JSON is kept
// under another name, in case someone can use it. The first one kept stays:
// a second name for the file, made only when it is free, cannot put what
// another rexiew just wrote in its place.
func (s *Store) save(name string, n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.read()
	switch {
	case errors.Is(err, errBroken):
		path := s.path
		if to, err := filepath.EvalSymlinks(path); err == nil {
			path = to // the file itself is kept, not the link to it
		}
		if err := os.Link(path, path+".broken"); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		doc = map[string]json.RawMessage{}
	case err != nil:
		return err
	}
	if doc[name], err = json.Marshal(n); err != nil {
		return err
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return Replace(s.path, append(b, '\n'))
}

// Replace writes a file whole, by a temporary one beside it that is renamed, so
// nobody reads half of it. A link stays one: the file it leads to is replaced.
// The folder is made when it is not there.
func Replace(path string, b []byte) error {
	if to, err := filepath.EvalSymlinks(path); err == nil {
		path = to
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	err = errors.Join(werr, tmp.Close())
	if err == nil {
		err = replace.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
