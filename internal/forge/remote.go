package forge

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// remote is the address of a remote, without the name and password in it.
type remote struct {
	host string   // in lower case
	path []string // decoded, with no part that is empty, "." or ".."
}

var (
	hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
	portNum  = regexp.MustCompile(`^[0-9]{0,5}$`)
)

// parseRemote reads an address in one of the forms git takes for a host. It
// gives no reason when it cannot, as that would have a part of the address in
// it.
func parseRemote(s string) (r remote, ok bool) {
	if !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return remote{}, false
	}
	var auth, path string
	if scheme, rest, found := strings.Cut(s, "://"); found {
		if !slices.Contains([]string{"https", "http", "ssh", "git", "git+ssh", "ssh+git"}, strings.ToLower(scheme)) {
			return remote{}, false
		}
		auth, path, _ = strings.Cut(rest, "/")
	} else {
		auth, path, found = strings.Cut(s, ":")
		if !found || strings.Contains(auth, "/") {
			return remote{}, false // a folder
		}
	}
	auth = auth[strings.LastIndexByte(auth, '@')+1:]
	host, port, _ := strings.Cut(auth, ":")
	r.host = strings.TrimSuffix(strings.ToLower(host), ".")
	if !hostName.MatchString(r.host) || !portNum.MatchString(port) {
		return remote{}, false
	}
	for part := range strings.SplitSeq(strings.Trim(path, "/"), "/") {
		part, err := url.PathUnescape(part)
		if err != nil || part == "" || part == "." || part == ".." || strings.Contains(part, "/") ||
			!utf8.ValidString(part) || strings.ContainsFunc(part, unicode.IsControl) {
			return remote{}, false
		}
		r.path = append(r.path, part)
	}
	return r, true
}

// repo is a repository on a forge.
type repo struct {
	site string // the host, as the program is told
	// owner is empty on GitLab, where name is the whole path.
	owner, name string
}

// same tells whether r and q are one repository. The forges ignore case.
func (r repo) same(q repo) bool {
	return strings.EqualFold(r.site, q.site) && strings.EqualFold(r.owner, q.owner) && strings.EqualFold(r.name, q.name)
}

// on tells which forge r is on, and which repository there. Only the host
// chooses the forge.
func (h Hosts) on(r remote) (Forge, repo, bool) {
	is := func(names ...string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return n != "" && strings.EqualFold(n, r.host) })
	}
	switch {
	case is("github.com", "www.github.com", "ssh.github.com"):
		return gitHubRepo("github.com", r.path)
	case is(h.GitHub):
		return gitHubRepo(h.GitHub, r.path)
	case is("gitlab.com", "altssh.gitlab.com"):
		return gitLabRepo("gitlab.com", r.path)
	case is(h.GitLab):
		return gitLabRepo(h.GitLab, r.path)
	}
	return "", repo{}, false
}

func gitHubRepo(site string, path []string) (Forge, repo, bool) {
	if len(path) != 2 || path[1] == ".git" {
		return "", repo{}, false
	}
	return GitHub, repo{strings.ToLower(site), path[0], strings.TrimSuffix(path[1], ".git")}, true
}

func gitLabRepo(site string, path []string) (Forge, repo, bool) {
	if len(path) < 2 {
		return "", repo{}, false
	}
	return GitLab, repo{strings.ToLower(site), "", strings.TrimSuffix(strings.Join(path, "/"), ".git")}, true
}
