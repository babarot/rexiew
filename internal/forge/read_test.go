package forge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/xdg"
)

var remotes = map[string]string{
	gh:   "https://github.com/shop/cart",
	glab: "https://gitlab.com/shop/web/cart",
	az:   "https://dev.azure.com/shop/web/_git/cart",
}

// failing is a fake whose program does what script says, whatever it is asked.
func failing(t *testing.T, program, script string) *fake {
	t.Helper()
	f := newFake(t, remotes[program])
	for _, name := range []string{"find", mr + ".opened", "list.active"} {
		f.answer(name+".sh", script)
	}
	return f
}

func TestWhatTheUserHasToDo(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ program, script, fix string }{
		{gh, "echo 'To get started with GitHub CLI, please run:  gh auth login' >&2; exit 4", "gh auth login"},
		{gh, `echo '{"message":"Bad credentials"}'; echo 'gh: Bad credentials (HTTP 401)' >&2; exit 1`, "gh auth login"},
		{glab, "echo 'glab: 401 Unauthorized (HTTP 401)' >&2; exit 1", "glab auth login"},
		{az, "echo 'ERROR: Before you can run Azure DevOps commands, you need to run the login command (az login if using AAD/MSA identity else az devops login if using PAT token) to setup credentials.' >&2; exit 1", "az login"},
		{az, "echo \"ERROR: 'repos' is misspelled or not recognized by the system.\" >&2; exit 2", "az extension add --name azure-devops"},
		{az, "echo 'ERROR: The command requires the extension azure-devops. It will be installed first.' >&2; exit 2", "az extension add --name azure-devops"},
	} {
		t.Run(tt.fix, func(t *testing.T) {
			t.Parallel()
			_, err := failing(t, tt.program, tt.script).pr()
			e, ok := errors.AsType[*ProgramError](err)
			if !ok || e.Program != tt.program || e.Fix.String() != tt.fix {
				t.Errorf("%s: got %v, want %s", tt.script, err, tt.fix)
			}
		})
	}
	t.Run("on a host of the user", func(t *testing.T) {
		t.Parallel()
		f := newFake(t, "https://ghe.example.com/shop/cart")
		f.hosts = func() Hosts { return Hosts{GitHub: "ghe.example.com"} }
		f.answer("find.sh", "exit 4")
		_, err := f.pr()
		if e, ok := errors.AsType[*ProgramError](err); !ok || e.Fix.String() != "gh auth login --hostname ghe.example.com" {
			t.Errorf("got %v", err)
		}
		if calls := f.file("calls"); !strings.Contains(calls, "\n--hostname=ghe.example.com\n") {
			t.Errorf("ran %s", calls)
		}
	})
	for program, remote := range remotes {
		t.Run("no "+program, func(t *testing.T) {
			t.Parallel()
			_, err := newFake(t, remote, "other").pr()
			if e, ok := errors.AsType[*ProgramError](err); !ok || e.Program != program || e.Fix.String() != "" || err.Error() != program+" is not installed" {
				t.Errorf("got %v", err)
			}
		})
	}
}

// TestAFailureIsNotNoPR has the ways in which it is not known whether there is
// a pull request.
func TestAFailureIsNotNoPR(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, program, script, want string }{
		{"no network", gh, "echo 'error connecting to api.github.com' >&2; exit 1", "gh api graphql: error connecting to api.github.com"},
		{"no repository", gh, `echo '{"data":{"repository":null},"errors":[{"message":"Could not resolve"}]}'; echo 'gh: Could not resolve' >&2; exit 1`, "gh api graphql: gh: Could not resolve"},
		{"an empty answer", gh, "exit 0", "gh api graphql: unexpected end"},
		{"another answer", gh, "echo '{}'", "gh api graphql: the answer lacks what was asked for"},
		{"half of the lists", gh, `echo '{"data":{"repository":{"open":{"nodes":[]},"over":null}}}'`, "gh api graphql: the answer lacks what was asked for"},
		{"a page of HTML", gh, "echo '<html>'", "gh api graphql: invalid character"},
		{"no project", glab, "echo 'glab: 404 Project Not Found (HTTP 404)' >&2; exit 1", "glab api: glab: 404 Project Not Found (HTTP 404)"},
		{"another answer of GitLab", glab, "echo '{}'", "glab api: json: cannot unmarshal"},
		{"no organization", az, "echo 'ERROR: TF400813: not authorized' >&2; exit 1", "az repos pr list: ERROR: TF400813: not authorized"},
		{"another answer of Azure DevOps", az, "echo '{}'", "az repos pr: json: cannot unmarshal"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pr, err := failing(t, tt.program, tt.script).pr()
			if pr != nil || err == nil || errors.Is(err, ErrNoPR) || !strings.HasPrefix(err.Error(), tt.want) {
				t.Errorf("got %+v, %v; want %s", pr, err, tt.want)
			}
		})
	}
}

// TestNeverWaits has programs that ask something. They get no answer, and are
// stopped.
func TestNeverWaits(t *testing.T) {
	t.Parallel()
	for program := range remotes {
		t.Run(program, func(t *testing.T) {
			t.Parallel()
			f := failing(t, program, "read answer </dev/null; sleep 60 & sleep 60")
			p, err := f.Place(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			f.limits.call = 2 * time.Second // only for the program, as git can be slow here
			start := time.Now()
			_, err = f.Read(t.Context(), p)
			if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "timed out") {
				t.Errorf("got %v", err)
			}
			if took := time.Since(start); took > 20*time.Second {
				t.Errorf("it took %s", took)
			}
		})
	}
	t.Run("many runs together", func(t *testing.T) {
		t.Parallel()
		f := gitHub(t, nil)
		f.answer("read.sh", "sleep 60")
		f.limits.read = 500 * time.Millisecond
		start := time.Now()
		if _, err := f.pr(); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 20*time.Second {
			t.Errorf("got %v after %s", err, time.Since(start))
		}
	})
	t.Run("a stop", func(t *testing.T) {
		t.Parallel()
		f := failing(t, gh, "sleep 60")
		p, err := f.Place(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(100*time.Millisecond, cancel)
		if _, err := f.Read(ctx, p); !errors.Is(err, context.Canceled) {
			t.Errorf("got %v", err)
		}
	})
}

func TestAnswerTooLarge(t *testing.T) {
	t.Parallel()
	f := failing(t, gh, "yes aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	f.limits.reply = 1 << 20
	if _, err := f.pr(); err == nil || err.Error() != "gh api graphql: the answer is over 1 MB" {
		t.Errorf("got %v", err)
	}
}

func TestLongText(t *testing.T) {
	t.Parallel()
	half := strings.Repeat("a", 10<<10)
	for _, tt := range []struct {
		name, in string
		size     int
		cut      bool
	}{
		{"short", half, 10 << 10, false},
		{"as long as it may be", strings.Repeat("a", MaxBody), MaxBody, false},
		{"cut at the end of a line", half + "\n" + half, 10 << 10, true},
		{"a long line after a short one", "a\n" + half + half, MaxBody, true},
		{"cut in a character", "a" + strings.Repeat("あ", 10<<10), 1 + (MaxBody-1)/3*3, true},
	} {
		if b := body(tt.in); len(b.Text.String()) != tt.size || b.Cut != tt.cut || strings.Contains(b.Text.String(), "\ufffd") {
			t.Errorf("%s: got %d bytes, cut %v; want %d, %v", tt.name, len(b.Text.String()), b.Cut, tt.size, tt.cut)
		}
	}
}

// TestHostileText has what others wrote set the title of the terminal and turn
// the order of the text around.
func TestHostileText(t *testing.T) {
	t.Parallel()
	const evil = "x\x1b]0;owned\a\u202ey"
	user := obj{"login": evil}
	f := gitHub(t, obj{
		"title": evil + "\nsecond", "body": evil, "author": user, "headRefName": evil, "baseRefName": evil, "url": "https://github.com/" + evil,
		"comments": list(obj{"author": user, "body": evil}),
		"reviews":  list(obj{"author": user, "state": "APPROVED", "body": evil}),
		"reviewThreads": list(obj{"path": evil, "line": 1, "diffSide": "RIGHT", "first": list(obj{"diffHunk": "+" + evil}),
			"comments": list(obj{"author": user, "body": evil})}),
		"commits": checksOf(1, false, obj{"name": evil, "status": "COMPLETED", "conclusion": "FAILURE", "title": evil, "detailsUrl": "https://" + evil}),
	})
	pr := f.mustPR()
	if got := pr.Threads[0].Path; got.Slash() != evil || got.String() == evil {
		t.Errorf("the path is %q, and %q for the screen", got.Slash(), got)
	}
	if got := show(pr); strings.ContainsAny(got, "\x1b\a\u202e") {
		t.Errorf("got %q", got)
	}
	if got := pr.Title.String(); got != "x]0;ownedy second" {
		t.Errorf("the title is %q", got)
	}
}

func TestPasswordsStayInside(t *testing.T) {
	t.Parallel()
	// The proxy of the user, in what a program says of it.
	f := failing(t, gh, "echo 'proxyconnect tcp: http://ann:p@hunter2@proxy.example.com: refused' >&2; exit 1")
	f.git("remote", "set-url", "origin", "https://ann:hunter2@github.com/shop/cart")
	p, err := f.Place(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Read(t.Context(), p)
	if err == nil || !strings.Contains(err.Error(), "http://proxy.example.com") {
		t.Fatalf("got %v", err)
	}
	seen := fmt.Sprintf("%v %+v %s %+v %s %s", err, err, run.Stderr(err), p, f.log, f.file("calls")+f.file("stdin.1"))
	if strings.Contains(seen, "hunter2") {
		t.Errorf("the password is in %s", seen)
	}
}

func TestEnvironmentOfThePrograms(t *testing.T) {
	t.Parallel()
	for program := range remotes {
		t.Run(program, func(t *testing.T) {
			t.Parallel()
			f := failing(t, program, "exit 1")
			f.env("GH_HOST=other.example.com", "GH_REPO=eve/x", "GH_DEBUG=api", "DEBUG=1", "GLAB_DEBUG=1", "GH_FORCE_TTY=1", "CLICOLOR_FORCE=1",
				"GH_TOKEN=t", "GH_PROMPT_DISABLED=", "NO_PROMPT=false", "GLAB_NO_PROMPT=false", "GLAB_COLOR=always",
				"API_PROTOCOL=http", "SKIP_TLS_VERIFY=true", "AZURE_EXTENSION_USE_DYNAMIC_INSTALL=yes_prompt", "PATH="+f.Client.env.Get("PATH")+":.")
			if _, err := f.pr(); err == nil {
				t.Error("there is an answer")
			}
			env := xdg.Env(strings.Split(f.file("env"), "\n"))
			for _, k := range []string{"GH_HOST", "GH_REPO", "GH_DEBUG", "DEBUG", "GLAB_DEBUG", "GH_FORCE_TTY", "CLICOLOR_FORCE", "NO_PROMPT", "API_PROTOCOL", "SKIP_TLS_VERIFY"} {
				if v := env.Get(k); v != "" {
					t.Errorf("%s=%s was passed on", k, v)
				}
			}
			// Told here once more, so that one that goes missing in the program is
			// noticed.
			for k, v := range map[string]string{
				"GH_PROMPT_DISABLED": "1", "GH_NO_UPDATE_NOTIFIER": "1", "GH_NO_EXTENSION_UPDATE_NOTIFIER": "1", "GH_SPINNER_DISABLED": "1",
				"GLAB_NO_PROMPT": "1", "GLAB_CHECK_UPDATE": "false", "GLAB_COLOR": "never",
				"AZURE_EXTENSION_USE_DYNAMIC_INSTALL": "no", "AZURE_CORE_NO_COLOR": "1",
				"GIT_TERMINAL_PROMPT": "0", "NO_COLOR": "1",
			} {
				if env.Get(k) != v {
					t.Errorf("%s is %q", k, env.Get(k))
				}
			}
			if env.Get("GH_TOKEN") != "t" || strings.HasSuffix(env.Get("PATH"), ":.") {
				t.Errorf("got %q", env)
			}
		})
	}
}

// TestHostOfGitLab has a token and an address in the environment, which are for
// the host named beside them and must not get to another one.
func TestHostOfGitLab(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		host, site string
		stay       bool
	}{
		{"GITLAB_HOST=gitlab.com", "gitlab.com", true},
		{"GL_HOST=https://GitLab.com/", "gitlab.com", true},
		{"GITLAB_HOST=git.example.com", "gitlab.com", false},
		{"GITLAB_HOST=git.example.com", "git.example.com", true},
		{"", "gitlab.com", true},
		{"", "git.example.com", false},
	} {
		env := programEnv(xdg.Env{"GITLAB_TOKEN=t", "GITLAB_ACCESS_TOKEN=t", "OAUTH_TOKEN=t", tt.host, "GITLAB_API_HOST=api.example.com", "GITLAB_SUBFOLDER=x"}, tt.site)
		if tt.host != "" && !slices.Contains(env, tt.host) {
			t.Errorf("%s: the host is gone from %q", tt.host, env)
		}
		for _, k := range []string{"GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN", "GITLAB_API_HOST", "GITLAB_SUBFOLDER"} {
			if (env.Get(k) != "") != tt.stay {
				t.Errorf("%s for %s: %s is %q", tt.host, tt.site, k, env.Get(k))
			}
		}
	}
}

// TestOnlyReads has names in the repository that would be options, files or
// other addresses, and checks every run against what may be run at all.
func TestOnlyReads(t *testing.T) {
	t.Parallel()
	for _, q := range []string{findQuery, moreQuery, readQuery, checksQuery} {
		if !strings.HasPrefix(q, "query(") || strings.Contains(q, "mutation") {
			t.Errorf("not a query: %s", q)
		}
	}
	names := []string{"-X", "--method=DELETE", "@/etc/passwd", "a&state=x#b?c", ":id", "a%2Fb", `a"){x}mutation`, "$(touch)", "é;`x`"}
	urls := map[string]string{gh: "https://github.com/%s/%s", glab: "https://gitlab.com/%s/%s", az: "https://dev.azure.com/shop/%s/_git/%s"}
	allowed := map[string]func(args []string) bool{
		gh: func(a []string) bool {
			return slices.Equal(a, []string{"api", "graphql", "--hostname=github.com", "--input=-"})
		},
		glab: func(a []string) bool {
			return len(a) == 4 && slices.Equal(a[:3], []string{"api", "--method=GET", "--hostname=gitlab.com"}) &&
				strings.HasPrefix(a[3], "projects/") && !strings.ContainsAny(a[3], ":#@ \"$`") && strings.Count(a[3], "?") <= 1 &&
				strings.Count(a[3], "state=") <= 1
		},
		az: func(a []string) bool {
			if len(a) < 6 || a[0] != "repos" || a[1] != "pr" || a[2] != "list" && a[2] != "show" {
				return false
			}
			for _, one := range a[3:] {
				name, value, ok := strings.Cut(one, "=")
				if !ok || strings.HasPrefix(value, "@") || !slices.Contains([]string{"--project", "--repository", "--source-branch",
					"--status", "--top", "--skip", "--organization", "--detect", "--output", "--id"}, name) {
					return false
				}
			}
			return true
		},
	}
	for program, url := range urls {
		t.Run(program, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, "x")
			ran := 0
			for i, name := range names {
				branch := "refs/heads/" + strings.NewReplacer(":", "", "?", "").Replace(name)
				f.git("update-ref", branch, "HEAD")
				f.git("symbolic-ref", "HEAD", branch)
				escaped := escape(name)
				f.git("remote", "set-url", "origin", fmt.Sprintf(url, escaped, escape(names[(i+1)%len(names)])))
				p, err := f.Place(t.Context())
				if errors.Is(err, ErrNoForge) {
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				ran++
				if _, err := f.Read(t.Context(), p); err == nil {
					t.Error("there is an answer")
				}
			}
			if ran < 5 {
				t.Errorf("it ran for only %d names", ran)
			}
			for run := range strings.SplitSeq(strings.TrimPrefix(f.file("calls"), "== "), "\n== ") {
				lines := strings.Split(strings.TrimSpace(run), "\n")
				if lines[0] != program+" in /" || !allowed[program](lines[1:]) {
					t.Errorf("ran %q", lines)
				}
			}
			if program == gh && !strings.Contains(f.file("stdin.1"), `"query":"query(`) {
				t.Errorf("asked %s", f.file("stdin.1"))
			}
		})
	}
}
