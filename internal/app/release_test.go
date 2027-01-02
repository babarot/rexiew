package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/version"
)

// releaseEnv has the test binary be a rexiew of a release: the version, then
// what stands in for GitHub. The rexiew that is built for the other tests is
// none, and looks for nothing.
const releaseEnv = "REXIEW_TEST_RELEASE"

// asTest has it be the rexiew that is built, and only so can it tell where it is
// stuck.
const asTest = releaseEnv + "= "

func asRelease() (code int, ok bool) {
	version, site, ok := strings.Cut(os.Getenv(releaseEnv), " ")
	if !ok {
		return 0, false
	}
	go tellStacks(os.Getenv(stacksEnv))
	if version == "" {
		return Run(os.Args[1:], os.Environ(), os.Stdout, os.Stderr), true
	}
	b := build{version: version, released: true, site: site + "/babarot/rexiew", files: site + "/files"}
	return b.run(os.Args[1:], os.Environ(), os.Stdout, os.Stderr), true
}

// noWayOut is an environment in which a request to anywhere but this computer
// goes to a proxy that lets nothing through, and fails the test.
func noWayOut(t *testing.T) []string {
	t.Helper()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("rexiew asked for %s %s", r.Method, r.Host)
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	return []string{"HTTP_PROXY=" + proxy.URL, "HTTPS_PROXY=" + proxy.URL}
}

const changelog = `# Changelog

## [v0.5.0](https://github.com/babarot/rexiew/compare/v0.4.0...v0.5.0) - 2026-12-20
### New Features
- Tell of a new release by @someone in https://github.com/babarot/rexiew/pull/58
### Bug fixes
- Keep the box on the screen by @someone in https://github.com/babarot/rexiew/pull/60

## [v0.4.0](https://github.com/babarot/rexiew/compare/v0.3.0...v0.4.0) - 2026-12-02
### New Features
- Pick the branch by @someone in https://github.com/babarot/rexiew/pull/51
`

// site stands in for GitHub.
type site struct {
	*httptest.Server
	mu     sync.Mutex
	latest string
	hangs  bool // no request is answered
	asked  []string
}

func newSite(t *testing.T, latest string) *site {
	t.Helper()
	s := &site{latest: latest}
	end := make(chan struct{})
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.asked = append(s.asked, r.Method+" "+r.URL.Path)
		latest, hangs := s.latest, s.hangs
		s.mu.Unlock()
		if hangs {
			select {
			case <-end:
			case <-r.Context().Done():
			}
			return
		}
		switch r.URL.Path {
		case "/babarot/rexiew/releases/latest":
			w.Header().Set("Location", "/babarot/rexiew/releases/tag/"+latest)
			w.WriteHeader(http.StatusFound)
		case "/files/" + latest + "/CHANGELOG.md":
			_, _ = w.Write([]byte(changelog))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(func() {
		close(end)
		s.Close()
	})
	return s
}

func (s *site) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.asked...)
}

// runs starts a rexiew of this release.
func (s *site) runs(t *testing.T, version, dir, home string, env ...string) *program {
	t.Helper()
	return startWith(t, append(env, releaseEnv+"="+version+" "+s.URL), dir, home)
}

// gone waits until s is no longer on the screen.
func (p *program) gone(s string) {
	p.t.Helper()
	p.until("no "+s, func() bool { return !strings.Contains(p.screen(), s) })
}

// TestProgramRelease finds a new release, reads its notes, and updates to it.
func TestProgramRelease(t *testing.T) {
	t.Parallel()
	const isOut = "rexiew v0.5.0 is out · ? w what's new"
	dir, home := repository(t), t.TempDir()
	hub := newSite(t, "v0.5.0")
	p := hub.runs(t, "0.4.0", dir, home)
	p.wants("greeting.go", isOut)
	p.types("?")
	p.wants("rexiew v0.4.0", "v0.5.0 is out")
	p.gone(isOut)
	p.types("w")
	p.wants("What's new", "v0.5.0  2026-12-20  not installed", "Tell of a new release (#58)", "v0.4.0  2026-12-02  installed")
	p.types("\x1b")
	p.wants("▾ the diff pane", "rexiew v0.4.0")
	p.types("qq")
	p.ends()
	if got := strings.Join(hub.requests(), ", "); got != "HEAD /babarot/rexiew/releases/latest, GET /files/v0.5.0/CHANGELOG.md" {
		t.Errorf("asked were %s", got)
	}

	// The next pane neither asks nor tells it again, though it knows it.
	p = hub.runs(t, "0.4.0", dir, home)
	p.wants("greeting.go")
	p.types("?")
	p.wants("v0.5.0 is out")
	p.types("w")
	p.wants("(#58)")

	// Another one is of the new version, as after an update. The first hears of
	// it when one comes back to it.
	next := hub.runs(t, "0.5.0", dir, home)
	next.wants("updated to v0.5.0 · ? w what's new")
	next.types("q")
	next.ends()
	p.types("\x1b[I")
	p.wants("v0.5.0  2026-12-20  installed · restart to use it", "v0.4.0  2026-12-02  running")
	p.types("q")
	p.wants("rexiew v0.5.0 is installed · restart to use it")
	p.types("q")
	p.ends()
	if got := strings.Join(hub.requests()[2:], ", "); got != "GET /files/v0.5.0/CHANGELOG.md" {
		t.Errorf("asked were then %s", got)
	}
}

// TestProgramReleaseOff has nobody look, by the setting and by the environment.
// The notes are read all the same, as that is asked for.
func TestProgramReleaseOff(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ config, env string }{
		"setting":     {"[release]\ncheck = false\n", "A=b"},
		"environment": {"", "REXIEW_NO_UPDATE_CHECK=1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			at := filepath.Join(home, ".config", "rexiew")
			if err := os.MkdirAll(at, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(at, "config.toml"), []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			hub := newSite(t, "v0.4.0")
			p := hub.runs(t, "0.4.0", repository(t), home, tt.env)
			p.wants("greeting.go")
			p.types("?")
			p.wants("rexiew v0.4.0")
			if got := hub.requests(); len(got) > 0 {
				t.Errorf("asked were %q", got)
			}
			p.types("w")
			p.wants("v0.4.0  2026-12-02  installed", "(#51)")
			p.types("qq")
			p.ends()
			for _, r := range hub.requests() {
				if strings.HasPrefix(r, "HEAD") {
					t.Errorf("it looked: %q", hub.requests())
				}
			}
		})
	}
}

// TestProgramReleaseTurned turns the look for releases on and off in the popup.
func TestProgramReleaseTurned(t *testing.T) {
	t.Parallel()
	last := "," + strings.Repeat("j", 15) + "l" // changes the setting in the last row
	home := t.TempDir()
	at := filepath.Join(home, ".config", "rexiew")
	if err := os.MkdirAll(at, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(at, "config.toml"), []byte("[release]\ncheck = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir, hub := repository(t), newSite(t, "v0.5.0")
	p := hub.runs(t, "0.4.0", dir, home)
	p.wants("greeting.go")
	p.types(last)
	p.wants("● release.check")
	p.until("it looks", func() bool { return len(hub.requests()) == 1 })
	p.types("s")
	p.wants("saved 1 setting")
	p.wants("v0.5.0 is out")
	p.configIs("check = true")
	p.types(last + "s")
	p.wants("saved 1 setting")
	p.configIs("check = false")
	p.types("?")
	p.wants("rexiew v0.4.0")
	p.gone("v0.5.0")
	p.types("qq")
	p.ends()

	// Nor does the next one, which knows of no look before.
	if err := os.RemoveAll(filepath.Join(home, ".local", "state")); err != nil {
		t.Fatal(err)
	}
	p = hub.runs(t, "0.4.0", dir, home)
	p.wants("greeting.go")
	p.types("?")
	p.wants("rexiew v0.4.0")
	p.types("qq")
	p.ends()
	if got := strings.Join(hub.requests(), ", "); got != "HEAD /babarot/rexiew/releases/latest" {
		t.Errorf("asked were %s", got)
	}
}

// TestProgramReleaseSlow has GitHub not answer. Nothing waits for it.
func TestProgramReleaseSlow(t *testing.T) {
	t.Parallel()
	hub := newSite(t, "v0.5.0")
	hub.hangs = true
	p := hub.runs(t, "0.4.0", repository(t), t.TempDir())
	p.wants("greeting.go")
	p.types("?w")
	p.wants("Reading the release notes…")
	p.until("a request for the notes", func() bool { return strings.Contains(strings.Join(hub.requests(), " "), "GET") })
	at := time.Now()
	p.types("qq")
	p.ends()
	// The notes alone would take ten seconds to be given up.
	if d := time.Since(at); d > 8*time.Second {
		t.Errorf("the end took %v", d)
	}
}

// TestProgramOffline has nobody answer at all.
func TestProgramOffline(t *testing.T) {
	t.Parallel()
	hub := newSite(t, "v0.5.0")
	hub.Close()
	p := hub.runs(t, "0.4.0", repository(t), t.TempDir())
	p.wants("greeting.go")
	p.types("?w")
	p.wants("The release notes could not be read.", "https://github.com/babarot/rexiew/releases")
	p.types("qq")
	p.ends()
	if log := p.log(); !strings.Contains(log, "cannot read the release notes") {
		t.Errorf("the log is %s", log)
	}
}

// TestProgramNoRelease is a build of one's own, which asks nobody and leads to
// the page of the releases.
func TestProgramNoRelease(t *testing.T) {
	t.Parallel()
	p := startProgram(t, repository(t), nil)
	p.wants("greeting.go")
	p.types("?")
	p.wants("rexiew v" + version.Version)
	p.types("w")
	p.wants("not built as a release", "https://github.com/babarot/rexiew/releases")
	p.types("qq")
	p.ends()
}
