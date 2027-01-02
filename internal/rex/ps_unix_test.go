//go:build unix

package rex

import (
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/text"
)

// What ps tells of the shell 7 and of what it runs. The status of the fake is
// of 03:04:05.
const (
	psScript = "    7     1     7 Ss+  Wed Jan  2 03:00:00 2030     sh -c pi \"$@\"; exec \"${SHELL:-/bin/sh}\" -l sh\n"
	psAgent  = "    8     7     7 S+   Wed Jan  2 03:00:00 2030     /opt/my tools/pi\n"
	psHelper = "    9     8     7 S+   Wed Jan  2 03:00:10 2030     helper serve\n"
)

// wrapped has the program app run in the block id, started by a shell that has
// the terminal for Rex, with nothing above that shell.
func (f *fake) wrapped(id, app, shell string) {
	f.t.Helper()
	f.agent(id, app, "done", "/shop")
	f.write("process."+id, `{"foreground":{"pid":7,"name":"`+shell+`","cwd":"/shop"},"child":{"pid":7,"name":"`+shell+`","cwd":"/shop"}}`)
	f.write("program_status."+id, `{"records":[`+wrappedStatus(app, shell, "03:04:05.97")+`]}`)
	f.write("table", psScript+psAgent+psHelper)
}

func wrappedStatus(app, shell, at string) string {
	return `{"state":"done","app":"` + app + `","effective_app":"` + app + `","updated_at":"2030-01-02T` + at + `Z","owner":{"pid":7,"name":"` + shell + `"}}`
}

func TestWrappedAgent(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.view(tab("w1", "t", "b1:x", "b2:shell"))
	f.wrapped("b1", "claude-code", "bash")
	f.write("program_status.b2", `{"records":[]}`)
	agents, err := f.Agents(t.Context())
	if show(agents) != "b1 x t done /shop /shop" || err != nil {
		t.Fatalf("got %s, %v", show(agents), err)
	}
	a := agents[0]
	choice := send.Choose([]send.Agent{{ID: a.Block, Folder: a.Dir, FolderKnown: a.Dir != "", Root: a.Root, RootKnown: a.RootKnown}}, "", "/shop")
	if !choice.One || choice.To.ID != "b1" {
		t.Errorf("it is not chosen without asking: %+v", choice)
	}
	if n := f.calls("ps"); n != 1 {
		t.Errorf("ps ran %d times", n)
	}
	if err := f.Paste(t.Context(), agents[0], text.Clean("x")); err != nil || len(f.pasted()) != 1 {
		t.Errorf("got %v and %q", err, f.pasted())
	}
}

// Ps is run only for a shell that reported.
func TestNoPSForOthers(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.view(tab("w1", "t", "b1:x", "b2:shell", "b3:z"))
	f.agent("b1", "pi", "idle", "/shop")
	f.write("program_status.b2", `{"records":[]}`)
	f.agent("b3", "pi", "idle", "/shop")
	f.write("process.b3", front("zsh", "/shop"))
	if got, err := f.Agents(t.Context()); show(got) != "b1 x t idle /shop /shop" || err != nil {
		t.Errorf("got %s, %v", show(got), err)
	}
	if err := f.Paste(t.Context(), pi, text.Clean("x")); err != nil {
		t.Error(err)
	}
	if n := f.calls("ps"); n != 0 {
		t.Errorf("ps ran %d times", n)
	}
}

// Whatever a shell seems to have reported, it is no agent when it can be
// waiting for a command.
func TestShellIsNoAgent(t *testing.T) {
	t.Parallel()
	ps := func(lines ...string) func(f *fake) {
		return func(f *fake) { f.write("table", strings.Join(lines, "")) }
	}
	line := func(pid, parent, began, args string) string {
		return pid + " " + parent + " 7 S+ Wed Jan 2 " + began + " 2030 " + args + "\n"
	}
	old := line("9", "7", "03:00:00", "statusd -G v1") // a helper of the prompt
	for _, tt := range []struct {
		name string
		set  func(f *fake)
	}{
		{"became another shell", func(f *fake) {
			f.write("process.b1", `{"foreground":{"pid":7,"name":"zsh","cwd":"/shop"}}`)
			f.write("table", line("7", "1", "03:00:00", "/bin/zsh -l"))
		}},
		{"became a shell of the same name", ps(line("7", "1", "03:00:00", "/bin/bash -l"))},
		{"became one that has a program from before", ps(line("7", "1", "03:00:00", "/bin/bash -l"), old)},
		{"became one after Rex told of the script", ps(line("7", "1", "03:00:00", "/bin/zsh -l"), old)},
		{"interactive from the start", ps(line("7", "1", "03:00:00", "bash"), old)},
		{"a login shell", ps(line("7", "1", "03:00:00", "-bash"), old)},
		{"a script that asks for commands", ps(line("7", "1", "03:00:00", "bash -ic pi"), old)},
		{"a later program", ps(psScript, line("10", "7", "03:05:00", "vim"))},
		{"a later program beside an old helper", ps(psScript, line("9", "7", "03:00:00", "helper"), line("10", "7", "03:05:00", "vim"))},
		{"a later script beside an old helper", ps(psScript, line("9", "7", "03:00:00", "helper"), line("10", "7", "03:05:00", "sh /shop/ask.sh"))},
		{"a shell in the script", ps(psScript, line("10", "7", "03:00:00", "zsh"))},
		{"what the agent left, with no parent", ps(psScript, line("9", "1", "03:00:10", "helper"))},
		{"what the agent left, below another", ps(psScript, line("10", "7", "03:05:00", "vim"), psHelper)},
		{"the agent ended and is not cleared away", ps(psScript, "8 7 7 Z+ Wed Jan 2 03:00:00 2030 <defunct>\n")},
		{"a program in the background", ps(psScript, "8 7 8 S Wed Jan 2 03:00:00 2030 server\n")},
		{"nothing runs", ps(psScript)},
		{"the shell is gone", ps(psAgent)},
		{"no time of the report", func(f *fake) {
			f.write("program_status.b1", `{"records":[{"state":"idle","app":"pi","owner":{"pid":7,"name":"bash"}}]}`)
		}},
		{"on another host", func(f *fake) { f.view(tab("w1", "t", "b1:x:"+away)) }},
		{"in an interactive shell in a shell", func(f *fake) {
			f.write("process.b1", `{"foreground":{"pid":7,"name":"bash","cwd":"/shop"},"ancestors":[{"pid":6,"name":"-zsh"}]}`)
			f.write("table", line("7", "6", "03:00:00", "bash")+old)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			f.wrapped("b1", "pi", "bash")
			tt.set(f)
			if got, err := f.Agents(t.Context()); len(got) != 0 || err != nil {
				t.Errorf("got %s, %v", show(got), err)
			}
			if err := f.Paste(t.Context(), pi, text.Clean("x")); !errors.Is(err, ErrClosed) {
				t.Errorf("got %v, want ErrClosed", err)
			}
			if got := f.pasted(); got != nil {
				t.Errorf("%q was pasted", got)
			}
		})
	}
}

// Without an answer of ps the list says that it may lack one, so that no other
// is chosen for being the only one.
func TestPSFails(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.wrapped("b1", "pi", "bash")
	f.write("fail.ps", `echo "ps: bad day" >&2; exit 1`)
	if got, err := f.Agents(t.Context()); len(got) != 0 || err == nil || !strings.Contains(err.Error(), "bad day") {
		t.Errorf("got %s, %v", show(got), err)
	}
	if err := f.Paste(t.Context(), pi, text.Clean("x")); err == nil || f.pasted() != nil {
		t.Errorf("got %v and %q", err, f.pasted())
	}
}

// The agent can end between two parts of a long text.
func TestWrappedAgentEndsInPaste(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.wrapped("b1", "pi", "bash")
	f.write("later", "7 1 7 Ss+ Wed Jan 2 03:00:00 2030 /bin/bash -l\n")
	f.write("fail.paste.2", `mv "$D/later" "$D/table"; echo '{}'`)
	err := f.Paste(t.Context(), pi, text.Clean(strings.Repeat("x", 4*maxPart)))
	if pe, ok := errors.AsType[*PasteError](err); !ok || pe.Arrived != 2 || !errors.Is(err, ErrClosed) {
		t.Errorf("got %v", err)
	}
}

// No event tells that the program of a shell ended, so ps is asked again from
// time to time, and not for each report.
func TestWatchWrappedAgent(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	if f.limits.shells != 10*time.Second {
		t.Errorf("a shell is looked at every %v", f.limits.shells)
	}
	f.limits.shells = time.Hour
	ev := f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.wrapped("b1", "pi", "bash")
	w := f.watch()
	w.wants("b1 x t done /shop /shop")
	for range 50 {
		ev.send(ofBlock("b1", "program_status_changed", `{"id":"","record":`+wrappedStatus("pi", "bash", "03:04:06")+`}`))
	}
	w.quiet()
	if n := f.calls("ps"); n != 1 {
		t.Errorf("ps ran %d times", n)
	}

	// Rex tells of the same process, and it is a shell at its prompt.
	f.write("table", "7 1 7 Ss+ Wed Jan 2 03:00:00 2030 /bin/bash -l\n")
	ev.send(ofBlock("b1", "process_changed", `{"foreground":{"pid":7,"name":"bash","cwd":"/shop"}}`))
	w.wants("")
}

func TestWatchLooksAtShellsAgain(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.limits.shells = 30 * time.Millisecond
	f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.wrapped("b1", "pi", "bash")
	w := f.watch()
	w.wants("b1 x t done /shop /shop")
	f.write("table", psScript)
	w.wants("")
}

// An agent can report in the second it began, and then wait.
func TestWrappedAgentReportsAtOnce(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.wrapped("b1", "pi", "bash")
	for at, want := range map[string]string{"02:59:59.9": "", "03:00:00.5": "b1 x t done /shop /shop"} {
		f.write("program_status.b1", `{"records":[`+wrappedStatus("pi", "bash", at)+`]}`)
		if got, err := f.Agents(t.Context()); show(got) != want || err != nil {
			t.Errorf("%s: got %s, %v", at, show(got), err)
		}
	}
}

// All shells are asked about at once, also when they come one by one.
func TestShellsShareOneLook(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.limits.shells = 200 * time.Millisecond
	f.events(1)
	f.view(tab("w1", "t", "b1:x", "b2:y", "b3:z"))
	table, want := "", []string{}
	for i, id := range []string{"b1", "b2", "b3"} {
		pid := strconv.Itoa(20 + i)
		f.agent(id, "pi", "done", "/shop")
		f.write("process."+id, strings.ReplaceAll(front("sh", "/shop"), `"pid":7`, `"pid":`+pid))
		f.write("program_status."+id, `{"records":[`+strings.ReplaceAll(wrappedStatus("pi", "sh", "03:04:05"), `"pid":7`, `"pid":`+pid)+`]}`)
		table += pid + " 1 " + pid + " Ss+ Wed Jan 2 03:00:00 2030 sh -c pi\n" +
			strconv.Itoa(30+i) + " " + pid + " " + pid + " S+ Wed Jan 2 03:00:00 2030 pi\n"
		want = append(want, id+" "+string("xyz"[i])+" t done /shop /shop")
	}
	f.write("table", table)
	w := f.watch()
	// The first Update has them all: one alone would be taken for the only one.
	if u := w.next(); show(u.Agents) != strings.Join(want, "\n") || u.Err != nil {
		t.Fatalf("got %s, %v", show(u.Agents), u.Err)
	}
	begun := f.calls("ps")
	start := time.Now()
	// Were each asked about alone, there would be three times as many. One that
	// began before the count can be in it.
	eventually(t, "ps runs again and again", func() bool { w.quiet(); return f.calls("ps") >= begun+6 })
	if n, most := f.calls("ps")-begun, int(time.Since(start)/f.limits.shells)+2; n > most {
		t.Errorf("ps ran %d times for three shells, want at most %d", n, most)
	}
	if !strings.Contains(f.read("ps.args"), "-t tty20,tty21,tty22 ") {
		t.Errorf("ps was run with\n%s", f.read("ps.args"))
	}
	if n := f.calls("tty"); n != 3 {
		t.Errorf("the terminals were asked for %d times", n)
	}
}

// What was found holds through one failure of ps, and not through more.
func TestWatchPSFails(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.limits.shells = 30 * time.Millisecond
	f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.wrapped("b1", "pi", "bash")
	w := f.watch()
	w.wants("b1 x t done /shop /shop")
	f.write("fail.ps", `echo "ps: bad day" >&2; mv "$D/fail.ps" "$D/failed"; exit 1`)
	w.quiet()
	eventually(t, "ps failed once", func() bool { return exists(f, "failed") })
	w.quiet()
	f.write("fail.ps", `echo "ps: bad day" >&2; exit 1`)
	if u := w.next(); len(u.Agents) != 0 || u.Err == nil || !strings.Contains(u.Err.Error(), "bad day") {
		t.Fatalf("got %s, %v", show(u.Agents), u.Err)
	}
	f.remove("fail.ps")
	w.wants("b1 x t done /shop /shop")
}

// An answer of ps can be of the shell that was there when it was asked.
func TestOldAnswerOfPS(t *testing.T) {
	t.Parallel()
	const at = "2030-01-02T03:04:05Z"
	began := time.Date(2030, 1, 2, 3, 0, 0, 0, time.UTC)
	sh := &process{PID: 7, Name: "sh", Cwd: "/shop"}
	for name, change := range map[string]func(m *model, conn int){
		"none": nil,
		"an event": func(m *model, _ int) {
			m.apply([]byte(ofBlock("b1", "process_changed", `{"foreground":{"pid":7,"name":"sh","cwd":"/shop"}}`)))
		},
		"an answer": func(m *model, conn int) {
			_, _, at := m.need("b1")
			m.setProcs(conn, "b1", at, processes{Foreground: sh})
		},
		"another and back": func(m *model, conn int) {
			_, _, at := m.need("b1")
			m.setProcs(conn, "b1", at, processes{Foreground: &process{PID: 9, Name: "vim"}})
			_, _, at = m.need("b1")
			m.setProcs(conn, "b1", at, processes{Foreground: sh})
		},
	} {
		m := newModel("self", defaultLimits)
		m.connect(func(error) {})
		conn, _ := m.connection()
		m.viewed, m.stale = true, false
		m.panes = []pane{{id: "b1", local: true}}
		m.blocks["b1"] = &block{hasRecord: true, record: &record{App: "pi", Owner: sh, UpdatedAt: at}}
		m.setProcs(conn, "b1", 0, processes{Foreground: sh})
		jobs, _, hold := m.work()
		if len(jobs) != 1 || len(jobs[0].shells) != 1 || !hold {
			t.Fatalf("%s: got %+v, %v", name, jobs, hold)
		}
		asked := m.now()
		if change != nil {
			change(m, conn)
		}
		s := jobs[0].shells
		s[0].began = began
		m.setShells(jobs[0], asked, s, nil)
		if agents, _, _ := m.list(); (len(agents) == 1) != (change == nil) {
			t.Errorf("%s: got %d agents", name, len(agents))
		}
		if rest := time.Until(m.look.due); change != nil && rest > m.limits.spacing {
			t.Errorf("%s: it is asked again only after %v", name, rest)
		}
		if jobs, _, hold := m.work(); change != nil && (len(jobs) != 1 || !hold) {
			t.Errorf("%s: the list is not held back for it: %+v, %v", name, jobs, hold)
		}
	}
}

func TestRunsScript(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]bool{
		"sh -c pi":                     true,
		"/bin/zsh -lc pi":              true,
		"-bash -c pi":                  true,
		"bash -eo pipefail -c pi":      true,
		"bash --login --norc -c pi":    true,
		"sh /shop/start.sh -i":         true,
		"/bin/bash -eu /shop/start.sh": true,
		"sh":                           false,
		"bash -euo pipefail x.sh":      true,
		"bash -o pipefail x.sh":        true,
		"zsh -f x.sh":                  true,
		"sh -c -- pi":                  true,
		"sh -- x.sh":                   true,
		"bash --norc x.sh":             true,
		"fish -lc pi":                  true,
		"sh --":                        false,
		"bash -o pipefail":             false,
		"bash -norc -O extglob":        false,
		"bash -norc x":                 false,
		"bash -rcfile /shop/rc":        false,
		"bash -O extglob x.sh":         false,
		"bash --posix -c pi":           false,
		"zsh -o SHIN_STDIN x":          false,
		"zsh -o Inter_Active -c pi":    false,
		"zsh -ofoo -c pi":              false,
		"mksh -T tty x":                false,
		"fish -o /shop/log":            false,
		"fish -f features":             false,
		"-zsh":                         false,
		"zsh -l":                       false,
		"sh -c":                        false,
		"sh -c -i pi":                  false,
		"bash -ic pi":                  false,
		"bash -o interactive -c pi":    false,
		"bash --rcfile /shop/rc":       false,
		"bash --init-file /shop/rc":    false,
		"bash -O extglob":              false,
		"zsh -o emacs":                 false,
		"zsh +x":                       false,
		"sh -s x":                      false,
		"sh -":                         false,
		"fish -C ls":                   false,
		"nu -e ls":                     false,
		"busybox sh":                   false,
		"login someone":                false,
		"node /shop/pi.js":             false,
	} {
		if got := (running{args: strings.Fields(args)}).runsScript(); got != want {
			t.Errorf("%s: got %v", args, got)
		}
	}
}

func TestTable(t *testing.T) {
	t.Parallel()
	const at = " S+ Wed Jan 2 03:00:00 2030 "
	for _, tt := range []struct {
		name, ps string
		want     string
	}{
		{"a script in a script", "7 1 7" + at + "sh -c x\n8 7 7" + at + "bash /shop/start.sh\n9 8 7 S+ Wed Jan 2 03:00:02 2030 pi\n", "03:00:02"},
		{"the last of two", "7 1 7" + at + "sh -c x\n8 7 7 S+ Wed Jan 2 03:00:09 2030 pi\n9 7 7 S+ Wed Jan 2 03:00:02 2030 server\n", "03:00:09"},
		{"two of one second", "7 1 7" + at + "sh -c x\n8 7 7" + at + "helper\n9 7 7" + at + "zsh\n", "00:00:00"},
		{"broken lines", "\nx\n7 1 7" + at + "sh -c x\n8 7 7 S+ Wed Foo 2 03:00:09 2030 pi\n9 x 7" + at + "pi\n", "00:00:00"},
		{"a circle", "7 8 7" + at + "sh -c x\n8 7 7" + at + "sh -c x\n", "00:00:00"},
	} {
		if got := parsePS(tt.ps).began(7).Format(time.TimeOnly); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
}

// The ps of this system and real shells.
func TestRealShells(t *testing.T) {
	t.Parallel()
	c := &Client{env: []string{"PATH=/usr/bin:/bin", "TZ=Asia/Tokyo", "LC_ALL=ja_JP.UTF-8"}, limits: defaultLimits}
	for _, tt := range []struct {
		name string
		args []string
		runs bool
	}{
		{"a script", []string{"-c", "sleep 60; exec sh"}, true},
		{"a script in a script", []string{"-c", "sh -c 'sleep 60; :'; :"}, true},
		{"a script that became a shell", []string{"-c", "sleep 60 & exec sh"}, false},
		{"a shell", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			cmd := exec.Command("/bin/sh", tt.args...)
			// A session of its own, whose process group has the terminal.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
			control, tty, err := pty.Open()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = control.Close(), tty.Close() })
			// A shell does not end while no one has read what it wrote.
			go func() { _, _ = io.Copy(io.Discard, control) }()
			cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				_ = cmd.Wait()
			})
			if !tt.runs {
				// Seen only once the shell is what it is to become.
				eventually(t, "the shell is there", func() bool {
					g := group(t, cmd.Process.Pid)
					shell := g[cmd.Process.Pid]
					return len(shell) == 1 && strings.HasSuffix(shell[0], "sh") && (sleeping(g) != 0) == (tt.args != nil)
				})
				if began, err := look(t, c, cmd.Process.Pid); !began.IsZero() || err != nil {
					t.Errorf("got %v, %v", began, err)
				}
				return
			}
			var began time.Time
			eventually(t, "the program is found", func() bool {
				var err error
				if began, err = look(t, c, cmd.Process.Pid); err != nil {
					t.Fatal(err)
				}
				return !began.IsZero()
			})
			// Linux works the time out from that of the boot, a second off
			// at times.
			if d := began.Sub(start); d < -3*time.Second || d > 10*time.Second {
				t.Errorf("it began %v after it was started", d)
			}
			// It ends, and the script with it or as another shell.
			pid := sleeping(group(t, cmd.Process.Pid))
			if pid == 0 {
				t.Fatal("no sleep to end") // and 0 would be the group of the test
			}
			if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			eventually(t, "it is seen to end", func() bool {
				began, err := look(t, c, cmd.Process.Pid)
				return began.IsZero() && err == nil
			})
		})
	}
}

// look is what c finds for one shell.
func look(t *testing.T, c *Client, pid int) (time.Time, error) {
	t.Helper()
	s, err := c.look(t.Context(), []shell{{pid: pid}})
	if err != nil {
		return time.Time{}, err
	}
	return s[0].began, nil
}

// group are the processes of a process group with their arguments.
func group(t *testing.T, id int) map[int][]string {
	t.Helper()
	out, err := exec.Command("ps", "-axo", "pgid=,pid=,args=").Output()
	if err != nil {
		t.Fatal(err)
	}
	g := map[int][]string{}
	for l := range strings.Lines(string(out)) {
		f := strings.Fields(l)
		if len(f) < 3 || f[0] != strconv.Itoa(id) {
			continue
		}
		pid, err := strconv.Atoi(f[1])
		if err != nil {
			t.Fatal(err)
		}
		g[pid] = f[2:]
	}
	return g
}

// sleeping is the number of the sleep in g, and 0 when there is none.
func sleeping(g map[int][]string) int {
	for pid, args := range g {
		if args[0] == "sleep" {
			return pid
		}
	}
	return 0
}

// TestPasteToScript pastes to an agent that a shell script started, which has
// the terminal under the name of the shell.
func TestPasteToScript(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.view(tab("w1", "t", "b1:x"))
	f.wrapped("b1", "pi", "sh")
	f.write("process.b1", `{"foreground":{"pid":7,"name":"sh","cwd":"/shop"},"ancestors":[{"pid":6,"name":"-zsh"},{"pid":5,"name":"login"}]}`)
	agents, err := f.Agents(t.Context())
	if err != nil || len(agents) != 1 || agents[0].Dir != "/shop" {
		t.Fatalf("the agents are %v, %v", agents, err)
	}
	if err := f.Paste(t.Context(), agents[0], text.Clean("x")); err != nil {
		t.Error(err)
	}
}
