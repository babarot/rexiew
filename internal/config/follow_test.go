package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/babarot/rexiew/internal/tui/keymap"
)

func TestFollow(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		follower, f := Follow(at(FileName))
		if !f.Missing {
			t.Errorf("at first it is %+v", f)
		}
		// quiet checks that nothing is told for a while.
		quiet := func(why string) {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if f, err := follower.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s, and it is told of: %+v, %v", why, f, err)
			}
		}
		next := func(scrolloff, errs int) File {
			t.Helper()
			start := time.Now()
			f, err := follower.Next(t.Context())
			if err != nil || f.Settings.Diff.ScrollOff != scrolloff || f.Problems.Errors() != errs {
				t.Errorf("now it is %+v, %v, want scrolloff %d and %d errors", f, err, scrolloff, errs)
			}
			if took := time.Since(start); took > 4*time.Second {
				t.Errorf("it took %v", took)
			}
			return f
		}
		quiet("there is no file")

		write(t, at(FileName), "diff.scrolloff = 5")
		next(5, 0)
		write(t, at(FileName), "diff.scrolloff = 6") // as large, and maybe as old
		next(6, 0)
		write(t, at("new"), "diff.scrolloff = 7")
		must(os.Rename(at("new"), at(FileName)))
		next(7, 0)
		write(t, at("new"), "diff.scrolloff = 7")
		must(os.Rename(at("new"), at(FileName)))
		quiet("the same was written again")

		// A mistake keeps what was there before.
		write(t, at(FileName), "diff.scrolloff = \"8\"")
		next(7, 1)
		write(t, at(FileName), "diff.scrolloff = ")
		if f := next(7, 1); !strings.Contains(f.Problems[0].Reason, "so the settings from before are used") {
			t.Errorf("the problem is %v", f.Problems)
		}
		write(t, at(FileName), "diff.scrolloff = 8")
		next(8, 0)

		// As Nix does it: files that are as old as each other, and a link that
		// is taken away and made again.
		for _, n := range []string{"1", "2"} {
			write(t, at("store"+n), "diff.scrolloff = "+n)
			must(os.Chtimes(at("store"+n), time.Unix(1, 0), time.Unix(1, 0)))
		}
		must(os.Remove(at(FileName)), os.Symlink(at("store1"), at(FileName)))
		next(1, 0)
		time.AfterFunc(1500*time.Millisecond, func() { _ = os.Remove(at(FileName)) })
		time.AfterFunc(2500*time.Millisecond, func() { _ = os.Symlink(at("store2"), at(FileName)) })
		next(2, 0)
		must(os.Remove(at("store2")))
		if f := next(2, 1); !strings.HasSuffix(f.Problems[0].Reason, "it is a link to a file that is not there") {
			t.Errorf("the problem is %v", f.Problems)
		}

		// A file is empty for a moment while an editor writes it.
		must(os.Remove(at(FileName)))
		write(t, at(FileName), "")
		time.AfterFunc(1200*time.Millisecond, func() { write(t, at(FileName), "diff.scr") })
		time.AfterFunc(1250*time.Millisecond, func() { write(t, at(FileName), "diff.scrolloff = 9") })
		next(9, 0)

		must(os.Remove(at(FileName)))
		if f := next(3, 0); !f.Missing {
			t.Errorf("without the file it is %+v", f)
		}

		// What Save writes comes back this way.
		if err := Save(t.Context(), at(FileName), []Change{{"diff.scrolloff", 4}}); err != nil {
			t.Error(err)
		}
		next(4, 0)

		ctx, cancel := context.WithCancelCause(t.Context())
		stop := errors.New("stop")
		cancel(stop)
		if _, err := follower.Next(ctx); !errors.Is(err, stop) {
			t.Errorf("the error is %v", err)
		}
	})
}

// A mistake keeps only what it is about, also one that was there from the start.
func TestFollowWithMistakes(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	const wrong = "diff.nonsense = 1\ndiff.scrolloff = \"x\"\n"
	write(t, path, wrong+"diff.view = \"split\"\nkeys.send = [\"x\"]\nkeys.copy = 1\nfile_list.width = 20\n")
	synctest.Test(t, func(t *testing.T) {
		follower, _ := Follow(path)
		for _, step := range []struct{ name, src, want string }{
			{"another setting is changed", "diff.view = \"split\"\ndiff.wrap = false\nkeys.send = [\"x\"]\nkeys.copy = 1\nfile_list.width = 20\n", "split false 3 20 x y r"},
			{"right ones become wrong", "diff.view = \"spl\"\ndiff.wrap = true\nkeys.send = 1\nkeys.refresh = [\"R\"]\nfile_list.width = 2\n", "split true 3 20 x y R"},
			{"a table becomes something else", "file_list = 1\nkeys = 1\n", "unified true 3 20 x y R"},
			{"a key from before is given away", "keys.send = 1\nkeys.copy = [\"x\"]\n", "unified true 3 0 s x r"},
			{"all is taken out", "", "unified true 3 0 s y r"},
			{"a key that one of later has by itself", "keys.send = [\"x\"]\n", "unified true 3 0 x y r"},
			{"and it becomes wrong", "keys.send = 1\n", "unified true 3 0 x y r"},
		} {
			write(t, path, wrong+step.src)
			f, err := follower.Next(t.Context())
			s := f.Settings
			got := fmt.Sprint(s.Diff.View, " ", s.Diff.Wrap, s.Diff.ScrollOff, s.FileList.Width)
			for _, a := range []keymap.Action{keymap.Send, keymap.Copy, keymap.Refresh} {
				got += " " + strings.Join(s.Keys.Bound(a), ",")
			}
			if err != nil || got != step.want || f.Problems.Errors() < 2 {
				t.Errorf("%s: got %s, want %s; %v, %v", step.name, got, step.want, f.Problems, err)
			}
		}
	})
}

// TestFollowerSaves has what is saved told once, by Save, and what others do to
// the file still told by Next.
func TestFollowerSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	synctest.Test(t, func(t *testing.T) {
		write(t, path, "# mine\ndiff.wrap = false\nkeys.wrap = \"x y\"\n")
		f, first := Follow(path)
		ctx, stop := context.WithCancel(t.Context())
		told := make(chan File, 10)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				file, err := f.Next(ctx)
				if err != nil {
					return
				}
				told <- file
			}
		}()
		time.Sleep(1050 * time.Millisecond)
		got, err := f.Save(ctx, []Change{{"diff.wrap", true}, {"diff.view", ViewSplit}})
		if err != nil || !got.Settings.Diff.Wrap || got.Settings.Diff.View != ViewSplit || got.Problems.Errors() != 1 {
			t.Fatalf("it gives %+v, %v", got, err)
		}
		if s := f.Settings(); s.Diff != got.Settings.Diff {
			t.Errorf("the settings are %+v", s.Diff)
		}
		time.Sleep(5 * time.Second)
		if len(told) > 0 {
			t.Errorf("Next tells of it too: %+v", <-told)
		}
		write(t, path, "diff.wrap = false\n")
		time.Sleep(5 * time.Second)
		if next := <-told; next.Settings.Diff.Wrap || next.Reading <= got.Reading || got.Reading <= first.Reading {
			t.Errorf("then it is reading %d, after %d and %d, with %+v", next.Reading, got.Reading, first.Reading, next.Settings.Diff)
		}

		write(t, path, "diff.wrap = \n")
		if _, err := f.Save(ctx, []Change{{"diff.wrap", true}}); !errors.Is(err, ErrNotTOML) {
			t.Errorf("a file that is no TOML gives %v", err)
		}
		if f.Settings().Diff.Wrap {
			t.Error("what was not saved is told as if it were")
		}
		stop()
		<-done
	})
}

// TestFollowRead reads the file at once, and has Next not tell of it again.
func TestFollowRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	write(t, path, "diff.scrolloff = 5")
	synctest.Test(t, func(t *testing.T) {
		follower, before := Follow(path)
		write(t, path, "diff.scrolloff = 6\ndiff.signs = 1")
		f := follower.Read()
		if f.Settings.Diff.ScrollOff != 6 || f.Problems.Errors() != 1 || f.Reading <= before.Reading {
			t.Errorf("it is %+v", f)
		}
		if again := follower.Read(); again.Settings.Diff.ScrollOff != 6 || again.Problems.Errors() != 1 {
			t.Errorf("read twice it is %+v", again)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if f, err := follower.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("it is told of again: %+v, %v", f, err)
		}
	})
}
