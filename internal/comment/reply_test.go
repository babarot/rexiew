package comment

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	send1 = "K7QM2XRABCDEFGHIJKLMNOPQRS"
	send2 = "Z7QM2XRABCDEFGHIJKLMNOPQRS"
	pane1 = "block:1"
)

// sentTwo has two comments in the file of those that were sent, "two" as number
// 1 and "three" as number 2, and gives the store with a Set of what is there.
func sentTwo(t *testing.T, dir string) (*Store, *Set) {
	t.Helper()
	set := NewSet(clock())
	add(set, "cart.go", 5, "two")
	add(set, "cart.go", 9, "three")
	putSent(t, dir, set, send1)
	return openSent(t, dir, sentAt)
}

func putSent(t *testing.T, dir string, set *Set, send string) []Comment {
	t.Helper()
	f := shop("cart.go")
	follow(t, set, uncommitted, f)
	cs := Records(set.List(nil), Sent{Send: send, At: sentAt, To: "claude", Block: pane1}, Now{View: uncommitted, Files: []File{f}})
	out := NewSet(clock())
	for _, c := range cs {
		out.Add(c)
	}
	st, _ := openSent(t, dir, sentAt)
	save(t, out, st)
	return cs
}

// repliesOf is what is in s, as "text: reply, reply|text: ".
func repliesOf(s *Set) string {
	var out []string
	for _, i := range s.List(nil) {
		var said []string
		for _, r := range i.Sent.Replies {
			said = append(said, r.Text)
		}
		out = append(out, i.Text+": "+strings.Join(said, ", "))
	}
	return strings.Join(out, "|")
}

func inSent(t *testing.T, dir string) string {
	t.Helper()
	_, set := openSent(t, dir, sentAt)
	return repliesOf(set)
}

func reply(t *testing.T, st *Store, n int, says string) {
	t.Helper()
	if _, err := st.Reply(t.Context(), Ref(send1, n), pane1, says); err != nil {
		t.Fatal(err)
	}
}

func wants(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRef(t *testing.T) {
	wants(t, Ref(send1, 12), "K7QM2XRA.12")
	wants(t, Comment{}.Ref(), "")
	wants(t, Comment{Sent: &Sent{Send: send1}}.Ref(), "") // of a rexiew from before
	wants(t, Comment{Sent: &Sent{Send: send1, Number: 2}}.Ref(), "K7QM2XRA.2")
	for s, want := range map[string]bool{
		"K7QM2XRA.2": true, "K7QM2XRA.12": true,
		"": false, "2": false, "K7QM2XRA": false, "K7QM2XRA.0": false, "K7QM2XRA.02": false, "k7qm2xra.2": false,
		"K7QM2XRA.2\n": false, "K7QM2XRAB.2": false,
	} {
		if IsRef(s) != want {
			t.Errorf("%q: got %v", s, !want)
		}
	}
}

func TestReply(t *testing.T) {
	dir := t.TempDir()
	open, set := sentTwo(t, dir) // a rexiew that shows them
	agent, _ := openSent(t, dir, sentAt)
	c, err := agent.Reply(t.Context(), Ref(send1, 2), pane1, "looking")
	if err != nil || c.Text != "three" {
		t.Fatalf("got %v, %v", c.Text, err)
	}
	reply(t, agent, 2, "done;\nit is fixed")
	reply(t, agent, 2, "done;\nit is fixed") // tried again, as its answer was lost
	reply(t, agent, 1, "why?")
	reply(t, agent, 2, "looking") // not the last one, so it is a new one
	const want = "two: why?|three: looking, done;\nit is fixed, looking"
	wants(t, inSent(t, dir), want)

	// The rexiew that is open has them too, and its comments stay in their place.
	before := set.List(nil)
	follow(t, set, uncommitted, shop("cart.go"))
	r, err := open.Next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if set.Take(r) {
		t.Error("the comments are to be followed again")
	}
	wants(t, repliesOf(set), want)
	for n, i := range set.List(nil) {
		if i.Code != before[n].Code || i.Place.Change != Unchanged {
			t.Errorf("%s: it lost its place: %+v", i.ID, i.Place)
		}
		if at := i.Sent.Replies[0].At; !at.Equal(sentAt) {
			t.Errorf("the time is %v", at)
		}
	}
	if len(before[0].Sent.Replies) != 0 {
		t.Error("what was read before has changed")
	}
}

// Two sends have the same numbers, and one comment can be in both.
func TestReplyToTheRightSend(t *testing.T) {
	dir := t.TempDir()
	set := NewSet(clock())
	add(set, "cart.go", 5, "two")
	putSent(t, dir, set, send1)
	putSent(t, dir, set, send2)
	st, _ := openSent(t, dir, sentAt)
	if _, err := st.Reply(t.Context(), Ref(send2, 1), pane1, "yes"); err != nil {
		t.Fatal(err)
	}
	_, got := openSent(t, dir, sentAt)
	for _, i := range got.List(nil) {
		if n := len(i.Sent.Replies); (i.Sent.Send == send2) != (n == 1) {
			t.Errorf("%s has %d", i.Sent.Send, n)
		}
	}
	// Two of one ID cannot be, and none of them is taken for the other.
	putSent(t, dir, set, send1)
	if _, err := st.Reply(t.Context(), Ref(send1, 1), pane1, "no"); err == nil {
		t.Error("one of two was taken")
	}
}

func TestReplyRefused(t *testing.T) {
	ref := Ref(send1, 1)
	for name, c := range map[string]struct {
		ref, block, says string
		at               time.Time
		before           func(t *testing.T, dir string, st *Store)
		want             error
	}{
		"another number": {ref: Ref(send1, 3), want: ErrNoRecord},
		"another send":   {ref: Ref(send2, 1), want: ErrNoRecord},
		"no ID":          {ref: "", want: ErrNoRecord},
		"another pane":   {block: "block:2", want: ErrOtherAgent},
		"no pane":        {block: "none", want: ErrOtherAgent},
		"no pane is known": {block: "none", want: ErrOtherAgent, before: func(t *testing.T, _ string, st *Store) {
			edit(t, st, `,"block":"block:1"`, ``)
		}},
		"too long": {says: strings.Repeat("x", MaxReplyBytes+1), want: ErrLongReply},
		"too old":  {at: sentAt.Add(keepFor + time.Second), want: ErrNoRecord},
		"dismissed": {want: ErrNoRecord, before: func(t *testing.T, _ string, st *Store) {
			set := load(t, st)
			set.Delete(set.List(nil)[0].ID)
			save(t, set, st)
		}},
		"too many": {want: ErrManyReplies, before: func(t *testing.T, _ string, st *Store) {
			for n := range MaxReplies {
				reply(t, st, 1, fmt.Sprint(n))
			}
		}},
		"from before": {want: ErrNoRecord, before: func(t *testing.T, _ string, st *Store) {
			edit(t, st, `"format":4`, `"format":3`, `,"number":1`, ``, `,"number":2`, ``, `,"block":"block:1"`, ``)
			if n := load(t, st).Len(); n != 2 {
				t.Errorf("it reads %d comments", n)
			}
		}},
		"newer":  {want: ErrNewer, before: func(t *testing.T, _ string, st *Store) { edit(t, st, `"format":4`, `"format":5`) }},
		"broken": {want: errBroken, before: func(t *testing.T, _ string, st *Store) { write(t, st.path(), []byte("{")) }},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			st, _ := sentTwo(t, dir)
			if c.before != nil {
				c.before(t, dir, st)
			}
			was, err := os.ReadFile(st.path())
			if err != nil {
				t.Fatal(err)
			}
			if c.ref == "" && name != "no ID" {
				c.ref = ref
			}
			switch c.block {
			case "":
				c.block = pane1
			case "none":
				c.block = ""
			}
			if c.says == "" {
				c.says = "SECRET"
			}
			if c.at.IsZero() {
				c.at = sentAt
			}
			late := OpenSent(dir, "/shop", func() time.Time { return c.at })
			_, err = late.Reply(t.Context(), c.ref, c.block, c.says)
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			if strings.Contains(err.Error(), "SECRET") {
				t.Errorf("the error tells the reply: %v", err)
			}
			if now, err := os.ReadFile(st.path()); err != nil || string(now) != string(was) {
				t.Errorf("the file changed, %v", err)
			}
			if n := st.setAsides(); n > 0 {
				t.Error("the file was set aside")
			}
		})
	}
}

// edit replaces parts of the file of st.
func edit(t *testing.T, st *Store, oldnew ...string) {
	t.Helper()
	b, err := os.ReadFile(st.path())
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < len(oldnew); n += 2 {
		if !strings.Contains(string(b), oldnew[n]) {
			t.Fatalf("no %s in the file", oldnew[n])
		}
	}
	write(t, st.path(), []byte(strings.NewReplacer(oldnew...).Replace(string(b))))
}

func TestReplyWithoutFile(t *testing.T) {
	dir := t.TempDir()
	st, _ := openSent(t, dir, sentAt)
	if _, err := st.Reply(t.Context(), Ref(send1, 1), pane1, "x"); !errors.Is(err, ErrNoRecord) {
		t.Errorf("got %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Errorf("it left %v, %v", files, err)
	}
}

// A reply never takes the place of a comment.
func TestReplyNoRoom(t *testing.T) {
	dir := t.TempDir()
	st, _ := sentTwo(t, dir)
	fi, err := os.Stat(st.path())
	if err != nil {
		t.Fatal(err)
	}
	st.most = int(fi.Size()) + 200
	if _, err := st.Reply(t.Context(), Ref(send1, 1), pane1, strings.Repeat("x", 300)); !errors.Is(err, ErrNoRoom) {
		t.Errorf("got %v", err)
	}
	wants(t, inSent(t, dir), "two: |three: ")
	reply(t, st, 1, "yes")
	wants(t, inSent(t, dir), "two: yes|three: ")
}

func TestReplyFailedSteps(t *testing.T) {
	for _, step := range []string{"create", "write", "sync", "rename"} {
		dir := t.TempDir()
		st, _ := sentTwo(t, dir)
		st.step = func(name string) error {
			if name == step {
				return errors.New("no space")
			}
			return nil
		}
		if _, err := st.Reply(t.Context(), Ref(send1, 1), pane1, "yes"); err == nil {
			t.Errorf("%s: no error", step)
		}
		wants(t, inSent(t, dir), "two: |three: ")
	}
}

// Many answer at once, each as a program of its own does.
func TestRepliesAtOnce(t *testing.T) {
	dir := t.TempDir()
	sentTwo(t, dir)
	errs := make(chan error)
	for n := range MaxReplies {
		st := OpenSent(dir, "/shop", func() time.Time { return sentAt })
		go func() {
			_, err := st.Reply(context.Background(), Ref(send1, 1+n%2), pane1, fmt.Sprint(n))
			errs <- err
		}()
	}
	for range MaxReplies {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	_, set := openSent(t, dir, sentAt)
	for n, i := range set.List(nil) {
		var got []string
		for _, r := range i.Sent.Replies {
			got = append(got, r.Text)
		}
		slices.Sort(got)
		wants(t, strings.Join(got, ""), []string{"02468", "13579"}[n])
	}
}

// A comment that is dismissed stays when it got a reply that the rexiew had not
// read yet, and goes when it is dismissed with it.
func TestDismissUnseenReply(t *testing.T) {
	dir := t.TempDir()
	st, set := sentTwo(t, dir)
	agent, _ := openSent(t, dir, sentAt)
	id := set.List(nil)[0].ID
	set.Delete(id)
	reply(t, agent, 1, "yes")
	save(t, set, st)
	wants(t, repliesOf(set), "two: yes|three: ")
	wants(t, inSent(t, dir), "two: yes|three: ")

	set.Delete(id)
	save(t, set, st)
	wants(t, repliesOf(set), "three: ")
	wants(t, inSent(t, dir), "three: ")
}

// Two rexiew write back what they have after the file was lost, and a reply
// comes between the two.
func TestWriteBackKeepsReplies(t *testing.T) {
	dir := t.TempDir()
	one, a := sentTwo(t, dir)
	two, b := openSent(t, dir, sentAt)
	reply(t, one, 1, "first")
	a.Take(next(t, one))
	b.Take(next(t, two))
	shared := b.List(nil)[0].Sent

	write(t, one.path(), []byte("{"))
	a.Take(next(t, one)) // sets the file aside
	b.Take(next(t, two))
	save(t, a, one)
	wants(t, inSent(t, dir), "two: first|three: ")
	agent, _ := openSent(t, dir, sentAt)
	reply(t, agent, 1, "second")
	reply(t, agent, 2, "third")
	if _, ok := b.Unsaved(); !ok {
		t.Fatal("the other has nothing to write back")
	}
	save(t, b, two)
	wants(t, inSent(t, dir), "two: first, second|three: third")
	wants(t, repliesOf(b), "two: first, second|three: third")
	if len(shared.Replies) != 1 {
		t.Error("what the screen has was changed in its place")
	}
}

// What two rexiew know of the replies of one comment is put in the order they
// were given in, as the last one is what a repeated reply is told by.
func TestRepliesInOrder(t *testing.T) {
	at := func(n int, says string) Reply {
		return Reply{Text: says, At: sentAt.Add(time.Duration(n) * time.Second)}
	}
	one := Comment{Sent: &Sent{Replies: []Reply{at(1, "a"), at(4, "d")}}}
	var got []string
	for _, r := range one.with([]Reply{at(1, "a"), at(2, "b"), at(3, "a")}).Sent.Replies {
		got = append(got, r.Text)
	}
	wants(t, strings.Join(got, ""), "abad")
}

func next(t *testing.T, st *Store) Result {
	t.Helper()
	r, err := st.Next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestReplyIsNotLogged(t *testing.T) {
	r := Reply{Text: "SECRET", At: sentAt}
	j, err := r.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	s := Sent{Send: send1, Replies: []Reply{r}}
	if got := fmt.Sprintf("%v %+v %v %+v %v %s", r, r, s, &s, r.LogValue(), j); strings.Contains(got, "SECRET") {
		t.Error(got)
	}
}
