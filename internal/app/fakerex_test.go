package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
)

// fakeRex is a rex that answers from files in its folder: view is the session,
// <method>.<block> what a method of a block gives, and events.<n> a named pipe
// with what the nth rex events writes. It puts what a split was given in split, and runs its
// command with the environment of another shell, as a pane has it. It puts what the nth paste was given in
// paste.<n>, and then runs the shell commands of after.<n>, if any. A key that
// was sent goes to keys, and then the commands of after.key run.
const fakeRex = `#!/bin/sh
D='%s'
if [ "$1" = events ]; then
	n=1; while [ -e "$D/started.$n" ]; do n=$((n+1)); done; echo yes > "$D/started.$n"
	[ -p "$D/events.$n" ] || { echo "Error: no server" >&2; exit 4; }
	exec cat "$D/events.$n"
fi
if [ "$1" = split ]; then
	for a; do printf '%%s\n' "$a"; done > "$D/split"
	[ -e "$D/nosplit" ] && { echo "Error: no room" >&2; exit 5; }
	while [ "$1" != -- ]; do shift; done; shift
	env -i PATH=.:/usr/bin:/bin "$@" < /dev/null; exit 0
fi
if [ "$1" = send-key ]; then echo "$2 $3" >> "$D/keys"; . "$D/after.key"; exit; fi
in=$(cat)
b=${in#*'"block_id":"'}; b=${b%%%%'"'*}
case "$3" in
session.view) cat "$D/view" ;;
session.focus_block) echo "$b" >> "$D/focus"; echo '{"revision":2}' ;;
block.event)
	n=1; until mkdir "$D/pasting.$n" 2>/dev/null; do n=$((n+1)); done
	printf '%%s' "$in" > "$D/paste.$n"
	[ -e "$D/after.$n" ] && . "$D/after.$n"
	echo '{}' ;;
block.method)
	m=${in#*'"method":"'}; m=${m%%%%'"'*}
	[ -e "$D/$m.$b" ] || { echo "Error: stream response \"control-3\" failed: block not found: $b (status=404 code=not_found)" >&2; exit 3; }
	cat "$D/$m.$b" ;;
*) echo "Error: what is $*" >&2; exit 2 ;;
esac
`

// session is a Rex session with a fake rex.
type session struct {
	t      *testing.T
	dir    string
	events []*os.File // nil for one that is closed
	blocks []string
	views  int // how often the names of the tabs became others
}

// newSession has room for as many rexiew.
func newSession(t *testing.T, rexiews int) *session {
	t.Helper()
	s := &session{t: t, dir: t.TempDir()}
	gittest.Program(t, filepath.Join(s.dir, "rex"), fmt.Sprintf(fakeRex, s.dir))
	// The only programs of PATH are this rex, git and what the system has.
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(git, filepath.Join(s.dir, "git")); err != nil {
		t.Fatal(err)
	}
	s.view()
	for n := range rexiews {
		path := filepath.Join(s.dir, fmt.Sprintf("events.%d", n+1))
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		s.events = append(s.events, f)
		s.tellOne(n, "client_connected", `{"client_id":"client:1"}`)
	}
	return s
}

func (s *session) env() []string {
	return []string{"PATH=" + s.dir + ":/usr/bin:/bin", "REX_BIN_DIR=" + s.dir, "REX_BLOCK=self"}
}

func (s *session) start(dir, home string, args ...string) *program {
	s.t.Helper()
	return startWith(s.t, s.env(), dir, home, args...)
}

func (s *session) write(name, content string) {
	s.t.Helper()
	// Renamed into place, as the fake may be reading it.
	tmp := filepath.Join(s.dir, "tmp")
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, name)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *session) read(name string) string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.t.Fatal(err)
	}
	return string(b)
}

// tell writes an event to every rexiew that is connected. One that connects
// later asks how it is by then, and is not told of what was before: it would take
// a turn that is long over for one that begins.
func (s *session) tell(kind, payload string) {
	s.t.Helper()
	for n, f := range s.events {
		if f != nil && s.read(fmt.Sprintf("started.%d", n+1)) != "" {
			s.tellOne(n, kind, payload)
		}
	}
}

func (s *session) tellOne(n int, kind, payload string) {
	s.t.Helper()
	if _, err := s.events[n].WriteString(`{"type":"session_event","payload":{"session_id":"session:1","event":{"type":"` + kind + `","payload":` + payload + "}}}\n"); err != nil {
		s.t.Fatal(err)
	}
}

// loses has the connection of the nth rexiew end.
func (s *session) loses(n int) {
	s.t.Helper()
	if err := s.events[n-1].Close(); err != nil {
		s.t.Fatal(err)
	}
	s.events[n-1] = nil
}

// caughtUp waits until p knows all that the session told so far. The events come
// in order, so it does once it shows a tab by a name that is told of last.
func (s *session) caughtUp(p *program) {
	s.t.Helper()
	s.views++
	s.view()
	s.tell("session_view_changed", `{"revision":4}`)
	p.wants(fmt.Sprintf("send → claude · %s", s.tab("b1")))
}

// tab is the name of the tab a block is in.
func (s *session) tab(block string) string {
	if s.views == 0 {
		return "tab " + block
	}
	return fmt.Sprintf("tab %s (%d)", block, s.views)
}

func (s *session) view() {
	s.t.Helper()
	out := []string{}
	for _, b := range append([]string{"self"}, s.blocks...) {
		out = append(out, fmt.Sprintf(`{"window_id":"window:%s","label":%q,"layers":[{"kind":"tiled","blocks":[{"block_id":%q,"label":"shell","creator_name":"com.superlogical.terminal","host_id":"h1"}]}]}`, b, s.tab(b), b))
	}
	s.write("view", `{"session_id":"session:1","windows":[`+strings.Join(out, ",")+`]}`)
}

// agent has an agent start, in a pane of its own. An empty folder is one that
// is not told.
func (s *session) agent(block, folder string) {
	s.t.Helper()
	status := `{"state":"idle","app":"claude","effective_app":"claude","owner":{"pid":7,"name":"claude"},"updated_at":"2030-01-02T03:04:05Z"}`
	s.write("program_status."+block, `{"records":[`+status+`]}`)
	cwd := ""
	if folder != "" {
		cwd = fmt.Sprintf(`,"cwd":%q`, folder)
	}
	s.write("process."+block, `{"foreground":{"pid":7,"name":"claude"`+cwd+`},"child":{"pid":2,"name":"login"}}`)
	s.write("modes."+block, `{"screen":"primary","modes":[{"name":"bracketed_paste","number":2004,"set":true}]}`)
	s.blocks = append(s.blocks, block)
	s.view()
	s.tell("session_view_changed", `{"revision":3}`)
	s.tell("block_event", fmt.Sprintf(`{"block_id":%q,"creator_name":"com.superlogical.terminal","name":"program_status_changed","payload":{"id":"","record":%s}}`, block, status))
}

func (s *session) pastes() int {
	s.t.Helper()
	got, err := filepath.Glob(filepath.Join(s.dir, "paste.*"))
	if err != nil {
		s.t.Fatal(err)
	}
	return len(got)
}

// wantPasted fails unless there was one paste, into this block and with text.
func (s *session) wantPasted(block, text string) {
	s.t.Helper()
	got := s.read("paste.1")
	if n := s.pastes(); n != 1 || !strings.Contains(got, `"block_id":"`+block+`"`) || strings.Count(got, text) != 1 {
		s.t.Errorf("%d pastes, the first is\n%s", n, got)
	}
}

// waitsFor waits for a file of the fake.
func (s *session) waitsFor(name string) {
	s.t.Helper()
	for until := time.Now().Add(patience); s.read(name) == ""; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			s.t.Fatalf("there is no %s", name)
		}
	}
}

// comments writes one on the first line.
func (p *program) comments(says string) {
	p.t.Helper()
	p.wants("good morning")
	p.types("c")
	p.wants("enter save")
	p.types(says + "\r")
	p.wants("● 1 unsent comment")
}

// noneUnsent waits until the last row tells of no comment. A message stands in
// place of that row, also while a send still runs, so the row has to be there.
func (p *program) noneUnsent() {
	p.t.Helper()
	p.until("no unsent comment", func() bool {
		s := p.screen()
		return strings.Contains(s, "q quit") && !strings.Contains(s, "unsent comment")
	})
}

// TestSend writes a comment, sends it, and has nothing left.
func TestSend(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	s := newSession(t, 1)
	s.agent("b1", dir)
	p := s.start(dir, home, "--debug")
	p.wants("send → claude · tab b1")
	p.comments("which morning")
	p.types("s")
	p.wants("sent 1 comment to claude")
	p.noneUnsent()
	s.wantPasted("b1", "which morning")
	s.waitsFor("focus")
	if got := s.read("focus"); got != "b1\n" {
		t.Errorf("the focus went to %q", got)
	}
	if found := commentFiles(t, home); len(found) != 0 {
		t.Errorf("there are still %q", found)
	}
	if found := sentFiles(t, home); len(found) != 1 {
		t.Errorf("what was sent is in %q", found)
	}
	p.types("C")
	p.wants("Comments (0) · sent 1")
	p.types("y")
	p.wants("copied the review sent at")
	p.wantsWritten("\x1b]52;c;") // to the clipboard
	p.types("qq")
	p.ends()
	if l := p.log(); strings.Contains(l, "which") || strings.Contains(l, "morning") {
		t.Errorf("the text is in the log:\n%s", l)
	}
}

// TestReplyAsPasted has the agent reply with the command as it is in the review,
// run by a shell, and the open rexiew show what it said.
func TestReplyAsPasted(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	s := newSession(t, 1)
	s.agent("b1", dir)
	p := s.start(dir, home, "--debug")
	p.comments("which morning")
	p.types("s")
	p.wants("sent 1 comment to claude")
	p.noneUnsent()

	var paste struct {
		Event struct{ Payload struct{ Text string } }
	}
	if err := json.Unmarshal([]byte(s.read("paste.1")), &paste); err != nil {
		t.Fatal(err)
	}
	review := paste.Event.Payload.Text
	_, command, _ := strings.Cut(review, "\n\nrexiew reply ")
	command, _, _ = strings.Cut(command, "\n\n")
	id := regexp.MustCompile(`(?m)^Reply ID: (.+)$`).FindStringSubmatch(review)
	if id == nil {
		t.Fatalf("there is no ID in\n%s", review)
	}
	const says = "`word` is \"$HOME\", it's $(date) \\n of the 朝"
	command = strings.NewReplacer("<reply ID>", id[1], "your reply", says).Replace("rexiew reply " + command)
	if err := os.Symlink(binary, filepath.Join(s.dir, "rexiew")); err != nil {
		t.Fatal(err)
	}
	sh := exec.Command("/bin/sh", "-c", command)
	sh.Dir = dir
	sh.Env = append(slices.Clone(p.cmd.Env), "REX_BLOCK=b1")
	if out, err := sh.CombinedOutput(); err != nil || !strings.Contains(string(out), "saved the reply to "+id[1]) {
		t.Fatalf("%s\ngave %v: %s", command, err, out)
	}
	p.wants("replied  which morning")
	p.types("Cjjl")
	p.wants(says)
	p.types("qq")
	p.ends()
	if l := p.log(); strings.Contains(l, "word") || strings.Contains(l, "朝") {
		t.Errorf("the reply is in the log:\n%s", l)
	}
}

// TestSubmit has the agent begin with what it was sent.
func TestSubmit(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	gittest.Write(t, home, ".config/rexiew/config.toml", "agent.submit_after_send = true\n")
	s := newSession(t, 1)
	s.agent("b1", dir)
	status := func(state string) string {
		return `{"records":[{"state":"` + state + `","app":"claude-code","effective_app":"claude-code","owner":{"pid":7,"name":"claude"},"updated_at":"2030-01-02T03:04:05Z"}]}`
	}
	s.write("program_status.b1", status("idle"))
	s.write("working", status("working"))
	s.write("modes.b1", `{"screen":"alternate","modes":[{"name":"bracketed_paste","number":2004,"set":true}]}`)
	screen := func(in, column string) string {
		rule := `\u001b[90m` + strings.Repeat("─", 40) + `\u001b[0m`
		return `{"content":"` + rule + `\r\n❯ ` + in + `\r\n` + rule + `\r\n\u001b[2;` + column + `H"}`
	}
	s.write("format.b1", screen("", "3"))
	// The input shows how many lines the paste has.
	s.write("full", screen("[Pasted text #1 +LINES lines]", "COLUMN"))
	s.write("after.1", `n=$(grep -o '\\n' "$D/paste.1" | wc -l | tr -d ' ')
sed -e "s/LINES/$n/" -e "s/COLUMN/$((27 + ${#n}))/" "$D/full" > "$D/full.1"
mv "$D/full.1" "$D/format.b1"
`)
	s.write("after.key", `cp "$D/working" "$D/program_status.b1"`)
	p := s.start(dir, home)
	p.wants("send + enter → claude")
	p.comments("begin at once")
	p.types("s")
	p.wants("sent 1 comment · claude-code is working")
	p.noneUnsent()
	s.wantPasted("b1", "begin at once")
	if got := s.read("keys"); got != "--block=b1 enter\n" {
		t.Errorf("the keys are %q", got)
	}
	p.types("q")
	p.ends()
}

// TestSendBeside sends to the agent of --agent, of two that work here.
func TestSendBeside(t *testing.T) {
	t.Parallel()
	dir := repository(t)
	s := newSession(t, 1)
	s.agent("b1", dir)
	s.agent("b2", dir)
	p := s.start(dir, t.TempDir(), "--agent", "b2")
	p.wants("send → claude · tab b2")
	p.comments("which morning")
	p.types("s")
	p.wants("sent 1 comment")
	s.wantPasted("b2", "which morning")
	p.types("q")
	p.ends()
}

// TestTwoSend has two rexiew send at the same moment. The agent gets the
// comment once.
func TestTwoSend(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	s := newSession(t, 2)
	s.agent("b1", dir)
	s.write("after.1", "sleep 1")
	a := s.start(dir, home)
	a.wants("send → claude")
	b := s.start(dir, home)
	b.wants("send → claude")
	a.comments("just once")
	b.wants("● 1 unsent comment")
	a.types("s")
	b.types("s")
	a.noneUnsent()
	b.noneUnsent()
	s.wantPasted("b1", "just once")
	a.types("s")
	b.types("s")
	a.wants("no comments yet")
	b.wants("no comments yet")
	a.types("q")
	b.types("q")
	a.ends()
	b.ends()
	s.wantPasted("b1", "just once")
}

// TestAgentLater has an agent start after rexiew did.
func TestAgentLater(t *testing.T) {
	t.Parallel()
	dir := repository(t)
	s := newSession(t, 1)
	p := s.start(dir, t.TempDir())
	p.wants("send → no agent")
	s.agent("b1", dir)
	p.wants("send → claude · tab b1")
	p.types("q")
	p.ends()
}

// TestNotOfThisWorktree never sends by itself to an agent of another worktree,
// also when that is a folder in here, or to one whose folder is not known.
func TestNotOfThisWorktree(t *testing.T) {
	t.Parallel()
	for name, folder := range map[string]func(dir string) string{
		"another worktree": func(dir string) string {
			inside := filepath.Join(dir, "trees", "other")
			gittest.Write(t, dir, ".gitignore", "trees/\n")
			gittest.Write(t, inside, "x", "x\n")
			gittest.Init(t, inside)
			return inside
		},
		"unknown": func(string) string { return "" },
	} {
		for _, beside := range []string{"", "b1"} {
			t.Run(name+beside, func(t *testing.T) {
				t.Parallel()
				dir := repository(t)
				s := newSession(t, 1)
				s.agent("b1", folder(dir))
				p := s.start(dir, t.TempDir(), "--agent", beside)
				p.wants("send → pick one of 1", "greeting.go")
				p.types("c")
				p.wants("enter save")
				p.types("not for you\r")
				p.wants("● 1 unsent")
				p.types("s")
				p.wants("send 1 comment to which agent?", "1  claude")
				p.types("qq")
				p.ends()
				if n := s.pastes(); n != 0 {
					t.Errorf("%d pastes", n)
				}
			})
		}
	}
}

// TestKilledAfterPaste has the comments be there again when rexiew was killed
// before it could take them out.
func TestKilledAfterPaste(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	s := newSession(t, 2)
	s.agent("b1", dir)
	s.write("after.1", "kill -9 $PPID; exit 1")
	p := s.start(dir, home)
	p.wants("send → claude")
	p.comments("still here")
	p.types("s")
	if err := p.wait(); err == nil {
		t.Fatal("it was not killed")
	}
	s.wantPasted("b1", "still here")
	p = s.start(dir, home)
	p.wants("1 unsent comment is back", "still here")
	p.types("q")
	p.ends()
}

// TestEndDuringPaste ends rexiew from outside while the agent gets the text.
func TestEndDuringPaste(t *testing.T) {
	t.Parallel()
	dir, home := repository(t), t.TempDir()
	s := newSession(t, 1)
	s.agent("b1", dir)
	s.write("after.1", "sleep 1; : > '"+s.dir+"/whole.1'; echo x > '"+s.dir+"/whole.1'")
	p := s.start(dir, home)
	p.wants("send → claude")
	p.comments("on its way")
	p.types("s")
	s.waitsFor("paste.1")
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	p.ends()
	s.wantPasted("b1", "on its way")
	if s.read("whole.1") == "" {
		t.Error("the paste was cut off")
	}
	if found := commentFiles(t, home); len(found) != 0 {
		t.Errorf("there are still %q", found)
	}
	if found := sentFiles(t, home); len(found) != 1 {
		t.Errorf("what was sent is in %q", found)
	}
}

// TestSignalDuringPaste sends what a terminal sends to all of its programs
// while the agent gets the text: that must not cut it off. rexiew tells what it
// waits for.
func TestSignalDuringPaste(t *testing.T) {
	t.Parallel()
	hangup := func(p *program) {
		if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGHUP); err != nil { // the group of this rexiew
			p.t.Fatal(err)
		}
	}
	interrupt := func(quit string) func(p *program) {
		return func(p *program) {
			p.types(quit)
			p.wants("rexiew: claude is still getting the review; ending after that, in 15 seconds at most")
			p.types("\x03") // the terminal is given back, and makes a signal of it
		}
	}
	for name, end := range map[string]func(*program){
		"hangup": hangup, "ctrl+c twice": interrupt("\x03"), "q twice and ctrl+c": interrupt("qq"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, home := repository(t), t.TempDir()
			s := newSession(t, 1)
			s.agent("b1", dir)
			// It goes on once the signals were sent, however long that takes.
			s.write("after.1", `n=0; while [ ! -e "$D/go" ] && [ $n -lt 1200 ]; do sleep 0.05; n=$((n+1)); done; sleep 1; echo x > "$D/whole.1"`)
			p := s.start(dir, home)
			p.wants("send → claude")
			p.comments("on its way")
			p.types("s")
			s.waitsFor("paste.1")
			end(p)
			s.write("go", "x")
			p.ends()
			s.wantPasted("b1", "on its way")
			if s.read("whole.1") == "" {
				t.Error("the paste was cut off")
			}
			if found := commentFiles(t, home); len(found) != 0 {
				t.Errorf("there are still %q", found)
			}
			if found := sentFiles(t, home); len(found) != 1 {
				t.Errorf("what was sent is in %q", found)
			}
		})
	}
}

// TestPasteFails has every way in which a paste does not get there told, and
// the comments stay.
func TestPasteFails(t *testing.T) {
	t.Parallel()
	const blocked = `{"records":[{"state":"blocked","app":"claude","effective_app":"claude","owner":{"pid":7,"name":"claude"},"updated_at":"2030-01-02T03:04:05Z"}]}`
	for name, tt := range map[string]struct {
		before func(s *session) // with the list of agents open
		after  string           // what the first paste does
		long   bool             // the review goes in more than one part
		want   string
		pastes int
	}{
		"closed": {before: func(s *session) {
			for _, f := range []string{"program_status.b1", "process.b1", "modes.b1"} {
				if err := os.Remove(filepath.Join(s.dir, f)); err != nil {
					s.t.Fatal(err)
				}
			}
		}, want: "claude closed, press y to copy"},
		"at a prompt": {before: func(s *session) { s.write("program_status.b1", blocked) }, want: "answer claude's prompt first, press y to copy"},
		"takes no paste": {before: func(s *session) {
			s.write("modes.b1", `{"screen":"primary","modes":[{"name":"bracketed_paste","number":2004,"set":false}]}`)
		}, want: "claude takes no paste now, press y to copy"},
		"lost":           {after: `echo "Error: no luck" >&2; exit 5`, want: "look at the input of claude before sending again", pastes: 1},
		"closed halfway": {after: `rm "$D/program_status.$b" "$D/process.$b"`, long: true, want: "claude closed, press y to copy", pastes: 1},
		"a part of it":   {after: `cp "$D/blocked" "$D/program_status.$b"`, long: true, want: "only 1 of 2 parts reached claude, clear its input", pastes: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, home := repository(t), t.TempDir()
			s := newSession(t, 1)
			s.agent("b1", dir)
			s.write("blocked", blocked)
			if tt.after != "" {
				s.write("after.1", tt.after)
			}
			p := s.start(dir, home)
			p.wants("send → claude")
			says := "still here"
			if tt.long {
				says = "\x1b[200~" + strings.Repeat(says+"\n", 5000) + "\x1b[201~"
			}
			p.comments(says)
			p.types("S")
			p.wants("1  claude")
			if tt.before != nil {
				tt.before(s)
			}
			time.Sleep(600 * time.Millisecond) // the list takes no key right after it came
			p.types("1")
			p.wants(tt.want, "● 1 unsent comment")
			if n := s.pastes(); n != tt.pastes {
				t.Errorf("%d pastes, want %d", n, tt.pastes)
			}
			p.types("q")
			p.ends()
			if found := commentFiles(t, home); len(found) == 0 {
				t.Error("the comment is gone")
			}
		})
	}
}

// TestNoRex works without a rex, and tells why it cannot send.
func TestNoRex(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	for want, env := range map[string][]string{
		"not in Rex, press y to copy":                    nil,
		"the rex command is not installed, press y to c": {"PATH=" + bin + ":/usr/bin:/bin", "REX_BLOCK=self"},
	} {
		p := startWith(t, env, repository(t), t.TempDir())
		p.comments("here")
		p.types("s")
		p.wants(want)
		p.types("y")
		p.wants("copied 1 comment · still unsent")
		p.types("QQ")
		p.ends()
	}
}
