// Package release knows about the releases of rexiew: whether a newer one is
// out, whether one was installed while this rexiew runs, what changed in each,
// and what to tell after an update. rexiew never replaces itself; it only
// tells.
//
// Several rexiew run at once, one in each pane, and some stay open for days.
// What is found is kept in files they share, so that one of them looks for all
// and each thing is told once.
//
// Nothing about the user or the repository is sent, and no token. What comes
// back is text that a stranger may have written, also in the release notes: a
// title in them is that of a pull request.
package release

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/xdg"
)

const (
	repository = "babarot/rexiew"

	// Page is where people find the releases, for when the notes cannot be
	// read.
	Page = "https://github.com/" + repository + "/releases"

	// Every is the time between two calls of Look while rexiew runs. Most of
	// them only read a file.
	Every = time.Hour
	// between is the time between two looks at GitHub.
	between = 24 * time.Hour

	// noCheck is the environment variable that stops looking, when it is set
	// to anything.
	noCheck = "REXIEW_NO_UPDATE_CHECK"
)

// Options are what a Client is made of.
type Options struct {
	// Dir is rexiew's state directory.
	Dir string
	// Running is the version of this rexiew, and Released whether it is a
	// build of the release workflow. Any other build is updated by whoever
	// built it, and may be newer than the last release: it does not look, and
	// has no part in what is kept.
	Running  string
	Released bool
	// Env may stop looking.
	Env xdg.Env

	// Site and Files stand in for GitHub in tests: the page of the repository,
	// and where its files are by tag. Empty, they are the real ones.
	Site, Files string
	// Now is the clock, time.Now when nil.
	Now func() time.Time
}

// Client is what one rexiew knows about the releases. All methods read files,
// and some wait for the network or for another rexiew, so none is to be called
// where a screen is drawn. They can be called at the same time.
//
// An error is for the log. What is returned with it can be used.
type Client struct {
	dir         string
	running     Version // zero when it is none that can be compared
	released    bool
	stopped     bool // by the environment
	site, files string
	now         func() time.Time
	http        *http.Client
	lookTime    time.Duration
	notesTime   time.Duration

	mu    sync.Mutex
	notes Notes // the last that were read
}

// New is a Client. It touches no file.
func New(o Options) *Client {
	c := &Client{
		dir: o.Dir, released: o.Released, stopped: o.Env.Get(noCheck) != "",
		site:  cmp.Or(o.Site, "https://github.com/"+repository),
		files: cmp.Or(o.Files, "https://raw.githubusercontent.com/"+repository),
		now:   o.Now, http: newHTTP(), lookTime: lookTime, notesTime: notesTime,
	}
	if c.now == nil {
		c.now = time.Now
	}
	c.running, _ = ParseVersion(o.Running)
	return c
}

// takesPart reports whether this rexiew looks for releases and keeps what it
// finds.
func (c *Client) takesPart() bool { return c.released && !c.running.IsZero() }

// looks reports whether to look at GitHub. check is the setting release.check.
func (c *Client) looks(check bool) bool { return check && !c.stopped && c.takesPart() }

// Status is what is known about newer releases. The zero value is nothing.
type Status struct {
	// Newer is a version newer than the one that runs, zero when none is
	// known.
	Newer Version
	// Installed is that Newer is on this computer already: another pane
	// started with it, and this one has to be opened again to use it. It comes
	// before a version that is out and newer still, as it is the nearer step.
	Installed bool

	running Version
}

// Status tells what is known without looking: call it when the pane gets the
// focus and when the list of the keys opens. check is the setting
// release.check. Without it nothing is said about a version that is out, but
// one that is installed is told of, which takes no look.
func (c *Client) Status(check bool) (Status, error) {
	if !c.takesPart() {
		return Status{}, nil
	}
	s := Status{running: c.running}
	last, err := c.readLast()
	if last.Compare(c.running) > 0 {
		s.Newer, s.Installed = last, true
		return s, err
	}
	if !c.looks(check) {
		return s, err
	}
	r, rerr := c.readRecord()
	if r.latest.Compare(c.running) > 0 {
		s.Newer = r.latest
	}
	return s, errors.Join(err, rerr)
}

// Look looks for a newer release when the last look, of any pane, was a day
// ago, and tells what is known then. Call it after Started, and then each
// Every. check is the setting release.check as it is now.
func (c *Client) Look(ctx context.Context, check bool) (Status, error) {
	var err error
	if c.looks(check) {
		err = c.look(ctx)
	}
	s, serr := c.Status(check)
	return s, errors.Join(err, serr)
}

func (c *Client) look(ctx context.Context) error {
	if r, _ := c.readRecord(); !c.due(r) {
		return nil
	}
	// The time is written first, so that one pane looks and not all, and so
	// that one without a network does not try again each hour. When it cannot
	// be written nobody looks, or every pane would each time.
	mine := false
	err := c.change(ctx, func(r *record) bool {
		mine = c.due(*r) // another pane may have been first
		if mine {
			r.checked = c.now()
		}
		return mine
	})
	if err != nil || !mine {
		return err
	}
	latest, err := c.latest(ctx)
	if err != nil {
		return err // what was known before stays
	}
	return c.change(ctx, func(r *record) bool {
		r.latest = latest
		return true
	})
}

// due reports whether it is time to look again. A time that is still to come
// is of a clock that was set back since. Some seconds are left to a clock that
// is only being corrected.
func (c *Client) due(r record) bool {
	ago := c.now().Sub(r.checked)
	return ago >= between || ago < -time.Minute
}

// Claim reports whether this pane is the one to tell that v is out. Of all
// panes it is true for one, once for each version. Call it when there is room
// to tell it, and tell it only when it is true. When that cannot be written
// down it is false: telling nothing is better than telling it in every pane,
// each time.
func (c *Client) Claim(ctx context.Context, v Version) (bool, error) {
	if v.IsZero() || !c.takesPart() {
		return false, nil
	}
	mine := false
	err := c.change(ctx, func(r *record) bool {
		mine = r.told.Compare(v) < 0
		if mine {
			r.told = v
		}
		return mine
	})
	return mine && err == nil, err
}

// Updated is what to tell after an update. The zero value is nothing.
type Updated struct {
	// From is the version that ran before, and To the one that runs now.
	From, To Version
	// Settings are the names of the settings that are new since.
	Settings []string
}

// IsZero reports whether there is nothing to tell.
func (u Updated) IsZero() bool { return u.To.IsZero() }

// Started keeps that this version runs, and tells when it is newer than the
// one before it. Call it once, when rexiew starts. Of several that start at
// the same moment only the first has something to tell. settings are the names
// of all settings but the keys.
//
// Nothing is told on the first run, nor when it cannot be written down. An
// older version is kept as well: after a step back nothing is installed that
// is newer.
func (c *Client) Started(ctx context.Context, settings []string) (Updated, error) {
	if !c.takesPart() {
		return Updated{}, nil
	}
	if last, err := c.readLast(); err == nil && last == c.running {
		if known, err := c.readKnown(); err == nil && len(added(known, settings)) == 0 {
			return Updated{}, nil // as most times, and no need to wait
		}
	}
	unlock, err := c.lock(ctx)
	if err != nil {
		return Updated{}, err
	}
	defer unlock()

	// What cannot be read is as if it were not there, and is replaced.
	last, lerr := c.readLast()
	known, kerr := c.readKnown()
	fresh := added(known, settings)
	if len(fresh) > 0 {
		// The names that are gone stay known, so that a step back to an older
		// version and forth tells of nothing twice.
		if err := c.writeKnown(slices.Concat(known, fresh)); err != nil {
			kerr = errors.Join(kerr, err)
			fresh = nil
		}
	}
	if len(known) == 0 {
		fresh = nil // nobody knows which were there before
	}
	if last != c.running {
		if err := c.writeLast(c.running); err != nil {
			return Updated{}, errors.Join(lerr, kerr, err)
		}
	}
	err = errors.Join(lerr, kerr)
	if last.IsZero() || last.Compare(c.running) >= 0 {
		return Updated{}, err
	}
	return Updated{From: last, To: c.running, Settings: fresh}, err
}

// added are the names that are not known.
func added(known, names []string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(known, n) {
			out = append(out, n)
		}
	}
	return out
}

// Mark is what to say beside a version in the release notes.
type Mark uint8

const (
	// Older is a version before the one that runs. Nothing is said, and
	// neither is it about any version by a build that is no release.
	Older Mark = iota
	// Current is the version that runs, with none newer installed.
	Current
	// Running is the version that runs while a newer one is installed.
	Running
	// Installed is a newer version that comes with opening the pane again.
	Installed
	// NotInstalled is a newer version that is out.
	NotInstalled
)

// Mark is what to say beside v.
func (s Status) Mark(v Version) Mark {
	switch {
	case s.running.IsZero() || v.Compare(s.running) < 0:
		return Older
	case v == s.running && s.Installed:
		return Running
	case v == s.running:
		return Current
	case s.Installed && v.Compare(s.Newer) <= 0:
		return Installed
	}
	return NotInstalled
}
