package rex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type watching struct {
	*fake
	w *Watcher
}

func (f *fake) watch() watching {
	f.t.Helper()
	w := f.Watch(f.t.Context())
	f.t.Cleanup(w.Close)
	return watching{f, w}
}

// next is the next Update, which has to come.
func (w watching) next() Update {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), patience)
	defer cancel()
	u, err := w.w.Next(ctx)
	if err != nil {
		w.t.Fatalf("no Update came: %v", err)
	}
	return u
}

// wants waits for the agents, whatever comes before them.
func (w watching) wants(want string) {
	w.t.Helper()
	var u Update
	for range 1000 {
		if u = w.next(); u.Err == nil && show(u.Agents) == want {
			return
		}
	}
	w.t.Fatalf("got\n%s, %v\nwant\n%s", show(u.Agents), u.Err, want)
}

// quiet checks that nothing is told of for a while.
func (w watching) quiet() {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 100*time.Millisecond)
	defer cancel()
	if u, err := w.w.Next(ctx); err == nil {
		w.t.Errorf("got an Update for nothing: %s, %v", show(u.Agents), u.Err)
	}
}

func TestWatch(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	ev := f.events(1)
	f.view(tab("w1", "t", "b1:x", "b2:shell"))
	f.agent("b1", "pi", "idle", "/shop")
	f.write("program_status.b2", `{"records":[]}`)
	w := f.watch()
	if u := w.next(); show(u.Agents) != "b1 x t idle /shop /shop" || u.Err != nil {
		t.Fatalf("got %s, %v", show(u.Agents), u.Err)
	}
	calls := f.calls("")

	// An agent started in the shell after rexiew.
	ev.send(ofBlock("b2", "process_changed", `{"generation":1,"foreground":{"pid":7,"name":"codex","cwd":"/shop/sub"}}`),
		statusEvent("b2", "codex", "idle"))
	w.wants("b1 x t idle /shop /shop\nb2 codex t idle /shop/sub /shop")
	ev.send(statusEvent("b1", "pi", "working"))
	w.wants("b1 x t working /shop /shop\nb2 codex t idle /shop/sub /shop")

	// What says nothing new about the agents.
	ev.send(
		statusEvent("b1", "pi", "working"),
		ofBlock("b1", "program_status_changed", `{"id":"task","record":{"id":"task","state":"blocked","app":"pi"}}`),
		ofBlock("b1", "program_status_removed", `{"ids":["task"],"reason":"clear"}`),
		ofBlock("b1", "size_changed", `{"columns":80}`),
		ofBlock("self", "program_status_changed", `{"id":"","record":{"state":"idle","app":"pi"}}`),
		session("client_connected", `{}`), session("client_disconnected", `{}`),
		`{"type":"keymap_changed","payload":{"generation":1}}`,
	)
	w.quiet()

	// Broken ones, which must not stop the others.
	ev.send(`not json`, `null`, `{"payload":[]}`, `{"payload":{"event":{"type":"block_event","payload":7}}}`,
		ofBlock("b1", "program_status_changed", `{"id":7}`), ofBlock("b1", "process_changed", `[]`), ofBlock("", "process_changed", `{}`),
		session("block_closed", `"b1"`), "", strings.Repeat("x", maxLine+10),
		statusEvent("b1", "pi", "blocked"))
	w.wants("b1 x t blocked /shop /shop\nb2 codex t idle /shop/sub /shop")

	// The program ends, and its status stays or goes.
	ev.send(ofBlock("b2", "process_changed", `{"generation":2,"foreground":{"pid":3,"name":"zsh","cwd":"/shop"}}`))
	w.wants("b1 x t blocked /shop /shop")
	ev.send(ofBlock("b1", "program_status_removed", `{"ids":["","task"],"reason":"foreground"}`))
	w.wants("")
	if n := f.calls(""); n != calls {
		t.Errorf("events that tell all there is to know cost %d calls of rex", n-calls)
	}
}

// The time of an Update is that of the first event it tells of, also when no one
// waited or when more was asked before it could be told, and never that of one
// from before.
func TestWatchTellsWhen(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	ev := f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	w := f.watch()
	w.wants("b1 x t idle /shop /shop")
	heard := func() bool {
		w.w.m.mu.Lock()
		defer w.w.m.mu.Unlock()
		return !w.w.m.heard.IsZero()
	}
	ev.send(statusEvent("b1", "pi", "idle")) // nothing new
	eventually(t, "that is read", heard)
	w.quiet()

	before := time.Now()
	ev.send(statusEvent("b1", "pi", "working"))
	eventually(t, "the event is there", heard)
	after := time.Now()
	time.Sleep(50 * time.Millisecond)
	if u := w.next(); show(u.Agents) != "b1 x t working /shop /shop" || u.At.Before(before) || u.At.After(after) {
		t.Errorf("%s, told %v after the event", show(u.Agents), u.At.Sub(before))
	}
}

// A change to the tabs is asked for, however many events tell of it.
func TestWatchAsksOnce(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.limits.spacing = 300 * time.Millisecond
	ev := f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	w := f.watch()
	w.wants("b1 x t idle /shop /shop")

	f.agent("b2", "codex", "idle", "/shop")
	f.view(tab("w1", "t", "b1:x", "b2:y"))
	start := time.Now()
	for i := range 200 {
		ev.send(session("session_view_changed", fmt.Sprintf(`{"revision":%d}`, i)), statusEvent("b1", "pi", []string{"idle", "working"}[i%2]))
	}
	w.wants("b1 x t working /shop /shop\nb2 y t idle /shop /shop")
	w.quiet()
	if n, most := f.calls("session.view")+f.calls("view"), int(time.Since(start)/f.limits.spacing)+3; n > most {
		t.Errorf("Rex was asked %d times for 200 events, want at most %d", n, most)
	}
	if n := f.calls("program_status.b1"); n != 1 {
		t.Errorf("a pane that is known was asked %d times", n)
	}

	ev.send(session("block_closed", `{"block_id":"b1"}`))
	w.wants("b2 y t idle /shop /shop")
}

// A program that reports from the foreground is there, though what is known of
// the pane is older.
func TestWatchAsksWhoIsInFront(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	ev := f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.write("program_status.b1", `{"records":[]}`)
	f.write("process.b1", front("zsh", "/shop"))
	w := f.watch()
	w.wants("")
	ev.send(ofBlock("b1", "process_changed", front("zsh", "/shop")))
	w.quiet()
	f.write("process.b1", front("pi", "/shop"))
	ev.send(statusEvent("b1", "pi", "idle"))
	w.wants("b1 x t idle /shop /shop")
}

// An event can come while Rex is asked about the same pane, and is newer than
// the answer.
func TestEventDuringAsk(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	ev := f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	f.write("fail.program_status.b1", `cat "$D/program_status.b1"; while [ ! -e "$D/go" ]; do sleep 0.01; done`)
	w := f.watch()
	got := make(chan Update, 1)
	go func() {
		u, _ := w.w.Next(t.Context())
		got <- u
	}()
	eventually(t, "Rex is asked", func() bool { return f.calls("program_status.b1") == 1 })
	ev.send(statusEvent("b1", "pi", "blocked"))
	eventually(t, "the event is read", func() bool {
		w.w.m.mu.Lock()
		defer w.w.m.mu.Unlock()
		return w.w.m.clock == 1
	})
	f.write("go", "")
	if u := <-got; show(u.Agents) != "b1 x t blocked /shop /shop" {
		t.Errorf("got %s, %v", show(u.Agents), u.Err)
	}
}

func TestWatchRestarts(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	if f.limits.restart = defaultLimits.restart; f.limits.restart != 2*time.Second {
		t.Errorf("the events start again after %v", f.limits.restart)
	}
	f.limits.restart = 150 * time.Millisecond
	first, second := f.events(1), f.events(2)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	w := f.watch()
	w.wants("b1 x t idle /shop /shop")

	// Rex is asked for the tabs, and answers only after the connection it was
	// asked on is gone.
	f.write("fail.view", `cp "$D/view" "$D/old"; while [ ! -e "$D/go" ]; do sleep 0.01; done; cat "$D/old"`)
	first.send(session("session_view_changed", viewChanged))
	got := make(chan Update, 10)
	stop, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for {
			u, err := w.w.Next(stop)
			if err != nil {
				close(got)
				return
			}
			got <- u
		}
	}()
	eventually(t, "Rex is asked", func() bool { return f.read("old") != "" })
	f.view(tab("w1", "t", "b1:x", "b2:y"))
	f.agent("b1", "pi", "working", "/shop") // no event tells of it
	f.agent("b2", "codex", "idle", "/shop")
	start := time.Now()
	_ = first.Close()
	eventually(t, "rex events runs again", func() bool { return f.calls("events") == 2 })
	if d := time.Since(start); d < f.limits.restart {
		t.Errorf("it started again after %v", d)
	}
	eventually(t, "it is connected", func() bool { n, down := w.w.m.connection(); return n == 2 && down == nil })
	f.remove("fail.view")
	f.write("go", "")
	want := "b1 x t working /shop /shop\nb2 y t idle /shop /shop"
	for u := range got {
		if s := show(u.Agents); s == want && u.Err == nil {
			break
		} else if s != "b1 x t idle /shop /shop" {
			t.Fatalf("got\n%s, %v", s, u.Err)
		}
	}
	second.send(statusEvent("b2", "codex", "done"))
	if u := <-got; show(u.Agents) != "b1 x t working /shop /shop\nb2 y t done /shop /shop" {
		t.Errorf("got\n%s, %v", show(u.Agents), u.Err)
	}
}

// A failure keeps the agents, is told of once, and so is its end.
func TestWatchFails(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	ev := f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	w := f.watch()
	w.wants("b1 x t idle /shop /shop")
	f.write("fail.view", `echo "Error: bad day" >&2; exit 1`)
	ev.send(session("session_view_changed", viewChanged))
	u := w.next()
	if u.Err == nil || !strings.Contains(u.Err.Error(), "bad day") || show(u.Agents) != "b1 x t idle /shop /shop" {
		t.Fatalf("got %s, %v", show(u.Agents), u.Err)
	}
	w.quiet()
	f.remove("fail.view")
	if u := w.next(); u.Err != nil || show(u.Agents) != "b1 x t idle /shop /shop" {
		t.Fatalf("got %s, %v", show(u.Agents), u.Err)
	}

	_ = ev.Close() // and there is no second pipe: Rex is gone
	if u := w.next(); u.Err == nil || show(u.Agents) != "b1 x t idle /shop /shop" {
		t.Fatalf("got %s, %v", show(u.Agents), u.Err)
	}
	next := f.events(0)
	for {
		if u := w.next(); u.Err == nil {
			break
		}
	}
	next.send(statusEvent("b1", "pi", "done"))
	w.wants("b1 x t done /shop /shop")
}

// Without rex running at all, the first answer is why.
func TestWatchWithoutServer(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	w := f.watch()
	if u := w.next(); u.Err == nil || !strings.Contains(u.Err.Error(), "no server") || u.Agents != nil {
		t.Errorf("got %s, %v", show(u.Agents), u.Err)
	}
}

// Rex events that does not even say that it is connected is started again.
func TestWatchSilent(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.limits.call = 2 * time.Second // a busy computer has to answer within it
	if err := syscall.Mkfifo(filepath.Join(f.dir, "events.1"), 0o600); err != nil {
		t.Fatal(err)
	}
	for n := range 5 { // more than one, for when it still is too busy
		f.events(n + 2)
	}
	f.view(tab("w1", "t"))
	w := f.watch()
	if u := w.next(); !errors.Is(u.Err, errSilent) {
		t.Errorf("got %v", u.Err)
	}
	w.wants("")
}

// The events go on for the session the tab was in, so they are started again
// for the one it is in now.
func TestWatchMoved(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	ev := f.events(1)
	f.view(tab("w1", "t"))
	w := f.watch()
	w.wants("")
	f.write("view", `{"session_id":"session:2","windows":[]}`)
	ev.send(session("session_view_changed", viewChanged))
	if u := w.next(); !errors.Is(u.Err, errMoved) {
		t.Errorf("got %v", u.Err)
	}
	eventually(t, "rex events runs again", func() bool { return exists(f, "started.2") })
}

func exists(f *fake, name string) bool {
	_, err := os.Stat(filepath.Join(f.dir, name))
	return err == nil
}

// A folder that git could not look into is looked into again.
func TestRootIsFoundLater(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	asked := make(chan struct{}, 100)
	f.root = func(context.Context, string) (string, error) {
		asked <- struct{}{}
		if len(asked) < 3 {
			return "", errors.New("git died")
		}
		return "/shop", nil
	}
	w := f.watch()
	if u := w.next(); show(u.Agents) != "b1 x t idle /shop ?" || u.Err != nil {
		t.Errorf("got %s, %v", show(u.Agents), u.Err)
	}
	if u := w.next(); show(u.Agents) != "b1 x t idle /shop /shop" {
		t.Errorf("got %s, %v", show(u.Agents), u.Err)
	}
	w.quiet()
	if len(asked) != 3 {
		t.Errorf("git was asked %d times", len(asked))
	}
}

// Close leaves no rex behind, and ends a Next that waits.
func TestWatchClose(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.events(1)
	f.view(tab("w1", "t"))
	f.write("fail.events", `echo $$ > "$D/pid"; exec cat "$D/events.$n"`)
	w := f.watch()
	w.wants("")
	pid, err := strconv.Atoi(strings.TrimSpace(f.read("pid")))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancelCause(t.Context())
	why := errors.New("why")
	time.AfterFunc(10*time.Millisecond, func() { cancel(why) })
	if _, err := w.w.Next(ctx); !errors.Is(err, why) {
		t.Errorf("got %v, want the cause of ctx", err)
	}
	ended := make(chan error, 1)
	go func() {
		_, err := w.w.Next(t.Context())
		ended <- err
	}()
	w.w.Close()
	if err := <-ended; !errors.Is(err, errClosed) {
		t.Errorf("got %v from Next", err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("rex events still runs: %v", err)
	}
}

// Nothing that was asked before a restart is taken in after it.
func TestAnswerOfOldConnection(t *testing.T) {
	t.Parallel()
	m := newModel("self", defaultLimits)
	drop := func(error) {}
	m.connect(drop)
	old, _ := m.connection()
	m.connect(drop)
	var v view
	if err := json.Unmarshal([]byte(`{"session_id":"s","windows":[`+tab("w1", "t", "b1:x")+`]}`), &v); err != nil {
		t.Fatal(err)
	}
	m.setView(old, v, nil)
	if _, viewed, _ := m.list(); viewed {
		t.Error("an old view was taken in")
	}
	now, _ := m.connection()
	m.setView(now, v, nil)
	m.work() // b1 is asked for
	m.setRecord(old, "b1", 0, &record{State: Idle, App: "pi"})
	if record, _, _ := m.need("b1"); !record {
		t.Error("an old status was taken in")
	}
	p := &process{PID: 7, Name: "pi", Cwd: "/shop"}
	m.setRecord(now, "b1", 0, &record{State: Idle, App: "pi", Owner: p})
	m.setProcs(old, "b1", 0, processes{Foreground: &process{PID: 8}})
	if _, procs, _ := m.need("b1"); !procs {
		t.Error("old processes were taken in")
	}
	m.setProcs(now, "b1", 0, processes{Foreground: p})
	m.work() // /shop is asked for
	m.setRoot(old, "/shop", "/old", nil)
	if as, _, _ := m.list(); show(as) != "b1 x t idle /shop ?" {
		t.Errorf("an old root was taken in: %s", show(as))
	}
}

// When Rex is back but gives no list yet, the last one stands.
func TestWatchFailsAfterRestart(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	first := f.events(1)
	f.events(2)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	w := f.watch()
	w.wants("b1 x t idle /shop /shop")
	f.write("fail.view", `echo "Error: bad day" >&2; exit 1`)
	_ = first.Close()
	for {
		u := w.next()
		if show(u.Agents) != "b1 x t idle /shop /shop" {
			t.Fatalf("got %q, %v", show(u.Agents), u.Err)
		}
		if u.Err != nil && strings.Contains(u.Err.Error(), "bad day") {
			break
		}
	}
	f.remove("fail.view")
	w.wants("b1 x t idle /shop /shop")
}

// The end of a line that is too long must not pass for an event.
func TestLines(t *testing.T) {
	t.Parallel()
	var got []string
	in := "a\n" + strings.Repeat("x", maxLine) + "forged\nb\nc"
	if err := lines(strings.NewReader(in), func(l []byte) { got = append(got, strings.TrimSpace(string(l))) }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "a b c" {
		t.Errorf("got %d lines: %.40q", len(got), got)
	}
}

// A pane that does not answer holds up no other, not even for the time it
// takes to give up on it.
func TestPaneFails(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.limits.minRetry, f.limits.maxRetry = time.Hour, time.Hour
	ev := f.events(1)
	f.view(tab("w1", "t", "b1:x", "b2:y", "b3:z"))
	f.agent("b1", "pi", "idle", "/shop")
	f.agent("b2", "pi", "idle", "/shop")
	f.agent("b3", "pi", "idle", "/shop")
	f.write("fail.program_status.b1", `echo "Error: bad day" >&2; exit 1`)
	f.write("fail.program_status.b3", `echo "Error: bad day" >&2; exit 1`)
	w := f.watch()
	if u := w.next(); show(u.Agents) != "b2 y t idle /shop /shop" || u.Err == nil || u.Err.Error() != "2 panes did not answer: rex block.method: bad day" {
		t.Fatalf("got %s, %v", show(u.Agents), u.Err)
	}

	f.agent("b4", "codex", "idle", "/shop")
	f.view(tab("w1", "t", "b1:x", "b2:y", "b3:z", "b4:n"))
	ev.send(session("session_view_changed", viewChanged))
	if u := w.next(); show(u.Agents) != "b2 y t idle /shop /shop\nb4 n t idle /shop /shop" || u.Err == nil {
		t.Fatalf("got %s, %v", show(u.Agents), u.Err)
	}

	// Events tell all that could not be asked for.
	for _, id := range []string{"b1", "b3"} {
		ev.send(ofBlock(id, "process_changed", front("pi", "/shop")), statusEvent(id, "pi", "idle"))
	}
	w.wants("b1 x t idle /shop /shop\nb2 y t idle /shop /shop\nb3 z t idle /shop /shop\nb4 n t idle /shop /shop")
	if n := f.calls("program_status.b1"); n != 1 {
		t.Errorf("it was asked %d times", n)
	}
}

func TestHungPane(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.limits.call = 2 * patience
	ev := f.events(1)
	f.view(tab("w1", "t", "b1:x", "b2:y"))
	f.agent("b1", "pi", "idle", "/shop")
	f.agent("b2", "pi", "idle", "/shop")
	f.write("fail.program_status.b1", `[ -e "$D/hang" ] || exit 1; trap '' TERM; echo $$ > "$D/pid"; exec sleep 300`)
	w := f.watch()
	if u := w.next(); show(u.Agents) != "b2 y t idle /shop /shop" || u.Err == nil {
		t.Fatalf("got %s, %v", show(u.Agents), u.Err)
	}
	f.write("hang", "")
	eventually(t, "it is asked again, and hangs", func() bool { w.quiet(); return f.read("pid") != "" })
	pid, err := strconv.Atoi(strings.TrimSpace(f.read("pid")))
	if err != nil {
		t.Fatal(err)
	}
	ev.send(statusEvent("b2", "pi", "done"))
	if u := w.next(); show(u.Agents) != "b2 y t done /shop /shop" {
		t.Errorf("got %s", show(u.Agents))
	}
	if err := syscall.Kill(pid, 0); err != nil {
		t.Errorf("the other was told of only once this one was given up: %v", err)
	}
	w.w.Close() // it does not stop when it is told to, and is killed
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("it still runs: %v", err)
	}
}

// The words of a failure change from one try to the next, and its panes answer
// in any order. That is nothing new.
func TestFailureIsToldOnce(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.events(1)
	f.view(tab("w1", "t", "b1:x", "b2:y", "b3:z"))
	f.agent("b3", "pi", "idle", "/shop")
	for _, id := range []string{"b1", "b2"} {
		f.write("fail.program_status."+id, `echo "Error: `+id+` try $$" >&2; exit 1`)
	}
	w := f.watch()
	if u := w.next(); u.Err == nil || !strings.HasPrefix(u.Err.Error(), "2 panes did not answer: rex block.method: b1 try") {
		t.Fatalf("got %v", u.Err)
	}
	n := f.calls("program_status.b2")
	eventually(t, "it is asked again", func() bool { w.quiet(); return f.calls("program_status.b2") > n+1 })
}

// A folder comes to be in a working tree, and goes out of one, with no event.
func TestRootIsLookedForAgain(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	if f.limits.roots = defaultLimits.roots; f.limits.roots != time.Minute {
		t.Errorf("it is looked for every %v", f.limits.roots)
	}
	f.limits.roots = 30 * time.Millisecond
	f.events(1)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	var inside atomic.Bool
	f.root = func(context.Context, string) (string, error) {
		if inside.Load() {
			return "/shop", nil
		}
		return "", nil
	}
	w := f.watch()
	w.wants("b1 x t idle /shop ")
	inside.Store(true)
	w.wants("b1 x t idle /shop /shop")
	inside.Store(false)
	w.wants("b1 x t idle /shop ")
}
