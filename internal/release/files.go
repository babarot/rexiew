package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/flock"
	"github.com/babarot/rexiew/internal/state"
)

// The files in the state directory. They are not in the one with the sizes of
// the panes, so that no rexiew that knows less than another drops them. Losing
// them does little harm: a release is told of once more, or an update is not.
const (
	recordFile = "release_check.json"
	lastFile   = "last_version"
	knownFile  = "known_settings"
	lockFile   = "release.lock"
)

const (
	// lockWait is how long another rexiew may hold the lock. It is held while
	// some small files are written, never while the network is waited for.
	lockWait = 5 * time.Second
	// maxFile is the most that is read of one of the files.
	maxFile = 64 << 10
)

// record is what the looks found.
type record struct {
	checked time.Time // when GitHub was last asked
	latest  Version   // the newest release it told of
	told    Version   // the last release the user was told of
}

// recordJSON is a record as it is written.
type recordJSON struct {
	Checked time.Time `json:"checked_at,omitzero"`
	Latest  string    `json:"latest,omitempty"`
	Told    string    `json:"told,omitempty"`
}

// lock is for reading and writing the files as one step.
func (c *Client) lock(ctx context.Context) (unlock func(), err error) {
	return flock.Lock(ctx, filepath.Join(c.dir, lockFile), lockWait)
}

// change reads the record, has edit change it, and writes it when edit says
// so. No other rexiew comes between.
func (c *Client) change(ctx context.Context, edit func(*record) bool) error {
	unlock, err := c.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	r, _ := c.readRecord() // one that cannot be read is replaced
	if !edit(&r) {
		return nil
	}
	out := recordJSON{Checked: r.checked.UTC()}
	if !r.latest.IsZero() {
		out.Latest = r.latest.plain()
	}
	if !r.told.IsZero() {
		out.Told = r.told.plain()
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return state.Replace(filepath.Join(c.dir, recordFile), append(b, '\n'))
}

// readRecord is the record, empty when there is none or it cannot be read.
func (c *Client) readRecord() (record, error) {
	b, err := c.read(recordFile)
	if err != nil || b == nil {
		return record{}, err
	}
	var in recordJSON
	if err := json.Unmarshal(b, &in); err != nil {
		return record{}, fmt.Errorf("%s: %w", recordFile, err)
	}
	r := record{checked: in.Checked}
	// One that is no version is as good as none.
	r.latest, _ = ParseVersion(in.Latest)
	r.told, _ = ParseVersion(in.Told)
	return r, nil
}

// readLast is the version that started last, zero when that is not known.
func (c *Client) readLast() (Version, error) {
	b, err := c.read(lastFile)
	if err != nil || b == nil {
		return Version{}, err
	}
	v, err := ParseVersion(strings.TrimSpace(string(b)))
	if err != nil {
		return Version{}, fmt.Errorf("%s: %w", lastFile, err)
	}
	return v, nil
}

func (c *Client) writeLast(v Version) error {
	return state.Replace(filepath.Join(c.dir, lastFile), []byte(v.plain()+"\n"))
}

var settingName = regexp.MustCompile(`^[a-z0-9_.-]+$`)

// readKnown are the settings that were there up to now, none when that is not
// known. A line that cannot be the name of one is left out.
func (c *Client) readKnown() ([]string, error) {
	b, err := c.read(knownFile)
	if err != nil {
		return nil, err
	}
	var out []string
	for line := range strings.Lines(string(b)) {
		if name := strings.TrimSpace(line); settingName.MatchString(name) {
			out = append(out, name)
		}
	}
	return out, nil
}

func (c *Client) writeKnown(names []string) error {
	return state.Replace(filepath.Join(c.dir, knownFile), []byte(strings.Join(names, "\n")+"\n"))
}

// read is one of the files, nil when it is not there.
func (c *Client) read(name string) ([]byte, error) {
	path := filepath.Join(c.dir, name)
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() { // reading a pipe could wait for ever
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxFile {
		return nil, fmt.Errorf("%s: larger than %d bytes", path, maxFile)
	}
	return b, nil
}
