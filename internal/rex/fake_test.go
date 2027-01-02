package rex

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/text"
)

// fakeRex is a rex that answers from files in its folder:
//
//	view                   session.view
//	<method>.<block>       a method of a block; without the file it is not found
//	events.<n>             a stream, what the nth rex events writes; 0 is
//	                       for each that has none of its own
//	fail.<what>            the shell commands to run instead, what being the
//	                       name of the answer, or paste.<n>, focus or send-key
//	after.<what>           the shell commands to run after paste.<n>, send-key
//	                       or a method of a block
//
// Beside it is a ps that writes the file table, which is empty at first, and
// has the process 7 in the terminal tty7.
//
// It writes one line to calls for each run, and what the nth paste was given
// to paste.<n>. Block IDs are b1, b2 and so on.
const fakeRex = `#!/bin/sh
D='%s'
run() { if [ -e "$D/fail.$1" ]; then echo "$1" >> "$D/calls"; . "$D/fail.$1"; exit; fi; echo "$1" >> "$D/calls"; }
if [ "$1" = events ]; then
	echo "$*" >> "$D/args"
	n=1; while [ -e "$D/started.$n" ]; do n=$((n+1)); done; : > "$D/started.$n"
	[ -e "$D/events.$n" ] || n=0
	[ -e "$D/events.$n" ] || { echo "Error: no server" >&2; exit 4; }
	run events
	follow "$D/events.$n"
fi
echo "$*" >> "$D/args"
after() { [ -e "$D/after.$1" ] && . "$D/after.$1"; return 0; }
if [ "$1" = send-key ]; then run send-key; after send-key; exit; fi
in=$(cat)
b=${in#*'"block_id":"'}; b=${b%%%%'"'*}
case "$3" in
session.view) run view; cat "$D/view" ;;
session.focus_block) run focus; echo "$in" > "$D/focus"; echo '{"revision":2}' ;;
block.event)
	n=1; while [ -e "$D/paste.$n" ]; do n=$((n+1)); done; printf '%%s' "$in" > "$D/paste.$n"
	run "paste.$n"; after "paste.$n"; echo '{}' ;;
block.method)
	m=${in#*'"method":"'}; m=${m%%%%'"'*}
	run "$m.$b"
	[ -e "$D/$m.$b" ] || { echo "Error: stream response \"control-3\" failed: block not found: $b (status=404 code=not_found)" >&2; exit 3; }
	cat "$D/$m.$b"; after "$m.$b" ;;
*) echo "Error: what is $*" >&2; exit 2 ;;
esac
`

const fakePS = `#!/bin/sh
D='%s'
echo "$*" >> "$D/ps.args"
case "$*" in *tty=) echo tty >> "$D/calls"; echo "tty$2"; exit ;; esac
echo ps >> "$D/calls"
[ -e "$D/fail.ps" ] && . "$D/fail.ps"
exec cat "$D/table"
`

// fake is a Client with a fake rex.
type fake struct {
	*Client
	t   *testing.T
	dir string
	log *strings.Builder // read it only after the work is done
}

func newFake(t *testing.T) *fake {
	t.Helper()
	dir := t.TempDir()
	f := &fake{t: t, dir: dir, log: &strings.Builder{}}
	gittest.Program(t, filepath.Join(dir, "rex"), fmt.Sprintf(fakeRex, dir))
	gittest.Program(t, filepath.Join(dir, "ps"), fmt.Sprintf(fakePS, dir))
	c, err := New([]string{"PATH=" + dir + string(filepath.ListSeparator) + gittest.Env(t).Get("PATH"), "REX_BIN_DIR=" + dir, "REX_BLOCK=self"},
		slog.New(slog.NewTextHandler(f.log, nil)),
		func(_ context.Context, dir string) (string, error) {
			dir = fromAbs(dir)
			if root, _, ok := strings.Cut(dir, "/sub"); ok {
				return abs(root), nil
			}
			if strings.HasPrefix(dir, "/none") {
				return "", nil
			}
			if strings.HasPrefix(dir, "/broken") {
				return abs("/broken"), errors.New("git died")
			}
			return abs(dir), nil
		})
	if err != nil {
		t.Fatal(err)
	}
	c.limits.restart, c.limits.spacing = 20*time.Millisecond, 20*time.Millisecond
	c.limits.roots = time.Hour
	c.limits.take, c.limits.begin, c.limits.look = 400*time.Millisecond, 400*time.Millisecond, 5*time.Millisecond
	c.limits.fresh = time.Minute // this computer may be busy
	c.limits.minRetry, c.limits.maxRetry = 20*time.Millisecond, 100*time.Millisecond
	f.Client = c
	f.view(tab("w1", "t", "b1:x"))
	f.write("table", "")
	return f
}

func (f *fake) write(name, content string) {
	f.t.Helper()
	// Renamed into place, as the fake may be reading it.
	tmp := filepath.Join(f.dir, "tmp")
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(f.dir, name)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fake) remove(name string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.dir, name)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fake) read(name string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil && !os.IsNotExist(err) {
		f.t.Fatal(err)
	}
	return string(b)
}

// calls are how often rex was run for what, and all runs but rex events when
// that is empty.
func (f *fake) calls(what string) int {
	n := 0
	for l := range strings.Lines(f.read("calls")) {
		if l = strings.TrimSpace(l); l == what || what == "" && l != "events" {
			n++
		}
	}
	return n
}

// The host of the fake session and another.
const here, away = "h1", "h2"

// tab is a tab of a view with the blocks, each as id:label or id:label:host.
func tab(id, label string, blocks ...string) string {
	out := []string{termBlock("self:shell")}
	if id != "w1" {
		out = nil
	}
	for _, b := range blocks {
		out = append(out, termBlock(b))
	}
	return fmt.Sprintf(`{"window_id":"window:%s","label":%q,"layers":[{"kind":"tiled","blocks":[%s]}]}`, id, label, strings.Join(out, ","))
}

func termBlock(s string) string {
	p := append(strings.Split(s, ":"), here)
	return fmt.Sprintf(`{"block_id":%q,"label":%q,"creator_name":"com.superlogical.terminal","host_id":%q}`, p[0], p[1], p[2])
}

func (f *fake) view(tabs ...string) {
	f.t.Helper()
	f.write("view", `{"session_id":"session:1","windows":[`+strings.Join(tabs, ",")+`]}`)
}

// agent has the program app run in the block id, in the folder dir.
func (f *fake) agent(id, app, state, dir string) {
	f.t.Helper()
	f.write("program_status."+id, `{"records":[`+status(app, state)+`]}`)
	f.write("process."+id, front(app, dir))
	f.write("modes."+id, modes(true))
}

// modes are what a terminal tells of itself, with another mode of the number
// of bracketed paste, and with that itself on or off.
func modes(paste bool) string {
	return fmt.Sprintf(`{"screen":"primary","modes":[{"name":"x","number":2004,"ansi":true,"set":%v},{"name":"bracketed_paste","number":2004,"set":%v}]}`, !paste, paste)
}

// Commands for the fail files: the ways in which something is not there, which
// all have the same exit code.
const (
	noBlock   = `echo "Error: stream response \"control-3\" failed: block not found: block:1 (status=404 code=not_found)" >&2; exit 3`
	noMethod  = `echo "Error: stream response \"control-3\" failed: method not found: \"x\" (status=404 code=method_not_found)" >&2; exit 3`
	noSession = `echo "Error: session target \"self\" not found: no open block has ID \"self\"" >&2; exit 3`
)

func status(app, state string) string {
	return fmt.Sprintf(`{"state":%q,"app":%q,"effective_app":%q,"owner":{"pid":7,"name":%q},"updated_at":"2030-01-02T03:04:05Z"}`, state, app, app, app)
}

func front(app, dir string) string {
	return fmt.Sprintf(`{"foreground":{"pid":7,"name":%q,"cwd":%q},"child":{"pid":2,"name":"login"}}`, app, abs(dir))
}

// events is the stream that the nth rex events reads from, with the line of a
// new connection in it. Closing it ends that rex.
type events struct {
	t *testing.T
	gittest.Stream
}

func (f *fake) events(n int) events {
	f.t.Helper()
	path := filepath.Join(f.dir, fmt.Sprintf("events.%d", n))
	e := events{f.t, gittest.NewStream(f.t, path)}
	e.send(session("client_connected", `{"client_id":"client:1"}`))
	return e
}

func (e events) send(lines ...string) {
	e.t.Helper()
	if _, err := e.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		e.t.Fatal(err)
	}
}

func session(kind, payload string) string {
	return `{"type":"session_event","payload":{"session_id":"session:1","event":{"type":"` + kind + `","payload":` + payload + `}}}`
}

func ofBlock(id, name, payload string) string {
	return session("block_event", fmt.Sprintf(`{"block_id":%q,"creator_name":"com.superlogical.terminal","name":%q,"payload":%s}`, id, name, payload))
}

func statusEvent(id, app, state string) string {
	return ofBlock(id, "program_status_changed", `{"id":"","record":`+status(app, state)+`}`)
}

const viewChanged = `{"revision":3}`

// patience is how long a thing gets that has to come. A computer that runs many
// tests at once can be slow, and it costs nothing when all is well.
const patience = time.Minute

// eventually waits until ok, for what has no other sign.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for until := time.Now().Add(patience); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("still not: %s", what)
		}
	}
}

// abs is a path of the tests, which are all as on Unix, as it is on this system.
func abs(path string) string {
	if runtime.GOOS != "windows" || !strings.HasPrefix(path, "/") {
		return path
	}
	return "C:" + filepath.FromSlash(path)
}

// quoted is s in JSON.
func quoted(s string) string { return fmt.Sprintf("%q", s) }

// fromAbs undoes abs.
func fromAbs(path string) string {
	if runtime.GOOS != "windows" {
		return path
	}
	return filepath.ToSlash(strings.TrimPrefix(path, "C:"))
}

func l(s string) text.Line { return text.Clean(s).Line() }

// show is what the tests compare of an agent: its block, what it is called and
// the tab or else the folder it is in, its state and its folders.
func show(agents []Agent) string {
	var out []string
	for _, a := range agents {
		root := a.Root
		if !a.RootKnown {
			root = "?"
		}
		in := a.Tab.String()
		if in == "" && a.Dir != "" {
			in = filepath.Base(a.Dir)
		}
		out = append(out, strings.Join([]string{a.Block, cmp.Or(a.Label, a.App).String(), in, string(a.State), fromAbs(a.Dir), fromAbs(root)}, " "))
	}
	return strings.Join(out, "\n")
}

// ownerless is agent where Rex does not tell whose status it is, with the
// process name in the foreground.
func (f *fake) ownerless(id, app, name string) {
	f.t.Helper()
	f.agent(id, app, "idle", "/shop")
	f.write("program_status."+id, fmt.Sprintf(`{"records":[{"state":"idle","app":%q}]}`, app))
	f.write("process."+id, front(name, "/shop"))
}
