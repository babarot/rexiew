package rex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/text"
)

const review = "Worktree: /src/shop\n\ncart/cart.go:31\n+\tsum += it.Price\nQty can be 0 here."

var claude = Agent{Block: "b1", App: l("claude-code")}

// screen has the file screen.<as> be the recorded one of that name, as an
// answer of Rex.
func (f *fake) screen(as, recorded string) {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "inputbox", "testdata", recorded+".vt"))
	if err != nil {
		f.t.Fatal(err)
	}
	out, err := json.Marshal(map[string]string{"content": string(b)})
	if err != nil {
		f.t.Fatal(err)
	}
	f.write(as, string(out))
}

// put is a shell command that has the file from be the file to.
func put(from, to string) string {
	return `cp "$D/` + from + `" "$D/tmp.$$"; mv "$D/tmp.$$" "$D/` + to + "\"\n"
}

// submits is a fake with an agent at rest that takes a paste and begins with
// it once enter is pressed.
func submits(t *testing.T) *fake {
	f := newFake(t)
	f.agent("b1", "claude-code", "done", "/shop")
	f.write("modes.b1", strings.Replace(modes(true), "primary", "alternate", 1))
	f.screen("format.b1", "suggestion")
	f.screen("pasted", "pasted")
	f.write("working", `{"records":[`+status("claude-code", "working")+`]}`)
	f.write("blocked", `{"records":[`+status("claude-code", "blocked")+`]}`)
	f.write("after.paste.1", put("pasted", "format.b1"))
	f.write("after.send-key", put("working", "program_status.b1"))
	return f
}

func (f *fake) submit(ctx context.Context, a Agent, s string) (State, error) {
	f.t.Helper()
	submit, err := f.PasteToSubmit(ctx, a, text.Clean(s))
	if err != nil {
		f.t.Fatal(err)
	}
	if n := f.calls("send-key"); n != 0 {
		f.t.Fatal("enter was pressed by the paste")
	}
	return submit(ctx)
}

func TestSubmit(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		set  func(f *fake)
		want State
	}{
		"begins": {want: Working},
		"was idle, and the input focused": {set: func(f *fake) {
			f.agent("b1", "claude-code", "idle", "/shop")
			f.write("modes.b1", strings.Replace(modes(true), "primary", "alternate", 1))
			f.screen("format.b1", "empty-focused")
		}, want: Working},
		"slow to show the text": {set: func(f *fake) {
			f.write("after.paste.1", `(sleep 0.1; `+put("pasted", "format.b1")+`) > /dev/null 2>&1 &`)
		}, want: Working},
		"asks at once": {set: func(f *fake) { f.write("after.send-key", put("blocked", "program_status.b1")) }, want: Blocked},
		"done before anyone looks": {set: func(f *fake) {
			f.screen("empty", "suggestion")
			f.write("after.send-key", put("empty", "format.b1"))
		}, want: Done},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := submits(t)
			f.limits.take = patience
			if tt.set != nil {
				tt.set(f)
			}
			got, err := f.submit(t.Context(), claude, review)
			if got != tt.want || err != nil {
				t.Errorf("got %q, %v", got, err)
			}
			if n := f.calls("send-key"); n != 1 {
				t.Errorf("enter was pressed %d times", n)
			}
			if got := f.pasted(); len(got) != 1 || got[0] != review {
				t.Errorf("pasted %q", got)
			}
			if !strings.Contains(f.read("args"), "send-key --block=b1 enter --autostart=false --session=self\n") {
				t.Errorf("rex was run with\n%s", f.read("args"))
			}
		})
	}
}

// TestSubmitRefuses has each thing that is to hold missing on its own. The text
// is pasted all the same.
func TestSubmitRefuses(t *testing.T) {
	t.Parallel()
	other := `{"foreground":{"pid":8,"name":"claude-code","cwd":` + quoted(abs("/shop")) + `}}`
	otherReports := strings.Replace(`{"records":[`+status("claude-code", "done")+`]}`, `"pid":7`, `"pid":8`, 1)
	for name, tt := range map[string]struct {
		set  func(f *fake)
		text string
		want error
	}{
		"a draft":                        {set: func(f *fake) { f.screen("format.b1", "draft") }, want: ErrHadText},
		"a draft, with the cursor first": {set: func(f *fake) { f.screen("format.b1", "draft-cursor-first") }, want: ErrHadText},
		"a picture":                      {set: func(f *fake) { f.screen("format.b1", "picture") }, want: ErrHadText},
		"blanks":                         {set: func(f *fake) { f.screen("format.b1", "blanks") }, want: ErrHadText},
		"a menu":                         {set: func(f *fake) { f.screen("format.b1", "model-menu") }, want: ErrInput},
		"a question":                     {set: func(f *fake) { f.screen("format.b1", "question") }, want: ErrInput},
		"no screen":                      {set: func(f *fake) { f.write("fail.format.b1", noMethod) }, want: ErrInput},
		"half a screen":                  {set: func(f *fake) { f.write("format.b1", `{"content":"x","id":3}`) }, want: ErrInput},
		"rows left behind":               {set: func(f *fake) { f.write("modes.b1", modes(true)) }, want: ErrInput},
		"works":                          {set: func(f *fake) { f.write("program_status.b1", f.read("working")) }, want: ErrBusy},
		"failed":                         {set: func(f *fake) { f.write("program_status.b1", `{"records":[`+status("claude-code", "error")+`]}`) }, want: ErrBusy},
		"a state of its own":             {set: func(f *fake) { f.write("program_status.b1", `{"records":[`+status("claude-code", "napping")+`]}`) }, want: ErrBusy},
		"several parts":                  {text: strings.Repeat("a line of the review\n", 5000), want: ErrLong},

		"begins to work with the paste": {set: func(f *fake) {
			f.write("after.paste.1", put("pasted", "format.b1")+put("working", "program_status.b1"))
		}, want: ErrBusy},
		"asks with the paste": {set: func(f *fake) {
			f.write("after.paste.1", put("pasted", "format.b1")+put("blocked", "program_status.b1"))
		}, want: ErrAtPrompt},
		"asks and does not tell yet": {set: func(f *fake) {
			f.screen("pasted", "permission-and-pasted")
		}, want: ErrNotTaken},
		"closes with the paste": {set: func(f *fake) { f.write("after.paste.1", `rm "$D/process.b1"`) }, want: ErrClosed},
		"started anew with the paste": {set: func(f *fake) {
			f.write("other", other)
			f.write("reports", otherReports)
			f.write("after.paste.1", put("pasted", "format.b1")+put("other", "process.b1")+put("reports", "program_status.b1"))
		}, want: ErrClosed},
		"the text does not come":     {set: func(f *fake) { f.write("after.paste.1", "") }, want: ErrNotTaken},
		"another text is there":      {text: review + "\nand more", want: ErrNotTaken},
		"typed after the paste":      {set: func(f *fake) { f.screen("pasted", "pasted-and-typed") }, want: ErrNotTaken},
		"pasted twice":               {set: func(f *fake) { f.screen("pasted", "pasted-twice") }, want: ErrNotTaken},
		"a text that is shown whole": {text: "one row", set: func(f *fake) { f.screen("pasted", "pasted-short") }, want: ErrNotTaken},
		"asks right before enter": {set: func(f *fake) {
			// The state is asked for twice in each look. The one before the paste
			// has 1 and 2, so this is the second in the look after it.
			f.write("after.program_status.b1", `n=$(grep -c '^program_status.b1$' "$D/calls")
[ "$n" -lt 3 ] || `+put("blocked", "program_status.b1"))
		}, want: ErrAtPrompt},
		"another reports right before enter": {set: func(f *fake) {
			f.write("reports", otherReports)
			f.write("after.program_status.b1", `n=$(grep -c '^program_status.b1$' "$D/calls")
[ "$n" -lt 3 ] || `+put("reports", "program_status.b1"))
		}, want: ErrClosed},
		"no screen after the paste": {set: func(f *fake) { f.write("after.paste.1", `rm "$D/format.b1"`) }, want: ErrNotTaken},
		"every look takes too long": {set: func(f *fake) { f.limits.fresh = 0 }, want: ErrNotTaken},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := submits(t)
			if tt.set != nil {
				tt.set(f)
			}
			s := review
			if tt.text != "" {
				s = tt.text
			}
			if got, err := f.submit(t.Context(), claude, s); got != "" || !errors.Is(err, tt.want) {
				t.Errorf("got %q, %v, want %v", got, err, tt.want)
			}
			if n := f.calls("send-key"); n != 0 {
				t.Errorf("enter was pressed %d times", n)
			}
			if got := strings.Join(f.pasted(), ""); got != s {
				t.Errorf("pasted %d bytes", len(got))
			}
		})
	}
}

// TestSubmitOther is for an agent whose input is not known.
func TestSubmitOther(t *testing.T) {
	t.Parallel()
	f := submits(t)
	f.agent("b1", "pi", "idle", "/shop")
	if _, err := f.submit(t.Context(), pi, review); !errors.Is(err, ErrInput) {
		t.Errorf("got %v", err)
	}
	if f.calls("send-key") != 0 || f.calls("format.b1") != 0 {
		t.Error("it was tried")
	}
}

// TestSubmitOnce has enter not lead to anything, or fail. It is not pressed
// again.
func TestSubmitOnce(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		file, does string
		want       error
	}{
		"nothing begins": {"after.send-key", "", ErrNotBegun},
		"rex is gone":    {"after.send-key", "for m in view program_status.b1; do echo exit 1 > \"$D/fail.$m\"; done", ErrNotKnown},
		"no screen":      {"after.send-key", "echo exit 1 > \"$D/fail.format.b1\"", ErrNotKnown},
		"another screen": {"after.send-key", put("other", "format.b1"), ErrNotKnown},
		"rex fails":      {"fail.send-key", "echo no luck >&2; exit 5", ErrPress},
		"rex hangs":      {"fail.send-key", "exec sleep 60", ErrPress},
		"it closes":      {"after.send-key", `rm "$D/process.b1"`, ErrClosed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := submits(t)
			f.limits.press = 3 * time.Second // less can be over before the program has begun
			if tt.does != "exec sleep 60" {
				f.limits.press = 10 * time.Second
			}
			f.screen("other", "transcript")
			f.write(tt.file, tt.does)
			if got, err := f.submit(t.Context(), claude, review); got != "" || !errors.Is(err, tt.want) {
				t.Errorf("got %q, %v", got, err)
			}
			if n := f.calls("send-key"); n != 1 {
				t.Errorf("enter was pressed %d times", n)
			}
		})
	}
}

// TestSubmitStops has the end come while the text is awaited.
func TestSubmitStops(t *testing.T) {
	t.Parallel()
	f := submits(t)
	f.limits.take = time.Minute
	f.write("after.paste.1", "")
	submit, err := f.PasteToSubmit(t.Context(), claude, text.Clean(review))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, stop)
	if _, err := submit(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if f.calls("send-key") != 0 {
		t.Error("enter was pressed")
	}
}

// TestSubmitStopsAfter has the end come after enter was pressed: nobody knows
// then whether the agent began.
func TestSubmitStopsAfter(t *testing.T) {
	t.Parallel()
	f := submits(t)
	f.limits.begin = time.Minute
	f.write("after.send-key", "")
	submit, err := f.PasteToSubmit(t.Context(), claude, text.Clean(review))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	over := make(chan error, 1)
	go func() {
		_, err := submit(ctx)
		over <- err
	}()
	for f.calls("send-key") == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	stop()
	if err := <-over; !errors.Is(err, ErrNotKnown) || !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if n := f.calls("send-key"); n != 1 {
		t.Errorf("enter was pressed %d times", n)
	}
}

// TestLookLast has the screen and the state asked for after all else.
func TestLookLast(t *testing.T) {
	t.Parallel()
	f := submits(t)
	if _, err := f.lookAt(t.Context(), claude); err != nil {
		t.Fatal(err)
	}
	calls := strings.Fields(f.read("calls"))
	last := calls[len(calls)-2:]
	slices.Sort(last)
	if len(calls) != 6 || !slices.Equal(last, []string{"format.b1", "program_status.b1"}) {
		t.Errorf("the calls are %q", calls)
	}
}

// TestSubmitNoPaste is a paste that fails: there is nothing to press enter for.
func TestSubmitNoPaste(t *testing.T) {
	t.Parallel()
	f := submits(t)
	f.write("program_status.b1", f.read("blocked"))
	if submit, err := f.PasteToSubmit(t.Context(), claude, text.Clean(review)); submit != nil || !errors.Is(err, ErrAtPrompt) {
		t.Errorf("got %v", err)
	}
	f = submits(t)
	f.write("fail.paste.1", "exit 1")
	var partly *PasteError
	if submit, err := f.PasteToSubmit(t.Context(), claude, text.Clean(review)); submit != nil || !errors.As(err, &partly) {
		t.Errorf("got %v", err)
	}
}

// TestPasteAsBefore is the paste without enter, which asks Rex for nothing
// more.
func TestPasteAsBefore(t *testing.T) {
	t.Parallel()
	f := submits(t)
	if err := f.Paste(t.Context(), claude, text.Clean(review)); err != nil {
		t.Fatal(err)
	}
	if f.calls("format.b1") != 0 || f.calls("send-key") != 0 || f.calls("") != 5 {
		t.Errorf("rex was run for\n%s", f.read("calls"))
	}
}
