package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/release"
	"github.com/babarot/rexiew/internal/text"
)

// shelf has the releases of rexiew. Its files are real ones, and what would come
// from the network is what the test says.
type shelf struct {
	*release.Client
	t    testing.TB
	dir  string
	wait func() time.Duration

	mu     sync.Mutex
	latest string // the newest release that a look finds
	notes  release.Notes
	err    error // of a read of the notes
	hangs  bool  // whatever comes from the network never does
	looks  int   // with the setting on
	reads  int
	told   int // how often this pane was the one to tell that a release is out
}

func newShelf(t testing.TB, dir string, wait func() time.Duration) *shelf {
	s := &shelf{t: t, dir: dir, wait: wait}
	s.runs("0.1.0", true)
	return s
}

// runs has this rexiew be another version, or no release.
func (s *shelf) runs(version string, released bool) {
	s.Client = release.New(release.Options{Dir: s.dir, Running: version, Released: released})
}

func (s *shelf) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

func (s *shelf) write(name, text string) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		s.t.Error(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(text), 0o600); err != nil {
		s.t.Error(err)
	}
}

// installed has another pane have started with this version.
func (s *shelf) installed(version string) { s.write("last_version", version+"\n") }

// known has a look of another pane have found this release.
func (s *shelf) known(version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record := map[string]any{}
	if b, err := os.ReadFile(filepath.Join(s.dir, "release_check.json")); err == nil {
		if err := json.Unmarshal(b, &record); err != nil {
			s.t.Error(err)
		}
	}
	record["latest"] = version
	b, err := json.Marshal(record)
	if err != nil {
		s.t.Error(err)
	}
	s.write("release_check.json", string(b))
}

// takes lets the time of one request pass.
func (s *shelf) takes(ctx context.Context) error {
	wait := s.wait()
	s.mu.Lock()
	if s.hangs {
		wait = 1000 * time.Hour
	}
	s.mu.Unlock()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (s *shelf) Look(ctx context.Context, check bool) (release.Status, error) {
	if check {
		s.mu.Lock()
		s.looks++
		latest := s.latest
		s.mu.Unlock()
		if err := s.takes(ctx); err != nil {
			return release.Status{}, err
		}
		if latest != "" {
			s.known(latest)
		}
	}
	return s.Status(check)
}

func (s *shelf) Claim(ctx context.Context, v release.Version) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mine, err := s.Client.Claim(ctx, v)
	if mine {
		s.told++
	}
	return mine, err
}

func (s *shelf) Notes(ctx context.Context) (release.Notes, error) {
	s.mu.Lock()
	s.reads++
	s.mu.Unlock()
	if err := s.takes(ctx); err != nil {
		return release.Notes{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notes, s.err
}

func versionAt(t testing.TB, s string) release.Version {
	t.Helper()
	v, err := release.ParseVersion(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// someNotes are the notes of three releases, the one that runs in the middle.
func someNotes(t testing.TB) release.Notes {
	line := func(s string) text.Line { return text.Clean(s).Line() }
	change := func(n int, title string) release.Change { return release.Change{Title: line(title), Number: n} }
	return release.Notes{At: versionAt(t, "0.2.0"), Releases: []release.Release{
		{Version: versionAt(t, "0.2.0"), Date: line("2026-12-20"), Groups: []release.Group{
			{Name: line("New Features"), Changes: []release.Change{
				change(58, "Read what's new from the key list, and tell of a new release"),
				change(61, "Keep lines in sight around the cursor with `diff.scrolloff`"),
			}},
			{Name: line("Bug fixes"), Changes: []release.Change{change(60, "Keep the comment box on the screen after the terminal shrinks")}},
		}},
		{Version: versionAt(t, "0.1.0"), Date: line("2026-12-02"), Groups: []release.Group{
			{Name: line("New Features"), Changes: []release.Change{change(51, "Pick the branch to compare with"), change(49, "Send the review to the agent beside the pane")}},
		}},
		{Version: versionAt(t, "0.0.9"), Date: line("2026-11-18"), Groups: []release.Group{
			{Name: line("Changes"), Changes: []release.Change{change(0, "Write comments in a box under their lines")}},
		}},
	}}
}
