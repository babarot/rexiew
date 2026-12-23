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
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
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

// reader is a Reader the test gives the answers for.
type reader struct {
	answers chan changes.Update

	mu    sync.Mutex
	asked int
	now   func(context.Context) ([]git.File, error)
}

func (r *reader) Next(ctx context.Context) (changes.Update, error) {
	select {
	case u := <-r.answers:
		return u, nil
	case <-ctx.Done():
		return changes.Update{}, context.Cause(ctx)
	}
}

// Once gives what now says, or what was read last.
func (r *reader) Once(ctx context.Context) ([]git.File, error) {
	r.mu.Lock()
	now := r.now
	r.mu.Unlock()
	if now == nil {
		return nil, nil
	}
	return now(ctx)
}

func (r *reader) Refresh() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked++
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
}

func (t *tree) ReadFile(path string) (git.Content, git.Skip, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.files[path]
	if !ok {
		return git.Content{}, git.NotSkipped, fs.ErrNotExist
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
	tree  *tree
	rex   *session
	quit  bool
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
	x := &world{t: t, msgs: make(chan tea.Msg, 1000), read: &reader{answers: make(chan changes.Update, 100)}, store: &store{},
		notes: &notes{Store: comment.Open(dir, "/shop"), other: comment.Open(dir, "/shop")}, tree: &tree{files: map[string]string{}}, rex: newSession(claude)}
	o := Options{Settings: config.Default(), Version: "v0.1.0", Store: x.store, Changes: x.read, Comments: x.notes, Worktree: x.tree, Root: "/shop", Agents: x.rex, Log: slog.New(slog.DiscardHandler), Out: io.Discard,
		Files: preparer{changes.NewPreparer(highlight.New(), slog.New(slog.DiscardHandler)), func() time.Duration {
			if x.rnd != nil {
				x.read.mu.Lock()
				defer x.read.mu.Unlock()
				return time.Duration(x.rnd.IntN(400)) * time.Millisecond
			}
			return x.wait
		}}}
	if change != nil {
		change(&o)
	}
	m, err := newModel(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	x.m = m
	x.run(m.Init())
	x.send(tea.WindowSizeMsg{Width: w, Height: h})
	return x
}

func (w *world) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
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

// check fails when the screen is not exactly as large as the terminal, or a
// comment is on other lines than it was written on.
func (w *world) check() {
	w.t.Helper()
	if m := w.m; m.current() {
		for _, b := range m.boxes() {
			i, _ := m.set.Get(b.ID)
			if got, want := m.lines.Rows[b.From].Text, i.Code.Rows[0].Text; !b.Stale && got != want {
				w.t.Fatalf("a comment on %q is on %q", want, got)
			}
		}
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
	w.read.answers <- changes.Update{State: &changes.State{Files: files}, Changed: true}
	w.settle()
}

// now has these files be what a send reads, whatever is on the screen.
func (w *world) now(files ...changes.File) {
	w.read.mu.Lock()
	defer w.read.mu.Unlock()
	w.read.now = func(context.Context) ([]git.File, error) {
		out := make([]git.File, len(files))
		for i, f := range files {
			out[i] = f.File
		}
		return out, nil
	}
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
