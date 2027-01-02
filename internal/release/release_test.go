package release

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/xdg"
)

// TestMain runs the test binary as another rexiew when it is asked to: what
// processes do to each other cannot be seen within one.
func TestMain(m *testing.M) {
	if len(os.Args) == 5 && os.Args[1] == "child" {
		child(os.Args[2], os.Args[3], os.Args[4])
		return
	}
	os.Exit(m.Run())
}

// child does one thing as a rexiew v0.5.0, and prints whether it is the one to
// tell of it.
func child(what, dir, site string) {
	c := New(Options{Dir: dir, Running: "0.5.0", Released: true, Site: site, Files: site})
	var tell bool
	var err error
	switch what {
	case "start":
		var u Updated
		u, err = c.Started(context.Background(), []string{"diff.view", "diff.wrap"})
		tell = !u.IsZero() && len(u.Settings) == 1
	case "claim":
		tell, err = c.Claim(context.Background(), v(6))
	case "look":
		_, err = c.Look(context.Background(), true)
	}
	fmt.Print(tell, " ", err)
}

// v is the version 0.n.0.
func v(n int) Version { return Version{0, n, 0} }

// hub stands in for GitHub.
type hub struct {
	*httptest.Server
	asked  atomic.Int32
	mu     sync.Mutex
	answer http.HandlerFunc
	last   *http.Request
}

func newHub(t *testing.T, answer http.HandlerFunc) *hub {
	t.Helper()
	h := &hub{answer: answer}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.asked.Add(1)
		h.mu.Lock()
		h.last = r
		answer := h.answer
		h.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hub) say(answer http.HandlerFunc) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.answer = answer
}

// leads answers with a redirect.
func leads(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusFound)
	}
}

const tagPage = "/babarot/rexiew/releases/tag/"

// pane is a rexiew with a clock of its own.
type pane struct {
	*Client
	at time.Time
}

var noon = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func open(dir string, h *hub, running string, edit ...func(*Options)) *pane {
	p := &pane{at: noon}
	o := Options{Dir: dir, Running: running, Released: true, Now: func() time.Time { return p.at },
		Site: h.URL + "/babarot/rexiew", Files: h.URL + "/files"}
	for _, e := range edit {
		e(&o)
	}
	p.Client = New(o)
	return p
}

func (p *pane) look(t *testing.T) Status {
	t.Helper()
	s, err := p.Look(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func write(t *testing.T, dir, name, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func contents(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseVersion(t *testing.T) {
	for s, want := range map[string]Version{"0.5.0": {0, 5, 0}, "v1.20.3": {1, 20, 3}, "0.0.0": {}} {
		if got, err := ParseVersion(s); err != nil || got != want {
			t.Errorf("%q is %v, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "v", "1.2", "1.2.3.4", "v0.6.0-rc.1", "0.6.0+1", "1.-2.3", "1.+2.3", "1. 2.3", "vv1.2.3",
		"99999999999999999999.0.0", "latest", "1.2.３"} {
		if got, err := ParseVersion(s); err == nil {
			t.Errorf("%q is %v", s, got)
		}
	}
	in := []Version{{0, 9, 9}, {0, 10, 0}, {1, 0, 0}, {1, 0, 1}}
	if !slices.IsSortedFunc(in, Version.Compare) || v(5).Compare(v(5)) != 0 {
		t.Error("the versions are not in their order")
	}
}

func TestLook(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	h := newHub(t, leads(tagPage+"v0.6.0"))
	p := open(dir, h, "0.5.0")
	if s, err := p.Status(true); err != nil || s.Newer != (Version{}) {
		t.Fatalf("before the first look: %+v, %v", s, err)
	}
	if s := p.look(t); s.Newer != v(6) || s.Installed {
		t.Fatalf("got %+v", s)
	}
	// Other panes hear of it without a look, until a day has gone.
	other := open(dir, h, "0.5.0")
	other.at = noon.Add(23 * time.Hour)
	if s := other.look(t); s.Newer != v(6) || h.asked.Load() != 1 {
		t.Fatalf("another pane: %+v after %d looks", s, h.asked.Load())
	}
	h.say(leads(h.URL + tagPage + "v0.7.0")) // GitHub gives the whole address
	other.at = noon.Add(24 * time.Hour)
	if s := other.look(t); s.Newer != v(7) || h.asked.Load() != 2 {
		t.Fatalf("a day later: %+v after %d looks", s, h.asked.Load())
	}
	// A pane that runs it has nothing newer.
	if s := open(dir, h, "0.7.0").look(t); !s.Newer.IsZero() {
		t.Errorf("v0.7.0 is told of %+v", s)
	}
}

// Whoever watches the requests learns that someone has a rexiew, and no more.
func TestWhatIsSent(t *testing.T) {
	h := newHub(t, leads(tagPage+"v0.6.0"))
	p := open(t.TempDir(), h, "0.5.0")
	check := func(method, path string, headers ...string) {
		t.Helper()
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.last.Method != method || h.last.URL.String() != path || h.last.ContentLength > 0 {
			t.Errorf("asked %s %s", h.last.Method, h.last.URL)
		}
		for name, value := range h.last.Header {
			if !slices.Contains(headers, name) {
				t.Errorf("sent %s: %s", name, value)
			}
		}
		if ua := h.last.Header.Get("User-Agent"); ua != "rexiew" {
			t.Errorf("the program is %q", ua)
		}
	}
	p.look(t)
	check("HEAD", "/babarot/rexiew/releases/latest", "User-Agent", "Connection")
	h.say(notes(changelog))
	if _, err := p.Notes(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("GET", "/files/v0.6.0/CHANGELOG.md", "User-Agent", "Connection", "Accept-Encoding")
}

func TestNeverLooks(t *testing.T) {
	for name, tt := range map[string]struct {
		running string
		check   bool
		edit    func(*Options)
	}{
		"turned off":             {"0.5.0", false, func(*Options) {}},
		"by the environment":     {"0.5.0", true, func(o *Options) { o.Env = xdg.Env{"REXIEW_NO_UPDATE_CHECK=0"} }},
		"not a release build":    {"0.5.0", true, func(o *Options) { o.Released = false }},
		"no version":             {"(devel)", true, func(*Options) {}},
		"a pre-release runs":     {"0.5.0-rc.1", true, func(*Options) {}},
		"before the first one":   {"0.0.0", true, func(*Options) {}},
		"nothing in the setting": {"", true, func(*Options) {}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			h := newHub(t, leads(tagPage+"v0.6.0"))
			write(t, dir, recordFile, `{"checked_at":"2026-12-01T00:00:00Z","latest":"0.6.0"}`)
			p := open(dir, h, tt.running, tt.edit)
			s, err := p.Look(t.Context(), tt.check)
			if err != nil || !s.Newer.IsZero() || h.asked.Load() != 0 {
				t.Errorf("%+v, %v after %d looks", s, err, h.asked.Load())
			}
		})
	}
	// Set to nothing, the variable stops nothing.
	h := newHub(t, leads(tagPage+"v0.6.0"))
	if s := open(t.TempDir(), h, "0.5.0", func(o *Options) { o.Env = xdg.Env{"REXIEW_NO_UPDATE_CHECK="} }).look(t); s.Newer != v(6) {
		t.Errorf("got %+v", s)
	}
}

func TestLookFails(t *testing.T) {
	elsewhere := newHub(t, func(http.ResponseWriter, *http.Request) {})
	for name, answer := range map[string]http.HandlerFunc{
		"no redirect":           func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
		"an error":              func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"nowhere":               func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusFound) },
		"another host":          leads(elsewhere.URL + tagPage + "v0.9.0"),
		"another host, alike":   leads("//127.0.0.1.example.com" + tagPage + "v0.9.0"),
		"another scheme":        leads("ftp://127.0.0.1" + tagPage + "v0.9.0"),
		"another repository":    leads("/babarot/other/releases/tag/v0.9.0"),
		"no release yet":        leads("/babarot/rexiew/releases"),
		"a pre-release":         leads(tagPage + "v0.9.0-rc.1"),
		"another kind of tag":   leads(tagPage + "nightly"),
		"below a tag":           leads(tagPage + "v0.9.0/v0.9.0"),
		"no address":            leads("http://[::1"),
		"too large":             func(w http.ResponseWriter, r *http.Request) { leads(tagPage+strings.Repeat("9", 2*maxHeader))(w, r) },
		"slow":                  func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"the connection breaks": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, recordFile, `{"checked_at":"2026-12-01T00:00:00Z","latest":"0.6.0","told":"0.6.0"}`)
			h := newHub(t, answer)
			p := open(dir, h, "0.5.0")
			if name == "slow" {
				p.lookTime = time.Second // less can be over before the request is there
			}
			s, err := p.Look(t.Context(), true)
			if err == nil || s.Newer != v(6) {
				t.Errorf("%+v, %v; want an error and what was known", s, err)
			}
			// The next try is a day away.
			p.at = noon.Add(time.Hour)
			if s := p.look(t); s.Newer != v(6) || h.asked.Load() != 1 {
				t.Errorf("an hour later: %+v after %d looks", s, h.asked.Load())
			}
			if won, err := p.Claim(t.Context(), v(6)); won || err != nil {
				t.Errorf("told of it again: %v, %v", won, err)
			}
		})
	}
	if n := elsewhere.asked.Load(); n != 0 {
		t.Errorf("the other host was asked %d times", n)
	}
}

func TestClockSetBack(t *testing.T) {
	dir := t.TempDir()
	h := newHub(t, leads(tagPage+"v0.6.0"))
	p := open(dir, h, "0.5.0")
	p.look(t)
	p.at = noon.Add(-5 * time.Second) // corrected
	p.look(t)
	if n := h.asked.Load(); n != 1 {
		t.Errorf("%d looks after some seconds back", n)
	}
	p.at = noon.AddDate(-1, 0, 0)
	p.look(t)
	p.at = p.at.Add(time.Hour)
	p.look(t)
	if n := h.asked.Load(); n != 2 {
		t.Errorf("%d looks after a year back, want 2", n)
	}
}

func TestBrokenFiles(t *testing.T) {
	for name, s := range map[string]string{
		"empty": "", "not JSON": "<html>", "null": "null", "a list": "[1]", "half": `{"checked_at":"2026-`,
		"other types": `{"checked_at":5,"latest":{}}`, "no versions": `{"checked_at":"2026-12-01T00:00:00Z","latest":"new","told":"0.6.0-rc.1"}`,
		"huge": strings.Repeat(" ", maxFile+1),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range []string{recordFile, lastFile, knownFile} {
				write(t, dir, f, s)
			}
			h := newHub(t, leads(tagPage+"v0.6.0"))
			p := open(dir, h, "0.5.0")
			if st, _ := p.Status(true); !st.Newer.IsZero() {
				t.Errorf("it knows of %+v", st)
			}
			if u, _ := p.Started(t.Context(), []string{"diff.view"}); !u.IsZero() {
				t.Errorf("told of the update %+v", u)
			}
			if st := p.look(t); st.Newer != v(6) || h.asked.Load() != 1 {
				t.Errorf("%+v after %d looks", st, h.asked.Load())
			}
			if won, err := p.Claim(t.Context(), v(6)); !won || err != nil {
				t.Errorf("not told of it: %v, %v", won, err)
			}
			if got := contents(t, dir, lastFile); got != "0.5.0\n" {
				t.Errorf("last_version is %q", got)
			}
		})
	}
}

// When nothing can be written every pane would look and tell each time, so
// none does.
func TestReadOnly(t *testing.T) {
	gittest.NeedsModes(t)
	dir := t.TempDir()
	h := newHub(t, leads(tagPage+"v0.7.0"))
	write(t, dir, recordFile, `{"checked_at":"2026-12-01T00:00:00Z","latest":"0.6.0"}`)
	write(t, dir, lastFile, "0.4.0\n")
	write(t, dir, knownFile, "diff.view\n")
	for _, withLock := range []bool{false, true} {
		if withLock { // an earlier run left it, so that only writing fails
			write(t, dir, lockFile, "")
		}
		if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // it is a folder
			t.Fatal(err)
		}
		p := open(dir, h, "0.5.0")
		s, err := p.Look(t.Context(), true)
		if err == nil || s.Newer != v(6) || h.asked.Load() != 0 {
			t.Errorf("%+v, %v after %d looks", s, err, h.asked.Load())
		}
		if won, err := p.Claim(t.Context(), v(6)); won || err == nil {
			t.Errorf("claimed: %v, %v", won, err)
		}
		if u, err := p.Started(t.Context(), []string{"diff.view", "diff.wrap"}); !u.IsZero() || err == nil {
			t.Errorf("told of the update: %+v, %v", u, err)
		}
		if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // it is a folder
			t.Fatal(err)
		}
	}

	// Files that cannot be written, in a folder that can, are replaced.
	for _, f := range []string{recordFile, lastFile, knownFile} {
		if err := os.Chmod(filepath.Join(dir, f), 0o400); err != nil {
			t.Fatal(err)
		}
	}
	p := open(dir, h, "0.5.0")
	if u, err := p.Started(t.Context(), []string{"diff.view", "diff.wrap"}); err != nil || u.From != v(4) || !slices.Equal(u.Settings, []string{"diff.wrap"}) {
		t.Errorf("got %+v, %v", u, err)
	}
	if s := p.look(t); s.Newer != v(7) {
		t.Errorf("got %+v", s)
	}
}

func TestClaim(t *testing.T) {
	dir := t.TempDir()
	h := newHub(t, leads(tagPage+"v0.6.0"))
	a, b := open(dir, h, "0.5.0"), open(dir, h, "0.5.0")
	a.look(t)
	for _, tt := range []struct {
		p    *pane
		v    Version
		want bool
	}{{a, v(6), true}, {a, v(6), false}, {b, v(6), false}, {b, v(7), true}, {a, v(7), false}, {a, v(6), false}, {a, Version{}, false}} {
		if got, err := tt.p.Claim(t.Context(), tt.v); err != nil || got != tt.want {
			t.Errorf("%v: %v, %v", tt.v, got, err)
		}
	}
	if s, err := b.Status(true); err != nil || s.Newer != v(6) || h.asked.Load() != 1 {
		t.Errorf("what was found is lost: %+v, %v", s, err)
	}
	if won, err := open(dir, h, "0.5.0", func(o *Options) { o.Released = false }).Claim(t.Context(), v(9)); won || err != nil {
		t.Errorf("a build of someone's own claims: %v, %v", won, err)
	}
}

func TestStarted(t *testing.T) {
	names := []string{"diff.view", "diff.wrap"}
	for _, tt := range []struct {
		name, last, known string
		from              Version
		settings          []string
		keeps             string
	}{
		{name: "the first run", keeps: "diff.view\ndiff.wrap\n"},
		{name: "the same version", last: "0.5.0\n", known: "diff.view\ndiff.wrap\n", keeps: "diff.view\ndiff.wrap\n"},
		{name: "an update", last: "0.4.0\n", known: "diff.view\ndiff.wrap\n", from: v(4), keeps: "diff.view\ndiff.wrap\n"},
		{name: "with a new setting", last: "v0.4.0", known: "diff.view\nold.gone\n", from: v(4), settings: []string{"diff.wrap"}, keeps: "diff.view\nold.gone\ndiff.wrap\n"},
		{name: "with no settings known", last: "0.4.0\n", from: v(4), keeps: "diff.view\ndiff.wrap\n"},
		{name: "a step back", last: "0.6.0\n", known: "diff.view\n", keeps: "diff.view\ndiff.wrap\n"},
		{name: "the version is not known", known: "diff.view\n", keeps: "diff.view\ndiff.wrap\n"},
		{name: "lines that are no names", last: "0.4.0\n", known: "diff.view\r\n\x00\x1b[2J\n\n", from: v(4), settings: []string{"diff.wrap"}, keeps: "diff.view\ndiff.wrap\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, s := range map[string]string{lastFile: tt.last, knownFile: tt.known} {
				if s != "" {
					write(t, dir, name, s)
				}
			}
			h := newHub(t, leads(tagPage+"v0.6.0"))
			p := open(dir, h, "0.5.0", func(o *Options) { o.Env = xdg.Env{noCheck + "=1"} })
			u, err := p.Started(t.Context(), names)
			if err != nil || u.From != tt.from || u.IsZero() != tt.from.IsZero() || !slices.Equal(u.Settings, tt.settings) {
				t.Errorf("got %+v, %v", u, err)
			}
			if !u.IsZero() && u.To != v(5) {
				t.Errorf("to %v", u.To)
			}
			if last, known := contents(t, dir, lastFile), contents(t, dir, knownFile); strings.TrimSpace(last) != "0.5.0" || known != tt.keeps {
				t.Errorf("kept %q and %q", last, known)
			}
			if u, err := p.Started(t.Context(), names); err != nil || !u.IsZero() {
				t.Errorf("told twice: %+v, %v", u, err)
			}
			if h.asked.Load() != 0 {
				t.Error("it went to the network")
			}
		})
	}

	// A build of someone's own leaves no trace: it may have settings that no
	// release has, and is not what the other panes would get.
	dir := t.TempDir()
	h := newHub(t, leads(tagPage+"v0.6.0"))
	if u, err := open(dir, h, "0.5.0", func(o *Options) { o.Released = false }).Started(t.Context(), names); err != nil || !u.IsZero() {
		t.Errorf("got %+v, %v", u, err)
	}
	if e, err := os.ReadDir(dir); err != nil || len(e) != 0 {
		t.Errorf("it left %v, %v", e, err)
	}
}

// A pane that stays open while another one starts with a newer version.
func TestInstalledSince(t *testing.T) {
	dir := t.TempDir()
	h := newHub(t, leads(tagPage+"v0.8.0"))
	old := open(dir, h, "0.5.0")
	if _, err := old.Started(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	old.look(t)
	now := open(dir, h, "0.7.0")
	if u, err := now.Started(t.Context(), nil); err != nil || u.From != v(5) {
		t.Fatalf("%+v, %v", u, err)
	}
	for _, check := range []bool{true, false} {
		s, err := old.Status(check)
		if err != nil || s.Newer != v(7) || !s.Installed {
			t.Errorf("with %v: %+v, %v", check, s, err)
		}
		for n, want := range map[int]Mark{4: Older, 5: Running, 6: Installed, 7: Installed, 8: NotInstalled} {
			if got := s.Mark(v(n)); got != want {
				t.Errorf("v0.%d.0 is marked %d, want %d", n, got, want)
			}
		}
	}
	s, err := now.Status(true)
	if err != nil || s.Newer != v(8) || s.Installed {
		t.Errorf("the new one: %+v, %v", s, err)
	}
	for n, want := range map[int]Mark{6: Older, 7: Current, 8: NotInstalled} {
		if got := s.Mark(v(n)); got != want {
			t.Errorf("v0.%d.0 is marked %d, want %d", n, got, want)
		}
	}
	own, err := open(dir, h, "0.5.0", func(o *Options) { o.Released = false }).Status(true)
	if err != nil || !own.Newer.IsZero() || own.Mark(v(5)) != Older || own.Mark(v(8)) != Older {
		t.Errorf("a build of someone's own: %+v, %v", own, err)
	}
	// After a step back there is nothing newer on this computer.
	if _, err := old.Started(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if s, err := old.Status(false); err != nil || !s.Newer.IsZero() {
		t.Errorf("after a step back: %+v, %v", s, err)
	}
}

func TestManyAtOnce(t *testing.T) {
	const panes = 6
	for _, what := range []string{"start", "claim", "look"} {
		t.Run(what, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, lastFile, "0.4.0\n")
			write(t, dir, knownFile, "diff.view\n")
			h := newHub(t, leads(tagPage+"v0.6.0"))
			out := make([]string, panes)
			var wg sync.WaitGroup
			for i := range panes {
				wg.Go(func() {
					c := exec.CommandContext(t.Context(), os.Args[0], "child", what, dir, h.URL+"/babarot/rexiew")
					// Go names the file of the coverage after the time, so two that
					// begin at once can take the same one and write of it.
					c.Env = append(os.Environ(), "GOCOVERDIR="+t.TempDir())
					b, err := c.CombinedOutput()
					if err != nil {
						b = append(b, err.Error()...)
					}
					out[i] = string(b)
				})
			}
			wg.Wait()
			slices.Sort(out)
			want := slices.Repeat([]string{"false <nil>"}, panes)
			if what != "look" {
				want[panes-1] = "true <nil>"
			}
			if !slices.Equal(out, want) {
				t.Errorf("got %q", out)
			}
			if n := h.asked.Load(); what == "look" && n != 1 {
				t.Errorf("%d looks", n)
			}
		})
	}
}

func TestHint(t *testing.T) {
	for exe, want := range map[string]string{
		"/nix/store/abc-rexiew-0.5.0/bin/rexiew":                    "update with Nix",
		"/usr/local/bin/rexiew":                                     "github.com/babarot/rexiew/releases",
		"/opt/homebrew/Cellar/rexiew/0.5.0/bin/rexiew":              "brew upgrade rexiew",
		"/home/linuxbrew/.linuxbrew/Cellar/rexiew/0.5.0/bin/rexiew": "brew upgrade rexiew",
		"/opt/homebrew/Cellar/other/1.0.0/bin/rexiew":               "github.com/babarot/rexiew/releases",
		"/home/me/nix/store/rexiew":                                 "github.com/babarot/rexiew/releases",
	} {
		if got := hint(exe).String(); got != want {
			t.Errorf("%s: %q", exe, got)
		}
	}
	// A program that is gone is told of by the path it had.
	if got := UpdateHint("/nix/store/gone-rexiew/bin/rexiew").String(); got != "update with Nix" {
		t.Errorf("gone: %q", got)
	}
	link := filepath.Join(t.TempDir(), "rexiew")
	if err := os.Symlink(os.Args[0], link); err != nil {
		t.Fatal(err)
	}
	if got := UpdateHint(link).String(); got != "github.com/babarot/rexiew/releases" {
		t.Errorf("a link: %q", got)
	}
}
