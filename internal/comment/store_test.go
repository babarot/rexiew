package comment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func save(t *testing.T, set *Set, st *Store) Result {
	t.Helper()
	c, _ := set.Unsaved()
	r, err := st.Save(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	set.Take(r)
	return r
}

func load(t *testing.T, st *Store) *Set {
	t.Helper()
	r, err := st.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	set := NewSet(clock())
	set.Take(r)
	return set
}

// start is a rexiew on the worktree /shop, with what is in the file.
func start(t *testing.T, dir string) (*Store, *Set) {
	t.Helper()
	st := Open(dir, "/shop")
	return st, load(t, st)
}

// names are the files in the folder of the comments.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "comments"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	st, set := Open(dir, "/shop"), NewSet(clock())
	if r, err := st.Load(t.Context()); err != nil || r.Len() != 0 || exists(st.dir) {
		t.Fatalf("before the first save: %+v, %v", r, err)
	}
	// Bytes that are no UTF-8, and characters JSON writes in another way.
	f := File{Path: "caf\xe9/<a> & \u2028.txt", From: "b\xff", Old: Text("na\xefve\n<&>\n"), New: Text("na\xefve\r\n<&>\u2028\nz")}
	rows := rowsOf(f)
	set.Save(set.Page(View{Scope: Branch, Base: "b\xfe"}, f, rows).Start(0, len(rows)-1, nil), "why \xe9?\n<b> \"q\"")
	set.Save(set.Page(commits, f, rows).Start(0, 0, nil), "in commits")
	add(set, "cart.go", 1, "one")
	add(set, "cart.go", 2, "two")
	want := set.List(nil)
	save(t, set, st)
	if _, ok := set.Unsaved(); ok {
		t.Error("there is something left to save")
	}
	got := load(t, Open(dir, "/shop")).List(nil)
	if len(got) != len(want) {
		t.Fatalf("%d of %d are back", len(got), len(want))
	}
	for i := range want {
		a, b := got[i], want[i]
		if !a.same(b.Comment) || a.ID != b.ID || a.Place != b.Place {
			t.Errorf("%+v is back as %+v", b, a)
		}
		if a.Code.View != b.Code.View || a.Code.Path != b.Code.Path || a.Code.From != b.Code.From ||
			a.Code.Old != b.Code.Old || a.Code.New != b.Code.New || !slices.Equal(a.Code.Rows, b.Code.Rows) {
			t.Errorf("the code of %q is back as %+v", b.Text, a.Code)
		}
	}
	for path, want := range map[string]os.FileMode{filepath.Join(dir, "comments"): 0o700, st.path(): 0o600} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s has mode %v, %v", path, fi.Mode(), err)
		}
	}
	// The same version is there once, and is dropped with the last comment
	// on it.
	texts := func() int {
		b, err := os.ReadFile(st.path())
		if err != nil {
			t.Fatal(err)
		}
		f, err := decodeFile(b, format)
		if err != nil {
			t.Fatal(err)
		}
		return len(f.Texts)
	}
	if n := texts(); n != 3 {
		t.Errorf("the file has %d versions", n)
	}
	for _, i := range set.List(nil) {
		if i.Code.Path != "cart.go" {
			set.Delete(i.ID)
		}
	}
	save(t, set, st)
	if n := texts(); n != 1 {
		t.Errorf("then it has %d", n)
	}
	// Another worktree has a file of its own.
	if n := load(t, Open(dir, "/other")).Len(); n != 0 {
		t.Errorf("another worktree has %d", n)
	}
	set.Clear()
	save(t, set, st)
	if got := names(t, dir); !slices.Equal(got, []string{lockName}) {
		t.Errorf("with no comment there are %v", got)
	}
	if r := save(t, set, st); r.Len() != 0 {
		t.Errorf("once more there are %d", r.Len())
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// TestTwo has two rexiew on one worktree, each with what it has read.
func TestTwo(t *testing.T) {
	dir := t.TempDir()
	a, as := start(t, dir)
	b, bs := start(t, dir)
	both := func(what, want string) {
		t.Helper()
		// Each brings in what the other did.
		save(t, as, a)
		save(t, bs, b)
		save(t, as, a)
		if x, y := texts(as.List(nil)), texts(bs.List(nil)); x != want || y != want {
			t.Errorf("%s: one has %q and the other %q, want %q", what, x, y, want)
		}
	}
	one, two := add(as, "cart.go", 1, "one"), add(bs, "cart.go", 2, "two")
	both("each adds one", "one|two")

	edit := func(s *Set, id, text string) {
		d, _ := s.Edit(id)
		s.Save(d, text)
	}
	edit(as, one.ID, "ONE")
	bs.Delete(two.ID)
	both("one rewrites and the other deletes", "ONE")

	edit(as, one.ID, "ONE!")
	bs.Delete(one.ID)
	both("deleted by one who has not seen it rewritten", "ONE!")

	bs.Delete(one.ID)
	save(t, bs, b)
	edit(as, one.ID, "again")
	both("rewritten by one who has not seen it deleted", "again")

	// The same lines in both: neither is lost.
	add(as, "cart.go", 3, "a")
	add(bs, "cart.go", 3, "b")
	save(t, as, a)
	save(t, bs, b)
	save(t, as, a)
	if as.Len() != 3 || texts(as.List(nil)) != texts(bs.List(nil)) {
		t.Errorf("on the same lines: %q and %q", texts(as.List(nil)), texts(bs.List(nil)))
	}
}

// TestPlaceStays: what another rexiew did to one comment does not move the
// others.
func TestPlaceStays(t *testing.T) {
	dir := t.TempDir()
	st, set := Open(dir, "/shop"), NewSet(clock())
	it := add(set, "cart.go", 10, "x")
	save(t, set, st)
	follow(t, set, uncommitted, File{Path: "cart.go", New: Text("// y\n" + shopNew)})
	other, others := start(t, dir)
	add(others, "cart.go", 1, "y")
	save(t, others, other)
	r, err := st.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !set.Take(r) {
		t.Error("the new comment needs no following")
	}
	if got, _ := set.Get(it.ID); got.Place.New != (Lines{11, 11}) || got.Code != it.Code {
		t.Errorf("the comment is back at %+v", got.Place)
	}
	if r, err = st.Load(t.Context()); err != nil || set.Take(r) {
		t.Errorf("with nothing new, something is to be followed, %v", err)
	}
}

// TestUnsentCodeIsRead has the lines of an unsent comment read again whenever it
// was rewritten elsewhere, so that it is followed anew. Only one that was sent
// keeps them, as it does when a reply comes in.
func TestUnsentCodeIsRead(t *testing.T) {
	dir := t.TempDir()
	st, set := start(t, dir)
	it := add(set, "cart.go", 5, "two")
	before := save(t, set, st).comments[0]

	other := Open(dir, "/shop")
	theirs := load(t, other)
	d, _ := theirs.Edit(it.ID)
	theirs.Save(d, "another text")
	save(t, theirs, other)

	r, err := st.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if after := r.comments[0]; after.Text != "another text" || after.Code == before.Code || !after.Code.equal(before.Code) {
		t.Errorf("got %q, with the Code of before: %t", after.Text, after.Code == before.Code)
	}
}

// TestChangesDuringSave has the user go on while a save runs.
func TestChangesDuringSave(t *testing.T) {
	dir := t.TempDir()
	st, set := Open(dir, "/shop"), NewSet(clock())
	it := add(set, "cart.go", 1, "one")
	c, _ := set.Unsaved()
	first, err := st.Save(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	d, _ := set.Edit(it.ID)
	set.Save(d, "uno")
	add(set, "cart.go", 2, "two")
	set.Take(first)
	if got := texts(set.List(nil)); got != "uno|two" {
		t.Errorf("after the first save there is %q", got)
	}
	c, ok := set.Unsaved()
	if !ok || len(c.byID) != 2 {
		t.Errorf("still to save are %d", len(c.byID))
	}
	second, err := st.Save(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}

	// Another one sends it all, which this Store sees before the Set has taken
	// in the second save. The later answer comes first.
	other, others := start(t, dir)
	others.Clear()
	save(t, others, other)
	third, err := st.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	set.Take(third)
	if set.Len() != 2 {
		t.Error("what may not be saved yet is gone")
	}
	// A save at the end gives the same changes once more.
	c, _ = set.Unsaved()
	if r, err := st.Save(t.Context(), c); err != nil || r.Len() != 0 {
		t.Errorf("comments that were sent are back: %d, %v", r.Len(), err)
	}
	set.Take(second)
	if _, ok := set.Unsaved(); set.Len() != 0 || ok {
		t.Errorf("in the end there is %q", texts(set.List(nil)))
	}
}

func TestBrokenFile(t *testing.T) {
	good := func() []byte {
		dir := t.TempDir()
		set := NewSet(clock())
		add(set, "cart.go", 1, "SECRET")
		st := Open(dir, "/shop")
		save(t, set, st)
		b, err := os.ReadFile(st.path())
		if err != nil {
			t.Fatal(err)
		}
		return b
	}()
	object := func(v any) map[string]any {
		if list, ok := v.([]any); ok { // the first of a list
			v = list[0]
		}
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("%v is no object", v)
		}
		return m
	}
	edit := func(change func(doc, comment map[string]any)) []byte {
		var doc map[string]any
		if err := json.Unmarshal(good, &doc); err != nil {
			t.Fatal(err)
		}
		change(doc, object(doc["comments"]))
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for name, src := range map[string][]byte{
		"empty":         {},
		"cut off":       good[:len(good)/2],
		"zeros":         make([]byte, 100),
		"no object":     []byte("[1]"),
		"null":          []byte("null"),
		"no format":     []byte("{}"),
		"another form":  []byte(`{"format": 1, "comments": {"SECRET": 1}}`),
		"no ID":         edit(func(_, c map[string]any) { delete(c, "id") }),
		"no rows":       edit(func(_, c map[string]any) { c["rows"] = nil }),
		"a bad row":     edit(func(_, c map[string]any) { object(c["rows"])["new"] = -1 }),
		"a bad mark":    edit(func(_, c map[string]any) { object(c["rows"])["mark"] = "SECRET" }),
		"line too far":  edit(func(_, c map[string]any) { object(c["rows"])["new"] = 100 }),
		"a bad time":    edit(func(_, c map[string]any) { c["created"] = "SECRET" }),
		"no version":    edit(func(d, _ map[string]any) { d["texts"] = nil }),
		"wrong version": edit(func(d, c map[string]any) { object(d["texts"])[fmt.Sprint(c["new_text"])] = "SECRET" }),
		"same ID twice": edit(func(d, c map[string]any) { d["comments"] = []any{c, c} }),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			st := Open(dir, "/shop")
			write(t, st.path(), src)
			r, err := st.Load(t.Context())
			if err != nil || r.Len() != 0 || r.Bad != st.path()+".bad" {
				t.Fatalf("it reads as %+v, %v", r, err)
			}
			if b, err := os.ReadFile(r.Bad); err != nil || !bytes.Equal(b, src) {
				t.Errorf("it was kept as %q, %v", b, err)
			}
			if _, _, err := func() (*document, stamp, error) { write(t, st.path(), src); return st.read() }(); err == nil || strings.Contains(err.Error(), "SECRET") {
				t.Errorf("the error is %v", err)
			}
			// The next one does not take the place of the first.
			set := NewSet(clock())
			set.Take(r)
			add(set, "cart.go", 2, "new")
			if r := save(t, set, st); r.Bad != st.path()+".bad.2" || r.Len() != 1 {
				t.Errorf("the second time it is %+v", r)
			}
			if r, err := st.Load(t.Context()); err != nil || r.Bad != "" || r.Len() != 1 {
				t.Errorf("then it is %+v, %v", r, err)
			}
		})
	}
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestBrokenWhileOpen: what two rexiew have on the screen is not lost with the
// file.
func TestBrokenWhileOpen(t *testing.T) {
	for _, failing := range []bool{false, true} {
		dir := t.TempDir()
		a, b := Open(dir, "/shop"), Open(dir, "/shop")
		as := NewSet(clock())
		add(as, "cart.go", 1, "one")
		add(as, "cart.go", 2, "two")
		save(t, as, a)
		bs := load(t, b)
		write(t, a.path(), []byte("{"))
		add(as, "cart.go", 3, "three")
		if failing { // put aside, but then not written
			a.step = func(name string) error {
				if name == "create" {
					return syscall.ENOSPC
				}
				return nil
			}
			c, _ := as.Unsaved()
			r, err := a.Save(t.Context(), c)
			if !errors.Is(err, syscall.ENOSPC) || r.Bad == "" {
				t.Errorf("the disk is full: %+v, %v", r, err)
			}
			as.Take(r)
			if c, _ := as.Unsaved(); len(c.byID) != 3 {
				t.Errorf("%d comments are to be saved again, want all 3", len(c.byID))
			}
			a.step = func(string) error { return nil }
		}
		save(t, as, a)
		save(t, bs, b) // sees a file without them
		if n := bs.Len(); n != 3 {
			t.Errorf("the other has %q", texts(bs.List(nil)))
		}
		for range 2 {
			save(t, as, a)
			save(t, bs, b)
		}
		for _, s := range []*Set{as, bs, load(t, Open(dir, "/shop"))} {
			if got := texts(s.List(nil)); got != "one|two|three" {
				t.Errorf("failing %v: there is %q", failing, got)
			}
		}
	}
}

func TestNewerFile(t *testing.T) {
	for name, src := range map[string]string{
		"the same parts": `{"format": 3, "worktree": "/shop", "comments": [], "texts": {}}`,
		"others":         `{"format": 9, "worktree": 3, "comments": {"a": 1}, "texts": [1.50]}`,
	} {
		dir := t.TempDir()
		st, set := Open(dir, "/shop"), NewSet(clock())
		add(set, "cart.go", 1, "one")
		save(t, set, st)
		write(t, st.path(), []byte(src)) // it was started while this one runs
		add(set, "cart.go", 2, "two")
		c, _ := set.Unsaved()
		_, serr := st.Save(t.Context(), c)
		_, lerr := st.Load(t.Context())
		if !errors.Is(serr, ErrNewer) || !errors.Is(lerr, ErrNewer) {
			t.Errorf("%s: %v and %v", name, serr, lerr)
		}
		if set.Len() != 2 {
			t.Errorf("%s: the comments are gone", name)
		}
		if b, err := os.ReadFile(st.path()); err != nil || string(b) != src {
			t.Errorf("%s: the file has %q, %v", name, b, err)
		}
		if got := names(t, dir); len(got) != 2 {
			t.Errorf("%s: there are %v", name, got)
		}
	}
}

func TestCannotWrite(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes it")
	}
	dir := t.TempDir()
	st, set := Open(dir, "/shop"), NewSet(clock())
	add(set, "cart.go", 1, "one")
	save(t, set, st)
	folder := filepath.Dir(st.path())
	chmod := func(path string, mode os.FileMode) {
		t.Helper()
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	chmod(folder, 0o500)
	add(set, "cart.go", 2, "SECRET")
	c, _ := set.Unsaved()
	if _, err := st.Save(t.Context(), c); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("the save gives %v", err)
	}
	if got := load(t, Open(dir, "/shop")); got.Len() != 1 || set.Len() != 2 {
		t.Errorf("the file has %d, and the set %d", got.Len(), set.Len())
	}
	chmod(folder, 0o700)
	chmod(st.path(), 0)
	if _, err := st.Save(t.Context(), c); err == nil {
		t.Error("a file that cannot be read was replaced")
	}
	chmod(st.path(), 0o600)
	save(t, set, st) // the same changes, now that it can
	if got := load(t, Open(dir, "/shop")); got.Len() != 2 {
		t.Errorf("then the file has %d", got.Len())
	}

	// Nothing can be made where the folder is to be.
	other := t.TempDir()
	write(t, filepath.Join(other, "comments"), nil)
	if _, err := Open(other, "/shop").Save(t.Context(), c); err == nil {
		t.Error("saved with no folder")
	}
}

func TestPipe(t *testing.T) {
	st := Open(t.TempDir(), "/shop")
	if err := os.MkdirAll(st.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(st.path(), 0o600); err != nil {
		t.Fatal(err)
	}
	set := NewSet(clock())
	add(set, "cart.go", 1, "one")
	c, _ := set.Unsaved()
	if _, err := st.Load(t.Context()); err == nil {
		t.Error("a pipe was read")
	}
	if _, err := st.Save(t.Context(), c); err == nil {
		t.Error("a pipe was replaced")
	}
}

// TestFailedSteps has each step of a write fail, as on a disk that is full.
func TestFailedSteps(t *testing.T) {
	for _, step := range []string{"create", "write", "sync", "rename", "remove"} {
		dir := t.TempDir()
		st, set := Open(dir, "/shop"), NewSet(clock())
		it := add(set, "cart.go", 1, "one")
		save(t, set, st)
		st.step = func(name string) error {
			if name == step {
				return syscall.ENOSPC
			}
			return nil
		}
		if step == "remove" {
			set.Delete(it.ID)
		} else {
			add(set, "cart.go", 2, "two")
		}
		c, _ := set.Unsaved()
		if _, err := st.Save(t.Context(), c); !errors.Is(err, syscall.ENOSPC) {
			t.Errorf("%s: %v", step, err)
		}
		if got := load(t, Open(dir, "/shop")); texts(got.List(nil)) != "one" {
			t.Errorf("%s: the file has %q", step, texts(got.List(nil)))
		}
		if got := names(t, dir); len(got) != 2 {
			t.Errorf("%s: left are %v", step, got)
		}
		st.step = func(string) error { return nil }
		save(t, set, st)
		if got := load(t, Open(dir, "/shop")); texts(got.List(nil)) != texts(set.List(nil)) {
			t.Errorf("%s: the next save has %q", step, texts(got.List(nil)))
		}
	}
}

func run(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.CommandContext(t.Context(), self, append([]string{"child"}, args...)...)
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	return c
}

// TestKilled has another rexiew killed at each step of a write.
func TestKilled(t *testing.T) {
	for step, want := range map[string]string{
		"create": "one", "write": "one", "sync": "one", "rename": "one", "remove": "one",
		"done": "one|from the dead",
	} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			st, set := Open(dir, "/shop"), NewSet(clock())
			add(set, "cart.go", 1, "one")
			save(t, set, st)
			err := run(t, "die", dir, step).Wait()
			if e, ok := errors.AsType[*exec.ExitError](err); !ok || e.Success() {
				t.Fatalf("it was not killed: %v", err)
			}
			if got := texts(load(t, Open(dir, "/shop")).List(nil)); got != want {
				t.Errorf("the file has %q, want %q", got, want)
			}
			// The lock is free, and what was left is swept up.
			start := time.Now()
			save(t, set, st)
			if d := time.Since(start); d > lockWait/2 {
				t.Errorf("the next save took %v", d)
			}
			if got := names(t, dir); len(got) != 2 {
				t.Errorf("left are %v", got)
			}
			if got := texts(set.List(nil)); got != want {
				t.Errorf("then there is %q, want %q", got, want)
			}
		})
	}
}

// TestManyProcesses has several rexiew add and delete at once, while this one
// reads.
func TestManyProcesses(t *testing.T) {
	const processes, each = 6, 6
	dir := t.TempDir()
	var all []*exec.Cmd
	for i := range processes {
		all = append(all, run(t, "add", dir, fmt.Sprint("p", i), fmt.Sprint(each)))
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		st := Open(dir, "/shop")
		for ctx.Err() == nil {
			if r, err := st.Load(t.Context()); err != nil || r.Bad != "" {
				t.Errorf("a reader found %+v, %v", r, err)
				return
			}
		}
	}()
	for _, c := range all {
		if err := c.Wait(); err != nil {
			t.Error(err)
		}
	}
	stop()
	<-done
	got := map[string]bool{}
	for _, i := range load(t, Open(dir, "/shop")).List(nil) {
		got[i.Text] = true
	}
	want := map[string]bool{}
	for p := range processes {
		for i := range each {
			if i%3 != 2 {
				want[fmt.Sprintf("p%d %d", p, i)] = true
			}
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("there are %d comments, want %d: %v", len(got), len(want), got)
	}
	if got := names(t, dir); len(got) != 2 {
		t.Errorf("left are %v", got)
	}
}

func TestLockIsHeld(t *testing.T) {
	dir := t.TempDir()
	st, set := Open(dir, "/shop"), NewSet(clock())
	add(set, "cart.go", 1, "one")
	unlock, err := lock(t.Context(), st.dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	c, _ := set.Unsaved()
	if _, err := st.Save(ctx, c); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("with the lock taken, a save gives %v", err)
	}
	if _, err := st.Load(t.Context()); err != nil {
		t.Errorf("a load gives %v", err)
	}
	time.AfterFunc(30*time.Millisecond, unlock)
	save(t, set, st)
}

func TestNext(t *testing.T) {
	dir := t.TempDir()
	st, set := Open(dir, "/shop"), NewSet(clock())
	st.every = 2 * time.Millisecond
	next := func(what string, want int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		r, err := st.Next(ctx)
		if err != nil || r.Len() != want {
			t.Fatalf("%s: %d comments, %v; want %d", what, r.Len(), err, want)
		}
		set.Take(r)
	}
	quiet := func(what string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		defer cancel()
		if r, err := st.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: %+v, %v", what, r, err)
		}
	}
	next("the first time", 0)
	quiet("nothing happened")
	add(set, "cart.go", 1, "one")
	save(t, set, st)
	quiet("it wrote itself")

	other, others := start(t, dir)
	add(others, "cart.go", 2, "two")
	save(t, others, other)
	next("another added one", 2)
	others.Clear()
	save(t, others, other)
	next("another sent all", 0)

	write(t, st.path(), []byte(`{"format": 3}`))
	if _, err := st.Next(t.Context()); !errors.Is(err, ErrNewer) {
		t.Errorf("a newer one gives %v", err)
	}
	quiet("told of the newer one")
	add(set, "cart.go", 1, "one")
	if err := os.Remove(st.path()); err != nil {
		t.Fatal(err)
	}
	next("the newer one is gone", 0)
	save(t, set, st)
	write(t, st.path(), []byte("broken"))
	next("it broke", 0)
	if c, ok := set.Unsaved(); !ok || len(c.byID) != 1 || set.Len() != 1 {
		t.Errorf("then %d are to be saved again", len(c.byID))
	}
}

func TestClean(t *testing.T) {
	dir, there := t.TempDir(), t.TempDir()
	now := time.Now()
	aged := func(worktree string, days int, src string) string {
		st := Open(dir, worktree)
		set := NewSet(clock())
		add(set, "cart.go", 1, "one")
		save(t, set, st)
		if src != "" {
			write(t, st.path(), []byte(src))
		}
		at := now.Add(-time.Duration(days) * 24 * time.Hour)
		if err := os.Chtimes(st.path(), at, at); err != nil {
			t.Fatal(err)
		}
		return st.name
	}
	gone := filepath.Join(there, "gone")
	keep := []string{
		lockName,
		aged(there, 90, ""),
		aged(gone+"1", 29, ""),
		aged(gone+"2", 90, `{"format": 3, "worktree": "`+gone+`2"}`),
		aged(gone+"3", 90, "broken"),
		aged(gone+"4", 90, ""), // the one that is open
	}
	drop := aged(gone+"5", 31, "")
	// What was sent goes and stays by the same rule, in the form it has.
	for n, days := range map[string]int{"6": 31, "7": 29} {
		set := NewSet(clock())
		add(set, "cart.go", 1, "one")
		sent, _ := sendAll(t, set, "s1", now, shop("cart.go"))
		st := OpenSent(dir, gone+n, func() time.Time { return now })
		save(t, sent, st)
		at := now.Add(-time.Duration(days) * 24 * time.Hour)
		if err := os.Chtimes(st.path(), at, at); err != nil {
			t.Fatal(err)
		}
		if days < 30 {
			keep = append(keep, st.name)
		}
	}
	st := Open(dir, gone+"4")
	if err := st.Clean(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	slices.Sort(keep)
	if got := names(t, dir); !slices.Equal(got, keep) {
		t.Errorf("left are %v, want %v without %s", got, keep, drop)
	}
	if err := Open(t.TempDir(), "/shop").Clean(t.Context(), now); err != nil {
		t.Errorf("with no folder: %v", err)
	}
}

func BenchmarkSave(b *testing.B) {
	from, _ := big(50_000)
	f := File{Path: "a.go", New: Text(from)}
	for _, n := range []int{1, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			set, st := manyOn(n, f), Open(b.TempDir(), "/shop")
			if err := sync(b.Context(), set, st); err != nil {
				b.Fatal(err)
			}
			id := set.List(nil)[0].ID
			i := 0
			for b.Loop() {
				i++
				d, _ := set.Edit(id)
				set.Save(d, fmt.Sprint(i))
				if err := sync(b.Context(), set, st); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprint("load ", n), func(b *testing.B) {
			set, dir := manyOn(n, f), b.TempDir()
			if err := sync(b.Context(), set, Open(dir, "/shop")); err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				if _, err := Open(dir, "/shop").Load(b.Context()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
