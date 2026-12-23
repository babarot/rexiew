package rex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/text"
)

var pi = Agent{Block: "b1", App: l("pi")}

// pasted are the texts that the fake got, one for each part.
func (f *fake) pasted() []string {
	f.t.Helper()
	var out []string
	for n := 1; ; n++ {
		s := f.read(fmt.Sprintf("paste.%d", n))
		if s == "" {
			return out
		}
		var in struct {
			Block string `json:"block_id"`
			Event struct {
				Type    string `json:"type"`
				Payload struct {
					Text string `json:"text"`
				} `json:"payload"`
			} `json:"event"`
		}
		if err := json.Unmarshal([]byte(s), &in); err != nil {
			f.t.Fatal(err)
		}
		if in.Block != "b1" || in.Event.Type != "paste" {
			f.t.Errorf("rex was given %.80q", s)
		}
		out = append(out, in.Event.Payload.Text)
	}
}

func TestPaste(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.agent("b1", "pi", "working", "/shop")
	const s = "cart.go:3\n+\tif a < b && \"x\" {\nIs 日本 right?\n"
	if err := f.Paste(t.Context(), pi, text.Clean(s)); err != nil {
		t.Fatal(err)
	}
	if got := f.pasted(); len(got) != 1 || got[0] != s {
		t.Errorf("got %q", got)
	}
	if strings.Contains(f.read("args"), "cart.go") {
		t.Error("the text is in the arguments of a process")
	}
	if f.log.Len() != 0 {
		t.Errorf("the log has %q", f.log)
	}
	if f.calls("focus") != 0 {
		t.Error("the focus moved")
	}
}

func TestPasteLooksFirst(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		set  func(f *fake)
		want error
	}{
		{"at a prompt", func(f *fake) { f.agent("b1", "pi", "blocked", "/shop") }, ErrAtPrompt},
		{"closed", func(*fake) {}, ErrClosed},
		{"closed but kept to undo it", func(f *fake) { f.agent("b1", "pi", "idle", "/shop"); f.view(tab("w1", "t", "b2:x")) }, ErrClosed},
		{"asking for a password", func(f *fake) { f.agent("b1", "pi", "idle", "/shop"); f.write("modes.b1", modes(false)) }, ErrTakesNoPaste},
		{"no such mode", func(f *fake) {
			f.agent("b1", "pi", "idle", "/shop")
			f.write("modes.b1", `{"screen":"primary","modes":null}`)
		}, ErrTakesNoPaste},
		{"a Rex without modes", func(f *fake) { f.agent("b1", "pi", "idle", "/shop"); f.write("fail.modes.b1", noMethod) }, ErrTakesNoPaste},
		{"modes that fail", func(f *fake) { f.agent("b1", "pi", "idle", "/shop"); f.write("fail.modes.b1", "exit 1") }, nil},
		{"a shell and no owner", func(f *fake) { f.ownerless("b1", "pi", "zsh") }, ErrClosed},
		{"a shell that reports", func(f *fake) {
			f.agent("b1", "pi", "idle", "/shop")
			f.write("process.b1", front("-Bash", "/shop"))
			f.write("program_status.b1", `{"records":[{"state":"idle","app":"pi","owner":{"pid":7,"name":"-Bash"}}]}`)
		}, ErrClosed},
		{"a login shell that reports", func(f *fake) {
			f.agent("b1", "pi", "idle", "/shop")
			f.write("process.b1", `{"foreground":{"pid":7,"name":"-zsh","cwd":"/shop"},"ancestors":[{"pid":6,"name":"login"}]}`)
			f.write("program_status.b1", `{"records":[{"state":"idle","app":"pi","owner":{"pid":7,"name":"-zsh"}}]}`)
		}, ErrClosed},
		{"no status", func(f *fake) { f.agent("b1", "pi", "idle", "/shop"); f.write("program_status.b1", `{"records":[]}`) }, ErrClosed},
		{"only a subagent", func(f *fake) {
			f.agent("b1", "pi", "idle", "/shop")
			f.write("program_status.b1", `{"records":[{"id":"x","state":"idle","app":"pi"}]}`)
		}, ErrClosed},
		{"back in the shell", func(f *fake) { f.agent("b1", "pi", "idle", "/shop"); f.write("process.b1", front("zsh", "/shop")) }, ErrClosed},
		{"another program of the same number", func(f *fake) { f.agent("b1", "pi", "idle", "/shop"); f.write("process.b1", front("vim", "/shop")) }, ErrClosed},
		{"nothing runs", func(f *fake) { f.agent("b1", "pi", "idle", "/shop"); f.write("process.b1", `{"foreground":null}`) }, ErrClosed},
		{"another agent", func(f *fake) { f.agent("b1", "codex", "idle", "/shop") }, ErrClosed},
		{"a diff", func(f *fake) { f.agent("b1", "rexiew", "idle", "/shop") }, ErrClosed},
		{"not known", func(f *fake) { f.agent("b1", "pi", "idle", "/shop"); f.write("fail.process.b1", "exit 1") }, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			f.view(tab("w1", "t", "b1:x"))
			tt.set(f)
			err := f.Paste(t.Context(), pi, text.Clean("x"))
			if err == nil || tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
			if got := f.pasted(); got != nil {
				t.Errorf("%q was pasted", got)
			}
		})
	}
}

func TestPasteLong(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.agent("b1", "pi", "idle", "/shop")
	s := strings.Repeat("<&>\n", 12_500) + strings.Repeat("日本é\u2028\"\\\t\n", 4000) + strings.Repeat("語", 25_000)
	if err := f.Paste(t.Context(), pi, text.Clean(s)); err != nil {
		t.Fatal(err)
	}
	got := f.pasted()
	if len(got) < 5 || strings.Join(got, "") != s {
		t.Errorf("%d parts of %d bytes in all, want %d", len(got), len(strings.Join(got, "")), len(s))
	}
}

func TestPasteTooLarge(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.agent("b1", "pi", "idle", "/shop")
	s := strings.Repeat("x", MaxPaste)
	if err := f.Paste(t.Context(), pi, text.Clean(s+"y")); !errors.Is(err, ErrTooLarge) {
		t.Errorf("got %v", err)
	}
	if f.calls("") != 0 {
		t.Error("rex was run")
	}
	if err := f.Paste(t.Context(), pi, text.Clean(s)); err != nil {
		t.Errorf("the most there may be: %v", err)
	}
}

func TestPasteFails(t *testing.T) {
	t.Parallel()
	// What the fake says holds the text, as an error about its form may.
	const say = `echo "Error: bad event: $in" >&2; `
	for _, tt := range []struct {
		name, fail string
		want       error
		message    string
	}{
		{"closed on the way", "echo $in >&2; " + noBlock, ErrClosed, "2 of 4 parts pasted: the agent is closed"},
		{"refused", say + "exit 1", nil, "2 of 4 parts pasted: rex failed with exit status 1"},
		{"no answer", say + "exec sleep 20", context.DeadlineExceeded, "2 of 4 parts pasted: rex did not answer: context deadline exceeded"},
		{"killed", say + "kill -9 $$", nil, "2 of 4 parts pasted: rex failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			f.limits.call = 2 * time.Second
			f.agent("b1", "pi", "idle", "/shop")
			f.write("fail.paste.3", tt.fail)
			err := f.Paste(t.Context(), pi, text.Clean(strings.Repeat("secret", 30_000)))
			pe, ok := errors.AsType[*PasteError](err)
			if !ok || pe.Arrived != 2 || pe.Parts != 4 || err.Error() != tt.message || tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %q", err, tt.message)
			}
			if strings.Contains(run.Stderr(err), "secret") || strings.Contains(fmt.Sprintf("%+v", err), "secret") {
				t.Error("the error has the text")
			}
			if n := len(f.pasted()); n != 3 {
				t.Errorf("%d parts were tried", n)
			}
		})
	}
}

func TestSplit(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		s     string
		limit int
		want  []string
	}{
		{"", 10, nil},
		{"0123456789", 10, []string{"0123456789"}},
		{"0123456789a", 10, []string{"0123456789", "a"}},
		{"012345\n89abc", 10, []string{"012345\n", "89abc"}},
		{"0\n23456789abc", 10, []string{"0\n2345678", "9abc"}}, // the newline is in the first half
		{"ab<>c", 13, []string{"ab<", ">c"}},
		{"日本語", 7, []string{"日本", "語"}},
		{"日本", 1, []string{"日", "本"}},
	} {
		if got := split(tt.s, tt.limit); fmt.Sprintf("%q", got) != fmt.Sprintf("%q", tt.want) {
			t.Errorf("split(%q, %d) = %q, want %q", tt.s, tt.limit, got, tt.want)
		}
	}
}

// Each part has to fit as JSON writes it, and all of them make the text.
func FuzzSplit(f *testing.F) {
	f.Add("a\n<\u2028\"日本\xff\x01", 9)
	f.Fuzz(func(t *testing.T, s string, limit int) {
		limit = 6 + (limit&0xff+0xff)%0xff
		parts := split(s, limit)
		if strings.Join(parts, "") != s {
			t.Fatalf("%q does not make %q", parts, s)
		}
		for _, p := range parts {
			j, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			if len(j)-2 > limit {
				t.Errorf("%q is %d bytes in JSON, over %d", p, len(j)-2, limit)
			}
			if utf8.ValidString(s) && !utf8.ValidString(p) {
				t.Errorf("%q is cut within a character", p)
			}
		}
	})
}

// What is in the pane can change while the parts of a long text go there.
func TestPasteLooksBeforeEachPart(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, file, content string
		want                error
	}{
		{"a prompt", "program_status.b1", `{"records":[` + status("pi", "blocked") + `]}`, ErrAtPrompt},
		{"a password", "modes.b1", modes(false), ErrTakesNoPaste},
		{"the shell", "process.b1", front("zsh", "/shop"), ErrClosed},
		{"no more tab", "view", `{"session_id":"session:1","windows":[]}`, ErrClosed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			f.agent("b1", "pi", "idle", "/shop")
			f.write("later", tt.content)
			f.write("fail.paste.2", `mv "$D/later" "$D/`+tt.file+`"; echo '{}'`)
			err := f.Paste(t.Context(), pi, text.Clean(strings.Repeat("x", 4*maxPart)))
			pe, ok := errors.AsType[*PasteError](err)
			if !ok || pe.Arrived != 2 || pe.Parts != 4 || !errors.Is(err, tt.want) {
				t.Errorf("got %v, want 2 of 4 and %v", err, tt.want)
			}
			if n := len(f.pasted()); n != 2 {
				t.Errorf("%d parts were pasted", n)
			}
		})
	}
}

// Without an owner, all that can be told is that it is no more what it was.
func TestPasteWithoutOwner(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.ownerless("b1", "pi", "node")
	if err := f.Paste(t.Context(), pi, text.Clean("x")); err != nil {
		t.Errorf("one that was chosen: %v", err)
	}
	f.write("later", front("vim", "/shop"))
	f.write("fail.paste.3", `mv "$D/later" "$D/process.b1"; echo '{}'`)
	err := f.Paste(t.Context(), pi, text.Clean(strings.Repeat("x", 3*maxPart)))
	if pe, ok := errors.AsType[*PasteError](err); !ok || pe.Arrived != 2 || !errors.Is(err, ErrClosed) {
		t.Errorf("got %v", err)
	}
}

// TestPasteToScript pastes to an agent that a shell script started, which has
// the terminal under the name of the shell.
func TestPasteToScript(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.view(tab("w1", "t", "b1:x"))
	f.agent("b1", "pi", "idle", "/shop")
	f.write("process.b1", `{"foreground":{"pid":7,"name":"sh","cwd":"/shop"},"ancestors":[{"pid":6,"name":"-zsh"},{"pid":5,"name":"login"}]}`)
	f.write("program_status.b1", `{"records":[{"state":"idle","app":"pi","owner":{"pid":7,"name":"sh"}}]}`)
	agents, err := f.Agents(t.Context())
	if err != nil || len(agents) != 1 || agents[0].Dir != "/shop" {
		t.Fatalf("the agents are %v, %v", agents, err)
	}
	if err := f.Paste(t.Context(), agents[0], text.Clean("x")); err != nil {
		t.Error(err)
	}
}
