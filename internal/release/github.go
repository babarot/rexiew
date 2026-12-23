package release

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// lookTime is how long a look may take, and notesTime reading the notes,
	// which the user asked for and waits to see.
	lookTime  = 3 * time.Second
	notesTime = 10 * time.Second
	// maxHeader is the most a server may send before the text itself.
	maxHeader = 64 << 10
)

// newHTTP is a client that follows no redirect and keeps nothing between two
// requests: no cookie, and no connection, as the next request is a day away.
func newHTTP() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			// The one thing read from the environment of the process and not from
			// what is passed down: the rules for proxies are long, and the
			// standard library has them for the process only.
			Proxy:                  http.ProxyFromEnvironment,
			DisableKeepAlives:      true,
			ForceAttemptHTTP2:      true,
			MaxResponseHeaderBytes: maxHeader,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// ask sends a request that says nothing but which page is wanted, and that
// rexiew wants it.
func (c *Client) ask(ctx context.Context, method, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "rexiew")
	return c.http.Do(req)
}

// latest is the newest release that GitHub tells of. The page of the latest
// release leads to the one of its tag, and that address is all that is read.
// The API would tell it too, but answers an address without a login 60 times an
// hour, which other programs may have used up. No pre-release is ever the
// latest there.
func (c *Client) latest(ctx context.Context) (Version, error) {
	ctx, cancel := context.WithTimeout(ctx, c.lookTime)
	defer cancel()
	from := c.site + "/releases/latest"
	resp, err := c.ask(ctx, http.MethodHead, from)
	if err != nil {
		return Version{}, err
	}
	_ = resp.Body.Close()
	to := resp.Header.Get("Location")
	if resp.StatusCode/100 != 3 || to == "" {
		return Version{}, fmt.Errorf("%s leads to no release: %s", from, resp.Status)
	}
	// It can be relative. Where it leads to must be this very repository.
	base, err := url.Parse(from)
	if err != nil {
		return Version{}, err
	}
	u, err := base.Parse(to)
	if err != nil {
		return Version{}, fmt.Errorf("%s leads to %.200q: %w", from, to, err)
	}
	tag, ok := strings.CutPrefix(u.Path, strings.TrimSuffix(base.Path, "latest")+"tag/")
	if !ok || u.Scheme != base.Scheme || u.Host != base.Host {
		return Version{}, fmt.Errorf("%s leads to %.200q, which is no release of rexiew", from, to)
	}
	return ParseVersion(tag)
}

// changelog is the start of CHANGELOG.md as it was at v, which has all
// releases up to it.
func (c *Client) changelog(ctx context.Context, v Version) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.notesTime)
	defer cancel()
	from := c.files + "/" + v.String() + "/CHANGELOG.md"
	resp, err := c.ask(ctx, http.MethodGet, from)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", from, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxNotes+1))
	if err != nil {
		return "", fmt.Errorf("%s: %w", from, err)
	}
	s := string(b)
	if len(s) > maxNotes {
		// The newest releases come first. The last line may be half of one.
		s = s[:strings.LastIndexByte(s[:maxNotes], '\n')+1]
	}
	return s, nil
}
