package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
)

// realRexEnv has the tests here run, with the rex in PATH. They start a server of
// Rex and stop it again, so they are for a computer that nobody uses Rex on.
const realRexEnv = "REXIEW_TEST_REAL_REX"

// realRex is a server of Rex.
type realRex struct {
	t          *testing.T
	dir, agent string // a folder for all, and the program that stands in for an agent
}

// pane is a pane of Rex, by its ID.
type pane struct {
	*realRex
	id string
}

func (r *realRex) rex(in string, args ...string) (string, error) {
	cmd := exec.CommandContext(r.t.Context(), "rex", args...)
	cmd.Stdin = strings.NewReader(in)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (r *realRex) must(in string, args ...string) string {
	r.t.Helper()
	out, err := r.rex(in, args...)
	if err != nil {
		r.t.Fatalf("rex %q: %v: %s", args, err, out)
	}
	return out
}

var blockID = regexp.MustCompile(`block:[0-9a-f-]{36}`)

// opens makes a session with one pane in dir. Without a command it has a shell.
func (r *realRex) opens(dir string, command ...string) pane {
	r.t.Helper()
	args := []string{"new", "-c", dir}
	if len(command) > 0 {
		args = append(append(args, "--"), command...)
	}
	session := r.must("", args...)
	id := blockID.FindString(r.must("", "api", "call", "-s", session, "session.view"))
	if id == "" {
		r.t.Fatalf("the session %q has no pane", session)
	}
	r.t.Cleanup(func() { r.closes(id) })
	return pane{r, id}
}

// beside opens a pane in the session of p.
func (p pane) beside(dir string, command ...string) pane {
	p.t.Helper()
	id := blockID.FindString(p.must("", append([]string{"split", "-b", p.id, "-c", dir, "--"}, command...)...))
	if id == "" {
		p.t.Fatal("the split gives no pane")
	}
	p.t.Cleanup(func() { p.closes(id) })
	return pane{p.realRex, id}
}

// closes closes a pane that may be closed already, and waits until its program has
// let go of the folder that it is in.
func (*realRex) closes(id string) {
	_ = exec.Command("rex", "block", "close", id).Run()
	time.Sleep(500 * time.Millisecond)
}

func (p pane) types(s string) {
	p.t.Helper()
	b, err := json.Marshal(map[string]string{"data": s})
	if err != nil {
		p.t.Fatal(err)
	}
	p.must(string(b), "block", "call", "-b", p.id, "write", "-")
}

// session is the ID of the session that p is in.
func (p pane) session() string {
	p.t.Helper()
	id := regexp.MustCompile(`session:[0-9a-f-]{36}`).FindString(p.must("", "api", "call", "-s", p.id, "session.view"))
	if id == "" {
		p.t.Fatal("the view has no session")
	}
	return id
}

func (p pane) screen() string {
	out, _ := p.rex(`{"format":"text","trim":true}`, "block", "call", "-b", p.id, "format", "-")
	var answer struct {
		Content string `json:"content"`
	}
	if json.Unmarshal([]byte(out), &answer) == nil {
		return answer.Content
	}
	return out
}

func (p pane) wants(texts ...string) {
	p.t.Helper()
	until := time.Now().Add(patience)
	for _, s := range texts {
		for !strings.Contains(p.screen(), s) {
			if time.Now().After(until) {
				status, _ := p.rex("", "block", "call", "-b", p.id, "program_status")
				process, _ := p.rex("", "block", "call", "-b", p.id, "process")
				p.t.Fatalf("no %q on the screen:\n%s\n%s\n%s", s, p.screen(), status, process)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
}

// TestRealRex sends to a stand-in for an agent through a real Rex, and has it
// refuse where there is none.
func TestRealRex(t *testing.T) {
	if os.Getenv(realRexEnv) != "1" {
		t.Skip("set " + realRexEnv + "=1 to start a server of Rex")
	}
	r := &realRex{t: t, dir: t.TempDir()}
	bin := filepath.Join(r.dir, "bin")
	r.agent = filepath.Join(bin, "standin.exe")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", r.agent, "./testdata/agent").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Log(r.must("", "version"))
	r.must("", "server", "start", "--env", "PATH", "--env", "XDG_STATE_HOME="+filepath.Join(r.dir, "state"), "--env", "XDG_CONFIG_HOME="+filepath.Join(r.dir, "config"))
	t.Cleanup(func() {
		if out, err := exec.Command("rex", "server", "stop").CombinedOutput(); err != nil {
			t.Errorf("%v: %s", err, out)
		}
	})

	for name, test := range map[string]func(t *testing.T, r *realRex, tree, log string){
		"sent":               r.sent,
		"another folder":     r.anotherFolder,
		"back in the shell":  r.backInTheShell,
		"closed while typed": r.closedWhileTyped(func(p pane) { p.must("", "block", "close", p.id) }),
		// What the key that opens rexiew does the second time.
		"closed by a key": r.closedWhileTyped(func(p pane) {
			p.must("", "do", "-s", p.id, "-b", p.id, "--origin", "key", "-e",
				`rex.call("block.close", { session_id = rex.args.session, block_id = rex.args.block })`, "session="+p.session(), "block="+p.id)
		}),
		"installed": r.installed,
	} {
		t.Run(name, func(t *testing.T) {
			r := *r
			r.t = t
			// As bad as a path gets that is still one.
			tree := filepath.Join(t.TempDir(), "a 日本 & %PATH% (x)")
			gittest.Init(t, tree)
			gittest.Write(t, tree, "greeting.go", "package main\n\nconst word = \"good morning\"\n")
			test(t, &r, tree, filepath.Join(t.TempDir(), "log"))
		})
	}
}

// installed has rexiew add itself to Rex, and the action of its key open and close
// it, also after Rex has read its settings again.
func (*realRex) installed(t *testing.T, r *realRex, tree, _ string) {
	// Not in a folder for temporary files, where it would not add itself.
	dir, err := os.MkdirTemp(".", "b 日本 & %PATH% ")
	if err != nil {
		t.Fatal(err)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	program := filepath.Join(dir, "rexiew.exe")
	b, err := os.ReadFile(binary)
	if err == nil {
		err = os.WriteFile(program, b, 0o700)
	}
	if err != nil {
		t.Fatal(err)
	}
	does := func(command string) {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), program, command).CombinedOutput()
		t.Logf("%s", out)
		if err != nil {
			t.Fatalf("rexiew %s: %v", command, err)
		}
		t.Logf("%s", r.must("", "config", "check"))
		r.must("", "config", "reload")
	}
	does("install")

	shell := r.opens(t.TempDir(), "pwsh.exe", "-NoLogo", "-NoProfile")
	shell.wants("PS ")
	shell.types(`function prompt { "$([char]27)]7;$(([uri]$PWD.Path).AbsoluteUri)$([char]7)at $(Split-Path -Leaf $PWD)> " }` + "\r")
	shell.types("cd '" + tree + "'\r")
	shell.wants("at " + filepath.Base(tree) + ">")
	t.Log(shell.must("", "block", "call", "-b", shell.id, "pwd"))
	panes := func() []string {
		ids := blockID.FindAllString(shell.must("", "api", "call", "-s", shell.id, "session.view"), -1)
		slices.Sort(ids)
		return slices.Compact(ids)
	}
	press := func() {
		t.Helper()
		t.Log(shell.must("", "do", "rexiew_toggle", "-s", shell.id, "-b", shell.id, "--origin", "key", "--json"))
	}
	for range 2 {
		press()
		i := slices.IndexFunc(panes(), func(id string) bool { return id != shell.id })
		if i < 0 {
			t.Fatal("the key opens nothing")
		}
		pane{r, panes()[i]}.wants("good morning")
		time.Sleep(11 * time.Second) // until then any pane counts as rexiew
		r.must("", "config", "reload")
		press()
		if left := panes(); len(left) != 1 {
			t.Fatalf("the key does not close it: there are %q", left)
		}
	}
	does("uninstall")
	if out := r.must("", "config", "check"); !strings.Contains(out, "bindings: 0") {
		t.Errorf("the key is there still:\n%s", out)
	}
}

// says is what the comments of these tests say.
const says = "why 日本語 & %PATH%"

func (p pane) comments() {
	p.t.Helper()
	p.wants("good morning")
	p.types("c")
	p.wants("enter save")
	p.types(says)
	p.wants(says)
	p.types("\r")
	p.wants("1 unsent comment")
}

func inLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// sent has the comment arrive whole, once, and as one paste.
func (*realRex) sent(t *testing.T, r *realRex, tree, log string) {
	agent := r.opens(tree, r.agent, log)
	agent.wants("the agent is ready")
	p := agent.beside(tree, binary)
	p.wants("→ standin")
	p.comments()
	p.types("s")
	p.wants("sent 1 comment to standin")
	got := inLog(t, log)
	if strings.Count(got, says) != 1 || strings.Count(got, "\x1b[200~") != 1 || !strings.HasSuffix(strings.TrimSpace(got), "\x1b[201~") {
		t.Errorf("the agent got %q", got)
	}
}

// anotherFolder has the agent work elsewhere, where the shell went before it was
// started. PowerShell itself stays in the worktree, and the agent is not taken for
// one of it.
func (*realRex) anotherFolder(t *testing.T, r *realRex, tree, log string) {
	other := t.TempDir()
	shell := r.opens(tree, "pwsh.exe", "-NoLogo", "-NoProfile")
	shell.wants("PS ")
	shell.types("cd '" + other + "'; & '" + r.agent + "' '" + log + "'\r")
	shell.wants("the agent is ready")
	p := shell.beside(tree, binary)
	p.comments()
	p.types("s")
	p.wants("No agent works in this repository")
	p.types("\x1b")
	p.wants("1 unsent comment")
	if got := inLog(t, log); got != "" {
		t.Errorf("the agent of another folder got %q", got)
	}
}

// backInTheShell has the agent end, so that a paste would be a command.
func (*realRex) backInTheShell(t *testing.T, r *realRex, tree, log string) {
	shell := r.opens(tree, "pwsh.exe", "-NoLogo", "-NoProfile")
	shell.wants("PS ")
	shell.types("& '" + r.agent + "' '" + log + "'\r")
	shell.wants("the agent is ready")
	p := shell.beside(tree, binary)
	p.wants("→ standin")
	p.comments()
	shell.types("q")
	shell.wants("the agent has ended")
	p.types("s")
	time.Sleep(3 * time.Second)
	p.wants("1 unsent comment")
	if got := shell.screen(); strings.Contains(got, "日本語") || strings.Contains(got, "review comments") {
		t.Errorf("the shell got it:\n%s", got)
	}
	if got := inLog(t, log); got != "" {
		t.Errorf("the agent got %q", got)
	}
}

// closedWhileTyped closes the pane with a comment that is being written. The next
// rexiew has it.
func (*realRex) closedWhileTyped(closes func(pane)) func(*testing.T, *realRex, string, string) {
	return func(t *testing.T, r *realRex, tree, _ string) {
		p := r.opens(tree, binary)
		p.wants("good morning")
		p.types("c")
		p.wants("enter save")
		p.types(says)
		p.wants(says)
		time.Sleep(time.Second) // it is in its file a moment after it is on the screen
		closes(p)

		p = r.opens(tree, binary)
		p.wants("1 unsent comment is back", says)
	}
}
