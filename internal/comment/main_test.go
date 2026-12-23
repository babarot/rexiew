package comment

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/diff"
)

// TestMain runs the test binary as another rexiew when it is asked to: what
// processes do to each other cannot be seen within one.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "child" {
		if err := child(os.Args[2], os.Args[3], os.Args[4:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// child is another rexiew on the worktree /shop.
func child(what, dir string, args []string) error {
	ctx := context.Background()
	st, set := Open(dir, "/shop"), NewSet(time.Now)
	switch what {
	case "add": // <name> <count>: one comment after another, deleting each third
		n, err := strconv.Atoi(args[1])
		if err != nil {
			return err
		}
		for i := range n {
			it := add(set, "cart.go", i+1, fmt.Sprintf("%s %d", args[0], i))
			if err := sync(ctx, set, st); err != nil {
				return err
			}
			if i%3 == 2 {
				set.Delete(it.ID)
				if err := sync(ctx, set, st); err != nil {
					return err
				}
			}
		}
	case "die": // <step>: killed at this step of a write
		st.step = func(name string) error {
			if name == args[0] {
				_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
				select {}
			}
			return nil
		}
		r, err := st.Load(ctx)
		if err != nil {
			return err
		}
		set.Take(r)
		if args[0] == "remove" {
			set.Clear()
		} else {
			add(set, "cart.go", 2, "from the dead")
		}
		return sync(ctx, set, st)
	}
	return nil
}

func sync(ctx context.Context, set *Set, st *Store) error {
	c, _ := set.Unsaved()
	r, err := st.Save(ctx, c)
	if err == nil {
		set.Take(r)
	}
	return err
}

const (
	shopOld = "package cart\n\nfunc a() {\n\tone()\n\ttwo()\n}\n\nfunc b() {\n\tthree()\n}\n"
	shopNew = "package cart\n\nfunc a() {\n\tone(1)\n\ttwo()\n}\n\nfunc b() {\n\tthree()\n\tfour()\n}\n"
)

var (
	uncommitted = View{Scope: Uncommitted}
	branch      = View{Scope: Branch, Base: "main"}
	commits     = View{Scope: Commits, From: "2e8c6a1", To: "5c1a9e2"}
	wholeFiles  = View{Scope: Files}
)

func shop(path string) File { return File{Path: path, Old: Text(shopOld), New: Text(shopNew)} }

func rowsOf(f File) []diff.Row { return diff.Compare(f.Old.Text, f.New.Text).Rows }

// add writes a comment on one line of the new version of shop.
func add(s *Set, path string, line int, text string) Item {
	f := shop(path)
	rows := rowsOf(f)
	for n, r := range rows {
		if r.New == (line-1)%11+1 {
			it, _ := s.Save(Draft{Code: newCode(uncommitted, f, rows[n:n+1])}, text)
			return it
		}
	}
	panic("no such line")
}

// clock is a clock that moves a second each time it is looked at.
func clock() func() time.Time {
	t := time.Date(2026, 12, 23, 9, 0, 0, 5, time.UTC)
	return func() time.Time { t = t.Add(time.Second); return t }
}

func texts(items []Item) string {
	var out []string
	for _, i := range items {
		out = append(out, i.Text)
	}
	return strings.Join(out, "|")
}

type row = diff.Row
