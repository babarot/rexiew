package tui

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
)

// withDrafts is a world that keeps what is written, as on Windows. killed gives the
// comments there would be had the program been killed right now.
func withDrafts(t *testing.T, f func(w *world, killed func() []string)) {
	t.Helper()
	dir := t.TempDir()
	in(t, 170, 40, func(o *Options) {
		n, ok := o.Comments.(*notes)
		if !ok {
			t.Fatal("other comments")
		}
		n.Store, n.other = comment.Open(dir, "/shop"), comment.Open(dir, "/shop")
		o.Drafts = n.Drafts(comment.OpenSent(dir, "/shop", time.Now))
	}, func(w *world) {
		w.files(shop()...)
		f(w, func() []string {
			t.Helper()
			synctest.Wait()
			left := t.TempDir()
			if err := os.CopyFS(left, os.DirFS(dir)); err != nil {
				t.Fatal(err)
			}
			st := comment.Open(left, "/shop")
			defer st.Drafts(comment.OpenSent(left, "/shop", time.Now)).Close()
			r, err := st.Load(w.t.Context())
			if err != nil {
				t.Fatal(err)
			}
			set := comment.NewSet(time.Now)
			set.Take(r)
			var out []string
			for _, i := range set.List(nil) {
				out = append(out, i.Text)
			}
			slices.Sort(out)
			return out
		})
	})
}

func TestDrafts(t *testing.T) {
	t.Parallel()
	withDrafts(t, func(w *world, killed func() []string) {
		want := func(texts ...string) {
			t.Helper()
			if got := killed(); !slices.Equal(got, texts) {
				t.Errorf("killed now leaves %q, want %q", got, texts)
			}
		}
		w.keys("c")
		want()
		w.types("why")
		want("why")
		w.types(" so?")
		want("why so?")
		w.keys("esc") // dropped by the user
		want()

		w.keys("c")
		w.types("one")
		w.keys("enter")
		want("one")
		w.wantKept("one")

		w.keys("c") // rewritten
		w.types("!")
		want("one!")
		w.wantKept("one")
		w.keys("esc")
		want("one")

		// One is being written while another cannot be saved yet.
		w.fail(errors.New("the disk is full"))
		w.toLine("SKU ==")
		w.keys("c")
		w.types("two")
		w.keys("enter")
		w.toLine("sum := 0")
		w.keys("c")
		w.types("three")
		want("one", "three", "two")
		w.fail(nil)
		if err, _ := w.m.finish(context.Background(), io.Discard); err != nil {
			t.Error(err)
		}
		want("one", "three", "two")
		w.wantKept("one", "three", "two")
	})
	// What cannot be saved at the end is there the next time.
	withDrafts(t, func(w *world, killed func() []string) {
		w.keys("c")
		w.types("one")
		w.fail(errors.New("the disk is full"))
		if err, _ := w.m.finish(context.Background(), io.Discard); err == nil {
			t.Error("it was saved")
		}
		if got := killed(); !slices.Equal(got, []string{"one"}) {
			t.Errorf("there is %q", got)
		}
	})
}

// fail has every save fail with err from now on.
func (w *world) fail(err error) {
	w.notes.mu.Lock()
	defer w.notes.mu.Unlock()
	w.notes.err = err
}

type badDrafts struct{ tries atomic.Int32 }

func (d *badDrafts) Keep(int, comment.Changes) error { d.tries.Add(1); return errors.New("no room") }
func (d *badDrafts) Close()                          {}

// TestNoDrafts tells when what is written cannot be kept, and saves it all the
// same.
func TestNoDrafts(t *testing.T) {
	t.Parallel()
	d := &badDrafts{}
	in(t, 170, 40, func(o *Options) { o.Drafts = d }, func(w *world) {
		w.files(shop()...)
		w.keys("c")
		w.types("a")
		synctest.Wait()
		w.want("save your comment before you close this pane")
		if before := d.tries.Load(); before != 1 {
			t.Errorf("%d tries at once", before)
		}
		w.pass(saveRetry + time.Second)
		if after := d.tries.Load(); after != 2 {
			t.Errorf("%d tries after a while", after)
		}
		w.send(tea.PasteMsg{Content: strings.Repeat("b", 3)})
		w.keys("enter")
		w.wantKept("abbb")
	})
}
