package forge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/run"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

// ProgramError is that the program for the forge cannot be used until the user
// did something.
type ProgramError struct {
	Program string // gh, glab or az
	// Fix is the command to run in a shell. It is empty when the program is not
	// installed.
	Fix text.Line
	err error
}

func (e *ProgramError) Error() string {
	if e.Fix == (text.Line{}) {
		return e.Program + " is not installed"
	}
	return e.Program + " needs " + e.Fix.String()
}

func (e *ProgramError) Unwrap() error { return e.err }

const (
	gh   = "gh"
	glab = "glab"
	az   = "az"
)

// unset are the variables that would have a program ask another host or
// repository than the one given, write what it sends and gets to stderr, which
// is logged, or put colors in its answer.
var unset = []string{
	"GH_HOST", "GH_REPO",
	"GH_DEBUG", "GLAB_DEBUG", "GLAB_DEBUG_HTTP", "DEBUG",
	"GH_FORCE_TTY", "CLICOLOR_FORCE", "FORCE_COLOR",
	"NO_PROMPT", "PROMPT_DISABLED", // glab asks these before the one below
	// Meant for another tool, they would have glab send a token in the clear or
	// to a server it did not check.
	"API_PROTOCOL", "GLAB_API_PROTOCOL", "SKIP_TLS_VERIFY", "GLAB_SKIP_TLS_VERIFY",
	"GLAB_ENABLE_CI_AUTOLOGIN", // it takes the host from the variables of a CI job
}

// The host that glab has in its environment stays, as --hostname goes before
// it. These belong to that host and to no other. glab gives a token of the
// environment also to the hosts it is signed in to, so those are left out for
// another host, and the stored token of that is used.
var (
	gitLabHost = []string{"GITLAB_HOST", "GITLAB_URI", "GL_HOST"} // the first that is set counts
	ofItsHost  = []string{"GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN", "GITLAB_API_HOST", "GITLAB_SUBFOLDER"}
)

// set keeps the programs from asking anything, from looking for a new version
// of themselves, and from installing what they lack.
var set = []string{
	"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "GH_SPINNER_DISABLED=1",
	"GLAB_NO_PROMPT=1", "GLAB_CHECK_UPDATE=false", "GLAB_COLOR=never",
	"AZURE_EXTENSION_USE_DYNAMIC_INSTALL=no", "AZURE_CORE_NO_COLOR=1",
	"GIT_TERMINAL_PROMPT=0", "NO_COLOR=1",
}

// programEnv is the environment of a program that is to ask site.
func programEnv(env xdg.Env, site string) xdg.Env {
	host := "gitlab.com" // what glab takes when none is set
	for _, name := range gitLabHost {
		if v := env.Get(name); v != "" {
			v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
			host, _, _ = strings.Cut(v, "/")
			break
		}
	}
	other := !strings.EqualFold(host, site)
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(unset, name) || other && slices.Contains(ofItsHost, name)
	})
	return append(out, set...)
}

// program runs one of the programs, to ask site, and gives what it wrote to
// stdout, also beside an error: gh writes the answer there even when a part of it failed.
func (c *Client) program(ctx context.Context, name, site, what, stdin string, args ...string) ([]byte, error) {
	cmd := run.Cmd{
		Name: name, Args: args, Env: programEnv(c.env, site), What: what, Timeout: c.limits.call,
		// Away from the files of the repository.
		Dir: "/",
		// In a group of its own it cannot read the keys of the terminal, and a
		// stop reaches all it started.
		OwnGroup: true,
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	tooLarge := fmt.Errorf("the answer is over %d MB", c.limits.reply>>20)
	var out bytes.Buffer
	err := run.Stream(ctx, cmd, func(stdout io.Reader) error {
		n, err := io.Copy(&out, io.LimitReader(stdout, int64(c.limits.reply)+1))
		if err == nil && n > int64(c.limits.reply) {
			return tooLarge
		}
		return err
	})
	if errors.Is(err, tooLarge) {
		return nil, fmt.Errorf("%s: %w", what, tooLarge) // what the program says of the closed pipe is beside the point
	}
	if err != nil {
		return out.Bytes(), scrub(err)
	}
	return out.Bytes(), nil
}

// login makes a ProgramError of err when signedOut tells that this is what it
// is about, or when the program is missing. fix is the command to sign in.
func login(err error, name, fix string, signedOut func(code int, stderr string) bool) error {
	if errors.Is(err, run.ErrNotFound) {
		return &ProgramError{Program: name, err: err}
	}
	if code, ok := run.ExitCode(err); ok && signedOut(code, run.Stderr(err)) {
		return &ProgramError{Program: name, Fix: line(fix), err: err}
	}
	return err
}

// secret is the name and password of an address, such as that of a proxy.
var secret = regexp.MustCompile(`://[^/\s"']*@`)

// scrub takes passwords out of what a program wrote about its failure, which
// is shown and logged.
func scrub(err error) error {
	if e, ok := errors.AsType[*run.Error](err); ok {
		e.Reason = secret.ReplaceAllString(e.Reason, "://")
		e.Stderr = secret.ReplaceAllString(e.Stderr, "://")
	}
	return err
}
