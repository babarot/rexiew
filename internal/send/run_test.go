package send

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/text"
)

// TestMain runs the test binary as another rexiew when it is asked to.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "child" {
		if err := child(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// pane is one rexiew, whose agent is the file input in dir.
type pane struct {
	dir   string
	store *comment.Store
	set   *comment.Set
	// record is the file of the comments that were sent, and kept what is in it.
	record Record
	kept   *comment.Set
	now    comment.File // cart.go as it is on the disk
	// atNow and atPaste run in the middle of a send.
	atNow, atPaste func()
	fails          error  // the error of a paste
	pasted         string // the last text
	history        History
}

func open(dir string) *pane {
	nothing := func() {}
	return &pane{
		dir: dir, store: comment.Open(dir, "/shop"), set: comment.NewSet(time.Now),
		record: comment.OpenSent(dir, "/shop", time.Now), kept: comment.NewSet(time.Now),
		now: file("cart.go", cartOld, cartNew), atNow: nothing, atPaste: nothing,
	}
}

func (p *pane) load(ctx context.Context) error {
	r, err := p.store.Load(ctx)
	p.set.Take(r)
	return err
}

func (p *pane) save(ctx context.Context) error {
	c, _ := p.set.Unsaved()
	r, err := p.store.Save(ctx, c)
	p.set.Take(r)
	return err
}

func (p *pane) job() Job {
	return Job{
		Store: p.store, Record: p.record, Comments: p.set.Copy(), To: Agent{ID: "b1", App: "claude"}, Worktree: "/shop", Clock: time.Now,
		Now: func(context.Context, []comment.Item) ([]comment.Now, error) {
			p.atNow()
			return []comment.Now{{View: uncommitted, Files: []comment.File{p.now}}}, nil
		},
		Paste: func(_ context.Context, t text.Prose) error {
			if p.fails != nil {
				return p.fails
			}
			f, err := os.OpenFile(filepath.Join(p.dir, "input"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			p.pasted = t.String()
			_, err = f.WriteString(p.pasted + "\n")
			p.atPaste()
			return errors.Join(err, f.Close())
		},
	}
}

// send does what the screen is to do.
func (p *pane) send(ctx context.Context) (Done, error) {
	d, err := Run(ctx, p.job())
	p.took(d)
	return d, err
}

func (p *pane) took(d Done) {
	for _, r := range d.Results {
		p.set.Take(r)
	}
	p.set.DeleteUnchanged(d.Comments)
	p.kept.Take(d.Recorded)
	if d.Sent != nil {
		p.history.Add(*d.Sent)
	}
}

func (p *pane) add(t testing.TB, says string) comment.Item {
	t.Helper()
	// The order of the comments is that of their times, and the clock can stand
	// still for some milliseconds. Nobody writes two in that time.
	for now := time.Now(); !time.Now().After(now); {
		time.Sleep(time.Millisecond)
	}
	return write(t, p.set, uncommitted, p.now, "\tdrop()", "\tdrop()", says)
}

func (p *pane) says() string {
	var out []string
	for _, i := range p.set.List(nil) {
		out = append(out, i.Text)
	}
	return strings.Join(out, "|")
}

// inFile is what a rexiew that starts now has.
func inFile(t testing.TB, dir string) string {
	t.Helper()
	p := open(dir)
	must(t, p.load(t.Context()))
	return p.says()
}

// got is what the agent was told, without the places and the code.
func got(t testing.TB, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "input"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for l := range strings.Lines(string(b)) {
		if says, ok := strings.CutPrefix(strings.TrimLeft(l, " "), "says "); ok {
			out = append(out, strings.TrimSpace(says))
		}
	}
	return strings.Join(out, "|")
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func check(t testing.TB, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func rewrite(t testing.TB, s *comment.Set, id, says string) {
	t.Helper()
	d, ok := s.Edit(id)
	if !ok {
		t.Fatal("the comment is gone")
	}
	s.Save(d, says)
}

func TestSend(t *testing.T) {
	dir, ctx := t.TempDir(), t.Context()
	p, other := open(dir), open(dir)
	p.add(t, "says one")
	must(t, p.save(ctx))
	p.add(t, "says two") // not saved yet
	must(t, other.load(ctx))
	other.add(t, "says three") // not known to p
	must(t, other.save(ctx))
	p.now.New = comment.Text("// new\n" + cartNew) // the lines went down since
	p.atPaste = func() {
		if s := inFile(t, dir); strings.Count(s, "says") != 3 {
			t.Errorf("before the agent has them, the file has %q", s)
		}
	}
	d, err := p.send(ctx)
	must(t, err)
	must(t, d.Left)
	check(t, "sent", got(t, dir), "one|two|three")
	check(t, "on the screen", p.says(), "")
	check(t, "in the file", inFile(t, dir), "")
	if len(d.Comments) != 3 || p.history.Len() != 1 || p.history.At(0).Comments[0].Where.String() != "cart.go:9" {
		t.Errorf("%d comments, %d sends, %v", len(d.Comments), p.history.Len(), p.history.At(0).Comments)
	}
	if _, ok := p.set.Unsaved(); ok {
		t.Error("something is left to save")
	}
	// The other one has them on its screen until it looks at the file.
	if _, err := other.send(ctx); !errors.Is(err, ErrNothing) {
		t.Errorf("the other sends them again: %v", err)
	}
	check(t, "on the other screen", other.says(), "")
	check(t, "sent in all", got(t, dir), "one|two|three")
	left, _ := filepath.Glob(filepath.Join(dir, "comments", "[^.]*"))
	left = slices.DeleteFunc(left, func(p string) bool {
		return strings.HasSuffix(p, ".sent.json") || runtime.GOOS == "windows" && strings.HasSuffix(p, ".sending")
	})
	if len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// TestRewrittenDuringSend rewrites a comment while the agent takes the text.
func TestRewrittenDuringSend(t *testing.T) {
	ctx := t.Context()
	for _, c := range []struct {
		name  string
		saved bool // before the send is over
		other bool // in another rexiew
	}{{"not saved", false, false}, {"saved", true, false}, {"by another", true, true}} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p, who := open(dir), open(dir)
			one := p.add(t, "says one")
			p.add(t, "says two")
			must(t, p.save(ctx))
			must(t, who.load(ctx))
			if !c.other {
				who = p
			}
			p.atPaste = func() {
				rewrite(t, who.set, one.ID, "says one again")
				who.add(t, "says new")
				if c.saved {
					must(t, who.save(ctx))
				}
			}
			_, err := p.send(ctx)
			must(t, err)
			check(t, "sent", got(t, dir), "one|two")
			for range 2 {
				must(t, p.save(ctx))
				check(t, "on the screen", p.says(), "says one again|says new")
				check(t, "in the file", inFile(t, dir), "says one again|says new")
			}
		})
	}
}

// TestChangeNumbers has the send delete a comment under the number that the
// screen gives to a rewrite of it.
func TestChangeNumbers(t *testing.T) {
	dir, ctx := t.TempDir(), t.Context()
	first := open(dir)
	one := first.add(t, "says one")
	must(t, first.save(ctx))
	p := open(dir)
	must(t, p.load(ctx))
	p.atPaste = func() { rewrite(t, p.set, one.ID, "says more") }
	_, err := p.send(ctx)
	must(t, err)
	check(t, "on the screen", p.says(), "says more")
	must(t, p.save(ctx))
	check(t, "in the file", inFile(t, dir), "says more")
}

func TestRefused(t *testing.T) {
	dir, ctx := t.TempDir(), t.Context()
	p := open(dir)
	if _, err := p.send(ctx); !errors.Is(err, ErrNothing) {
		t.Errorf("with no comment: %v", err)
	}
	p.add(t, "says one")
	kept := func(what string) {
		t.Helper()
		check(t, what+": on the screen", p.says(), "says one")
		check(t, what+": in the file", inFile(t, dir), "says one")
		check(t, what+": sent", got(t, dir), "")
		if p.history.Len() != 0 {
			t.Errorf("%s: it is in the history", what)
		}
	}

	p.fails = errors.New("answer claude's prompt first")
	if _, err := p.send(ctx); !errors.Is(err, p.fails) {
		t.Errorf("got %v", err)
	}
	kept("the paste failed")
	p.fails = nil

	quit := errors.New("quit")
	ended, end := context.WithCancelCause(ctx)
	p.atNow = func() { end(quit) }
	if _, err := p.send(ended); !errors.Is(err, quit) {
		t.Errorf("got %v", err)
	}
	kept("the program ended")
	p.atNow = func() {}

	unlock, err := comment.Open(dir, "/shop").LockSend()
	must(t, err)
	if _, err := p.send(ctx); !errors.Is(err, comment.ErrSending) {
		t.Errorf("got %v", err)
	}
	kept("another send runs")
	unlock()

	// The program is asked to end while the agent takes the text.
	ended, end = context.WithCancelCause(ctx)
	p.atPaste = func() { end(quit) }
	d, err := p.send(ended)
	must(t, err)
	must(t, d.Left)
	check(t, "sent at the end", got(t, dir), "one")
	check(t, "in the file at the end", inFile(t, dir), "")
}

func TestTooLarge(t *testing.T) {
	for _, over := range []int{0, 1} {
		dir, ctx := t.TempDir(), t.Context()
		p := open(dir)
		empty := len(howToReply + "\n\nWorktree: /shop\n\ncart.go:8\nReply ID: K7QM2XRA.1\n```diff\n+\tdrop()\n```\n")
		p.add(t, strings.Repeat("a", MaxBytes-empty+over))
		_, err := p.send(ctx)
		if over == 0 && (err != nil || len(p.pasted) != MaxBytes) {
			t.Errorf("one that just fits: %v", err)
		}
		if over == 1 && (!errors.Is(err, ErrTooLarge) || p.set.Len() != 1 || inFile(t, dir) == "") {
			t.Errorf("one byte too much: %v, %d comments", err, p.set.Len())
		}
	}
}

// TestCannotSave sends what cannot be written, and what was sent is not taken
// out of the file either.
func TestCannotSave(t *testing.T) {
	gittest.NeedsModes(t)
	dir, ctx := t.TempDir(), t.Context()
	p := open(dir)
	p.add(t, "says one")
	must(t, p.save(ctx))
	p.add(t, "says two")
	folder := filepath.Join(dir, "comments")
	must(t, os.Chmod(folder, 0o500))
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	d, err := p.send(ctx)
	must(t, err)
	if d.Left == nil {
		t.Error("nothing tells that they are still in the file")
	}
	check(t, "sent", got(t, dir), "one|two")
	check(t, "on the screen", p.says(), "")
	check(t, "in the file", inFile(t, dir), "says one")
	must(t, os.Chmod(folder, 0o700))
	must(t, p.save(ctx)) // the screen tries again
	check(t, "in the file at last", inFile(t, dir), "")

	// What cannot be read could have been sent before.
	p.add(t, "says three")
	must(t, p.save(ctx))
	files, _ := filepath.Glob(filepath.Join(folder, "*.json"))
	must(t, os.Chmod(files[0], 0))
	if _, err := p.send(ctx); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("a file that cannot be read: %v", err)
	}
	check(t, "sent", got(t, dir), "one|two")
}

func TestNewerAndBrokenFile(t *testing.T) {
	dir, ctx := t.TempDir(), t.Context()
	p := open(dir)
	p.add(t, "says one")
	must(t, p.save(ctx))
	files, _ := filepath.Glob(filepath.Join(dir, "comments", "*.json"))
	must(t, os.WriteFile(files[0], []byte(`{"format": 99}`), 0o600))
	if _, err := p.send(ctx); !errors.Is(err, comment.ErrNewer) {
		t.Errorf("got %v", err)
	}
	check(t, "sent", got(t, dir), "")
	check(t, "on the screen", p.says(), "says one")

	// One that breaks loses nothing that is on the screen, and what was sent
	// does not come back.
	must(t, os.WriteFile(files[0], []byte(`{`), 0o600))
	d, err := p.send(ctx)
	must(t, err)
	if len(d.Results) == 0 || d.Results[0].Bad == "" {
		t.Error("nobody is told of the broken file")
	}
	must(t, p.save(ctx))
	check(t, "sent", got(t, dir), "one")
	check(t, "on the screen", p.says(), "")
	check(t, "in the file", inFile(t, dir), "")
}

// child is another rexiew. arg is a name or a step.
func child(what, dir, arg string) error {
	ctx, p := context.Background(), open(dir)
	if err := p.load(ctx); err != nil {
		return err
	}
	die := func() {
		if self, err := os.FindProcess(os.Getpid()); err == nil {
			_ = self.Kill() // at once, and nothing is tidied up
		}
		select {}
	}
	switch what {
	case "die":
		switch arg {
		case "before":
			p.atNow = die
		case "after":
			p.atPaste = die
		}
		_, err := p.send(ctx)
		return err
	case "hold": // a send that lasts until the file go is there
		p.atPaste = func() {
			_ = os.WriteFile(filepath.Join(dir, "pasting"), nil, 0o600)
			for range 6000 { // a minute, which is longer than the test waits for anything
				if _, err := os.Stat(filepath.Join(dir, "go")); err == nil {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		_, err := p.send(ctx)
		return err
	case "many": // writes comments and sends whatever there is
		p.atPaste = func() { time.Sleep(time.Millisecond) }
		for n := range perChild {
			rows := diff.Compare(cartOld, cartNew).Rows
			d := p.set.Page(uncommitted, comment.File{Path: arg + strconv.Itoa(n), Old: p.now.Old, New: p.now.New}, rows).Start(0, 0, nil)
			p.set.Save(d, "says "+arg+strconv.Itoa(n))
			if err := p.save(ctx); err != nil {
				return err
			}
			done, err := p.send(ctx)
			if err != nil && !errors.Is(err, comment.ErrSending) && !errors.Is(err, ErrNothing) {
				return err
			}
			if done.Left != nil { // another one can send them again then
				return fmt.Errorf("sent, and still in the file: %w", done.Left)
			}
		}
	}
	return nil
}

const perChild = 25

func start(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(stop)
	c := exec.CommandContext(ctx, os.Args[0], append([]string{"child"}, args...)...)
	c.Stderr = os.Stderr
	must(t, c.Start())
	return c
}

// TestTwoAtOnce has another process in the middle of a send.
func TestTwoAtOnce(t *testing.T) {
	dir, ctx := t.TempDir(), t.Context()
	p := open(dir)
	p.add(t, "says one")
	must(t, p.save(ctx))
	c := start(t, "hold", dir, "")
	for until := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "pasting")); err == nil {
			break
		}
		if time.Now().After(until) {
			t.Fatal("the other does not send")
		}
	}
	from := time.Now()
	if _, err := p.send(ctx); !errors.Is(err, comment.ErrSending) {
		t.Errorf("while the other sends: %v", err)
	}
	if took := time.Since(from); took > 10*time.Second { // the other would not end by itself for a minute
		t.Errorf("it waited for %v", took)
	}
	p.add(t, "says two") // writing goes on
	must(t, p.save(ctx))
	must(t, os.WriteFile(filepath.Join(dir, "go"), nil, 0o600))
	must(t, c.Wait())
	check(t, "in the file", inFile(t, dir), "says two")
	_, err := p.send(ctx)
	must(t, err)
	check(t, "sent", got(t, dir), "one|two")
}

// TestManyAtOnce has processes that write and send all the time.
func TestManyAtOnce(t *testing.T) {
	dir := t.TempDir()
	var all []*exec.Cmd
	want := map[string]int{}
	for _, name := range []string{"a", "b", "c", "d"} {
		all = append(all, start(t, "many", dir, name))
		for n := range perChild {
			want[name+strconv.Itoa(n)] = 1
		}
	}
	for _, c := range all {
		must(t, c.Wait())
	}
	p := open(dir)
	must(t, p.load(t.Context()))
	if _, err := p.send(t.Context()); err != nil && !errors.Is(err, ErrNothing) {
		t.Fatal(err)
	}
	sent := map[string]int{}
	for s := range strings.SplitSeq(got(t, dir), "|") {
		sent[s]++
	}
	if !maps.Equal(sent, want) {
		t.Errorf("sent %d comments of %d, or some twice: %v", len(sent), len(want), slices.Sorted(maps.Keys(sent)))
	}
}

// TestKilled ends a send at its worst moments. The comments are there again,
// and nothing keeps the next one from sending.
func TestKilled(t *testing.T) {
	for step, sent := range map[string]string{"before": "one", "after": "one|one"} {
		dir := t.TempDir()
		p := open(dir)
		p.add(t, "says one")
		must(t, p.save(t.Context()))
		if err := start(t, "die", dir, step).Wait(); err == nil {
			t.Fatal("it was not killed")
		}
		check(t, step+": in the file", inFile(t, dir), "says one")
		_, err := p.send(t.Context())
		must(t, err)
		check(t, step+": sent", got(t, dir), sent)
		check(t, step+": in the file at last", inFile(t, dir), "")
	}
}

// TestSubmit submits after the comments are out of the file, within the lock,
// and only what was pasted.
func TestSubmit(t *testing.T) {
	dir, ctx := t.TempDir(), t.Context()
	p, other := open(dir), open(dir)
	p.add(t, "says one")
	calls := 0
	job := func() Job {
		j := p.job()
		j.Submit = func(context.Context) Submitted {
			calls++
			check(t, "in the file", inFile(t, dir), "")
			if _, err := other.store.LockSend(); !errors.Is(err, comment.ErrSending) {
				t.Errorf("another can send: %v", err)
			}
			return Submitted{State: Working}
		}
		return j
	}
	d, err := Run(ctx, job())
	must(t, err)
	p.took(d)
	if calls != 1 || d.Submitted != (Submitted{State: Working}) {
		t.Errorf("%d calls, %v", calls, d.Submitted)
	}

	if _, err := Run(ctx, job()); !errors.Is(err, ErrNothing) {
		t.Errorf("got %v", err)
	}
	p.add(t, "says two")
	p.fails = errors.New("no luck")
	if _, err := Run(ctx, job()); !errors.Is(err, p.fails) {
		t.Errorf("got %v", err)
	}
	p.fails = nil
	ctx, stop := context.WithCancel(ctx)
	p.atPaste = stop
	d, err = Run(ctx, job())
	must(t, err)
	if calls != 1 || len(d.Comments) != 1 {
		t.Errorf("%d calls, %d comments", calls, len(d.Comments))
	}
}
