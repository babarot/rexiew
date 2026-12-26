package tui

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/lastturn"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

var update = flag.Bool("update", false, "rewrite the screens in testdata")

// head is the part of a file that no one changed.
var head = func() string {
	var b strings.Builder
	b.WriteString("package cart\n")
	for i := 2; i <= 23; i++ {
		fmt.Fprintf(&b, "// line %d\n", i)
	}
	return b.String()
}()

var (
	oldCart = head + `// Total adds up the prices of the items.
func (c *Cart) Total() (int, error) {
	if len(c.items) == 0 {
		return 0, ErrEmpty
	}
	sum := 0
	for _, it := range c.items {
		sum += it.Price
	}
	return sum, nil
}
`
	newCart = head + `// Total adds up the price times the quantity of each item.
func (c *Cart) Total() (int, error) {
	if len(c.items) == 0 {
		return 0, ErrEmpty
	}
	sum := 0
	for _, it := range c.items {
		sum += it.Price * it.Qty
	}
	return sum, nil
}

// Remove takes the item with the SKU out of the cart. It reports whether
// the cart had the item.
func (c *Cart) Remove(sku string) bool {
	for i, it := range c.items {
		if it.SKU == sku {
			c.items = append(c.items[:i], c.items[i+1:]...)
			return true
		}
	}
	return false
}
`
)

func versionOf(s string) git.Version {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return git.Version{Content: git.Content{Text: s, Size: int64(len(s)), Lines: strings.Count(s, "\n")},
		Mode: "100644", ID: fmt.Sprintf("%x", h.Sum64())}
}

// changed is a file whose text was old and is now. An empty one was not there.
func changed(path, old, now string) changes.File {
	f := changes.File{File: git.File{Path: path, Status: git.Modified}}
	if old == "" {
		f.Status = git.Added
	} else {
		f.Old = versionOf(old)
	}
	if now == "" {
		f.Status = git.Deleted
	} else {
		f.New = versionOf(now)
	}
	t := textOf(f)
	f.Added, f.Deleted = t.Added, t.Deleted
	return f
}

func textOf(f changes.File) *changes.Text {
	t, err := changes.NewPreparer(highlight.New(), slog.New(slog.DiscardHandler)).Text(context.Background(), f)
	if err != nil {
		panic(err)
	}
	return t
}

// shop is a repository with changes in several folders.
func shop() []changes.File {
	return []changes.File{
		changed("README.md", numbered("text", 90), numbered("text", 45)+numbered("more", 60)),
		changed("cart/cart.go", oldCart, newCart),
		changed("cart/cart_test.go", "", numbered("test", 14)),
		changed("go.mod", "module shop\ngo 1.25\n", "module shop\ngo 1.26\n"),
	}
}

// market is a repository with more changes, as whole screens show them.
func market() []changes.File {
	out := []changes.File{changed("cart/cart.go", oldCart, newCart)}
	for _, f := range []struct {
		path           string
		added, deleted int
	}{
		{"cart/cart_test.go", 14, 0}, {"README.md", 55, 7}, {".github/workflows/test.yml", 1, 1},
		{"cart/discount.go", 10, 0}, {"cart/discount_test.go", 11, 0}, {"cmd/shop/main.go", 5, 1},
		{"go.mod", 1, 1}, {"internal/price/round.go", 6, 0}, {"internal/price/round_test.go", 9, 0},
	} {
		out = append(out, changed(f.path, numbered("old", f.deleted), numbered("new", f.added)))
	}
	return out
}

func numbered(word string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%s %d\n", word, i+1)
	}
	return b.String()
}

// reader is a Reader the test gives the answers for. One that names no scope is
// of the scope there is when it is given.
type reader struct {
	answers chan changes.Update

	mu    sync.Mutex
	asked int
	scope changes.Scope
	// first gives the first answer of a scope, and again that of a Refresh.
	// Without them the test gives those too.
	first func(changes.Scope) changes.Update
	again func() changes.Update
	// fresh is what first gave, until Next takes it. A scope that was left
	// before that is never told of, and one that was come back to is again.
	fresh *changes.Update
	wake  chan struct{}
	now   func(context.Context) ([]git.File, error)
	// of is what a send reads of a scope, and now is that of the others.
	of map[changes.Scope]func(context.Context) ([]git.File, error)
	// any is what it reads of every scope, when it is set.
	any  func(changes.Scope) []git.File
	once int // how many scopes were read that way
}

func (r *reader) Next(ctx context.Context) (changes.Update, error) {
	for {
		r.mu.Lock()
		u := r.fresh
		r.fresh = nil
		r.mu.Unlock()
		if u != nil {
			return *u, nil
		}
		select {
		case <-r.wake:
		case u := <-r.answers:
			r.mu.Lock()
			defer r.mu.Unlock()
			if u.Scope == nil {
				u.Scope = r.at()
			}
			return u, nil
		case <-ctx.Done():
			return changes.Update{}, context.Cause(ctx)
		}
	}
}

func (r *reader) at() changes.Scope {
	if r.scope == nil {
		return changes.Uncommitted{}
	}
	return r.scope
}

// SetScope drops what was not taken yet and begins anew, for the same scope as
// well, as the real one does.
func (r *reader) SetScope(s changes.Scope) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scope, r.fresh = s, nil
	for len(r.answers) > 0 {
		<-r.answers
	}
	if r.first != nil {
		u := r.first(s)
		r.fresh = &u
		select {
		case r.wake <- struct{}{}:
		default:
		}
	}
}

// Once gives what of or now says, or nothing.
func (r *reader) Once(ctx context.Context, scopes ...changes.Scope) []changes.Read {
	out := make([]changes.Read, len(scopes))
	for i, s := range scopes {
		r.mu.Lock()
		now := r.now
		if of := r.of[s]; of != nil {
			now = of
		}
		if r.any != nil {
			files := r.any(s)
			now = func(context.Context) ([]git.File, error) { return files, nil }
		}
		r.once++
		r.mu.Unlock()
		if now != nil {
			out[i].Files, out[i].Err = now(ctx)
		}
	}
	return out
}

func (r *reader) Refresh() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked++
	if r.again != nil && len(r.answers) == 0 { // several before a read are one
		r.answers <- r.again()
	}
}

// preparer takes a while to answer, as long as wait says.
type preparer struct {
	*changes.Preparer
	wait func() time.Duration
}

func (p preparer) Text(ctx context.Context, f changes.File) (*changes.Text, error) {
	time.Sleep(p.wait())
	return p.Preparer.Text(ctx, f)
}

// Colors gives none: finding them is tested where it is done.
func (p preparer) Colors(ctx context.Context, _ changes.File) (*changes.Colors, error) {
	time.Sleep(p.wait())
	return nil, context.Cause(ctx)
}

// Code gives none either: what finds them starts a clock of its own, which a
// bubble does not end with.
func (p preparer) Code(ctx context.Context, _ *changes.Markdown) (*changes.Code, error) {
	time.Sleep(p.wait())
	return nil, context.Cause(ctx)
}

type store struct {
	mu            sync.Mutex
	columns, rows int
	fail          bool
}

func (s *store) SaveListWidth(n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("no room")
	}
	s.columns = n
	return nil
}

func (s *store) SaveListHeight(n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = n
	return nil
}

// notes are the comments in a real file, which a test can make fail or slow.
type notes struct {
	*comment.Store
	other *comment.Store // the same file, as another rexiew has it

	mu    sync.Mutex
	err   error
	wait  time.Duration
	saves int
	most  int // how many saves there were at one time
	now   int
	clean []time.Time // when Clean was called
}

func (n *notes) Clean(ctx context.Context, now time.Time) error {
	n.mu.Lock()
	n.clean = append(n.clean, time.Now())
	n.mu.Unlock()
	return n.Store.Clean(ctx, now)
}

func (n *notes) Save(ctx context.Context, c comment.Changes) (comment.Result, error) {
	n.mu.Lock()
	n.saves++
	n.now++
	n.most = max(n.most, n.now)
	wait, err := n.wait, n.err
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		n.now--
		n.mu.Unlock()
	}()
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return comment.Result{}, context.Cause(ctx)
	}
	if err != nil {
		return comment.Result{}, err
	}
	return n.Store.Save(ctx, c)
}

// tree is the files of the working tree that did not change, by path.
type tree struct {
	mu    sync.Mutex
	files map[string]string
	skip  func(path, text string) git.Skip // or nil when all are read
}

func (t *tree) ReadFile(path string) (git.Content, git.Skip, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.files[path]
	if !ok {
		return git.Content{}, git.NotSkipped, fs.ErrNotExist
	}
	if t.skip != nil {
		if skip := t.skip(path, s); skip != git.NotSkipped {
			return git.Content{}, skip, nil
		}
	}
	return git.Content{Text: s}, git.NotSkipped, nil
}

// world runs a model as Bubble Tea does, in the bubble of synctest: its time
// passes only when the test lets it.
type world struct {
	t     *testing.T
	m     *model
	msgs  chan tea.Msg
	read  *reader
	store *store
	notes *notes
	// record is the file of the comments that were sent.
	record *notes
	tree   *tree
	refs   *refs
	rex    *session
	disk   *disk
	turns  *told
	desk   *desktop
	hub    *hub
	shelf  *shelf
	conf   *conf
	quit   bool
	// copied is what went to the clipboard.
	copied []string
	wait   time.Duration // of the preparer
	rnd    *rand.Rand    // when set, the waits are random
	// guard is called before each message, and what it gives after it.
	guard func(tea.Msg) func()
}

// in runs f with a screen of w by h, inside a bubble. The changes are not read
// yet.
func in(t *testing.T, w, h int, change func(*Options), f func(w *world)) {
	synctest.Test(t, func(t *testing.T) {
		x := newWorld(t, w, h, change)
		// All that was started has to end within the bubble, the timers too.
		defer time.Sleep(time.Minute)
		defer x.m.jobs.stop()
		f(x)
	})
}

func newWorld(t *testing.T, w, h int, change func(*Options)) *world {
	dir := t.TempDir()
	x := &world{t: t, msgs: make(chan tea.Msg, 1000), read: &reader{answers: make(chan changes.Update, 100), wake: make(chan struct{}, 1)}, store: &store{},
		notes: &notes{Store: comment.Open(dir, "/shop"), other: comment.Open(dir, "/shop")}, record: &notes{Store: comment.OpenSent(dir, "/shop", time.Now), other: comment.OpenSent(dir, "/shop", time.Now)}, tree: &tree{files: map[string]string{}}, refs: newRefs(), rex: newSession(claude), desk: &desktop{}, turns: &told{make(chan lastturn.Update, 100)}}
	x.turns.updates <- lastturn.Update{Here: lastturn.Somebody}
	x.hub = newHub(func() time.Duration { return x.waits() })
	x.shelf = newShelf(t, filepath.Join(dir, "releases"), func() time.Duration { return x.waits() })
	x.shelf.notes = someNotes(t)
	x.disk = newDisk(func() time.Duration { return x.waits() })
	o := Options{Settings: config.Default(), Version: "v0.1.0", Store: x.store, Changes: x.read, Refs: x.refs, Comments: x.notes, Sent: x.record, Worktree: x.tree, Search: &finder{tree: x.tree}, Editor: x.desk, Root: "/shop", Agents: x.rex, Log: slog.New(slog.DiscardHandler), Out: io.Discard,
		Files:    preparer{changes.NewPreparer(highlight.New(), slog.New(slog.DiscardHandler)), func() time.Duration { return x.waits() }},
		AllFiles: x.disk, Turns: x.turns, PRs: x.hub, Browser: x.hub, Releases: x.shelf, HowToUpdate: text.Const("update with Nix")}
	if change != nil {
		change(&o)
	}
	x.conf = newConf(t, o.Settings, func() time.Duration { return x.waits() })
	o.Config, o.ConfigPath = x.conf, "~/config.toml"
	m, err := newModel(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	x.m = m
	x.run(m.Init())
	x.send(tea.WindowSizeMsg{Width: w, Height: h})
	return x
}

// waits is how long the next thing takes that is prepared or read.
func (w *world) waits() time.Duration {
	if w.rnd == nil {
		return w.wait
	}
	w.read.mu.Lock()
	defer w.read.mu.Unlock()
	return time.Duration(w.rnd.IntN(400)) * time.Millisecond
}

func (w *world) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		if s := reflect.ValueOf(msg); fmt.Sprintf("%T", msg) == "tea.sequenceMsg" {
			for i := range s.Len() {
				if c, ok := reflect.TypeAssert[tea.Cmd](s.Index(i)); ok {
					if msg := c(); msg != nil {
						w.msgs <- msg
					}
				}
			}
			return
		}
		switch msg := msg.(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				w.run(c)
			}
		default:
			w.msgs <- msg
		}
	}()
}

// send gives the model a message, and then all that comes of it without time
// passing.
func (w *world) send(msgs ...tea.Msg) {
	w.t.Helper()
	for _, msg := range msgs {
		w.take(msg)
		w.settle()
	}
}

func (w *world) settle() {
	w.t.Helper()
	for {
		synctest.Wait()
		select {
		case msg := <-w.msgs:
			w.take(msg)
		default:
			return
		}
	}
}

func (w *world) take(msg tea.Msg) {
	w.t.Helper()
	if _, ok := msg.(tea.QuitMsg); ok {
		w.quit = true
		return
	}
	if fmt.Sprintf("%T", msg) == "tea.execMsg" {
		w.desk.taken++
		w.run(func() tea.Msg { return w.desk.back() })
		return
	}
	if fmt.Sprintf("%T", msg) == "tea.setClipboardMsg" {
		w.copied = append(w.copied, fmt.Sprint(msg))
		return
	}
	after := func() {}
	if w.guard != nil {
		after = w.guard(msg)
	}
	_, cmd := w.m.Update(msg)
	w.run(cmd)
	after()
	w.check()
}

// pass lets time go by.
func (w *world) pass(d time.Duration) {
	w.t.Helper()
	time.Sleep(d)
	w.settle()
}

// check fails when the screen is not exactly as large as the terminal, a comment
// is on other lines than it was written on, or one is written where nobody sees it.
func (w *world) check() {
	w.t.Helper()
	for _, s := range w.m.sheets() {
		if _, ok := s.diff.Writing(); ok && s != w.m.sheet {
			w.t.Fatalf("a comment is written on %s, which is not on the screen", s.shown.Path)
		}
	}
	w.checkStack()
	for _, on := range w.m.desk.sheets() {
		w.checkComments(on)
	}
	p := w.m.screen()
	if len(p.lines) != w.m.height {
		w.t.Fatalf("%d rows on a screen of %dx%d", len(p.lines), w.m.width, w.m.height)
	}
	for y, l := range p.lines {
		if n := w.m.pen.Line(l.Runs()...).Width(); n != w.m.width || l.Width() != w.m.width {
			w.t.Fatalf("row %d is %d cells wide and says %d, on a screen of %dx%d:\n%s", y, n, l.Width(), w.m.width, w.m.height, l.Plain())
		}
	}
}

// files has the reader tell of these files.
func (w *world) files(files ...changes.File) {
	w.t.Helper()
	w.now(files...)
	w.whole(files...)
	w.read.answers <- changes.Update{State: &changes.State{Files: files}, Changed: true}
	w.settle()
}

// reads gives these files whenever it is asked.
func reads(files ...changes.File) func(context.Context) ([]git.File, error) {
	out := make([]git.File, len(files))
	for i, f := range files {
		out[i] = f.File
	}
	return func(context.Context) ([]git.File, error) { return out, nil }
}

// now has these files be what a send reads, whatever is on the screen.
func (w *world) now(files ...changes.File) {
	w.read.mu.Lock()
	defer w.read.mu.Unlock()
	w.read.now = reads(files...)
}

// keys presses keys by the names they have in the config file.
func (w *world) keys(names ...string) {
	w.t.Helper()
	for _, n := range names {
		w.send(keyPress(n))
	}
}

func keyPress(name string) tea.KeyPressMsg {
	special := map[string]tea.Key{
		"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "tab": {Code: tea.KeyTab},
		"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift}, "space": {Code: tea.KeySpace, Text: " "},
		"shift+enter": {Code: tea.KeyEnter, Mod: tea.ModShift}, "backspace": {Code: tea.KeyBackspace},
		"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "left": {Code: tea.KeyLeft}, "right": {Code: tea.KeyRight},
		"pgup": {Code: tea.KeyPgUp}, "pgdown": {Code: tea.KeyPgDown},
	}
	if k, ok := special[name]; ok {
		return tea.KeyPressMsg(k)
	}
	if c, ok := strings.CutPrefix(name, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: []rune(c)[0], Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(name)[0], Text: name}
}

func (w *world) text() string { return plain(w.m.screen().lines) }

func plain(lines []draw.Line) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Plain() + "\n")
	}
	return b.String()
}

// want fails unless the screen has all of these.
func (w *world) want(texts ...string) {
	w.t.Helper()
	for _, s := range texts {
		if !strings.Contains(w.text(), s) {
			w.t.Fatalf("no %q on the screen:\n%s", s, w.text())
		}
	}
}

func (w *world) wantNot(texts ...string) {
	w.t.Helper()
	for _, s := range texts {
		if strings.Contains(w.text(), s) {
			w.t.Fatalf("%q is on the screen:\n%s", s, w.text())
		}
	}
}

// at is where s is on the screen.
func (w *world) at(s string) (x, y int) {
	w.t.Helper()
	for y, l := range strings.Split(w.text(), "\n") {
		if before, _, ok := strings.Cut(l, s); ok {
			return len([]rune(before)), y
		}
	}
	w.t.Fatalf("no %q on the screen:\n%s", s, w.text())
	return 0, 0
}

func (w *world) click(x, y int) {
	w.t.Helper()
	w.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func (w *world) clickOn(s string) {
	w.t.Helper()
	x, y := w.at(s)
	w.click(x, y)
}

// cursorLine is the row with the cursor.
func (w *world) cursorLine() string {
	w.t.Helper()
	for l := range strings.Lines(w.text()) {
		if strings.Contains(l, "▎") {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".txt")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the screen is not that of %s; look at it, and run go test -update to take it.\ngot:\n%swant:\n%s", path, got, want)
	}
}

// checkComments fails when a comment on a sheet is on other lines than it was
// written on.
func (w *world) checkComments(s *sheet) {
	w.t.Helper()
	m := w.m
	if !m.current(s) {
		return
	}
	for _, b := range m.boxes(s) {
		i, _ := m.itemOf(b.ID)
		rows := i.Code.Rows
		// Another view may not have the deleted lines, and in their own they
		// are elsewhere once lines came in between.
		if m.seen() != i.Code.View || s.lines.Rows[b.From].New != 0 && !i.Place.New.None() {
			rows = slices.DeleteFunc(slices.Clone(rows), func(r diff.Row) bool { return r.New == 0 })
		}
		if got := s.lines.Rows[b.From].Text; !i.Place.Stale && (len(rows) == 0 || got != rows[0].Text) {
			w.t.Fatalf("a comment on %+v is on %q", rows, got)
		}
	}
}

// checkStack fails when the files one below another do not agree with the rest.
func (w *world) checkStack() {
	w.t.Helper()
	m := w.m
	if !m.inStack() {
		return
	}
	s := m.stack
	if s.files[s.at].on != m.sheet {
		w.t.Fatalf("the cursor is in %s, and the sheet is that of %s", s.files[s.at].file.Path, m.chosen.Path)
	}
	if l, _ := m.list.Shown(); m.chosen.Path != l.Path && m.trip.stage == nowhere {
		w.t.Fatalf("the cursor is in %s, and the list shows %s", m.chosen.Path, l.Path)
	}
	for _, f := range s.files {
		if f.on != nil && (f.on.chosen.Path != f.file.Path || f.read() && f.on.shown.Path != f.file.Path) {
			w.t.Fatalf("below the heading of %s are the lines of %s", f.file.Path, f.on.shown.Path)
		}
	}
	if s.height <= covered {
		return
	}
	if top := s.top(); top < 0 || top > max(s.total()-s.height, 0) {
		w.t.Fatalf("the top is %d of %d rows, %d in sight", top, s.total(), s.height)
	}
	if !m.staysPut() && !m.diff.Choosing() && !s.inSight(s.cursor()) {
		w.t.Fatalf("the cursor is in row %d, on a heading: %v, and %d rows from %d on are in sight", s.cursor(), s.onHead, s.height, s.top())
	}
}
