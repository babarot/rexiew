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
	scheme string // empty for git@host:path
	host   string // in lower case
	port   string
	path   []string // decoded, with no part that is empty, "." or ".."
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
		r.scheme = strings.ToLower(scheme)
		if !slices.Contains([]string{"https", "http", "ssh", "git", "git+ssh", "ssh+git"}, r.scheme) {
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
	r.host, r.port = strings.TrimSuffix(strings.ToLower(host), "."), port
	if !hostName.MatchString(r.host) || !portNum.MatchString(r.port) {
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
	// site is what the program is told: the host, or for Azure DevOps the
	// address of the organization.
	site string
	// owner is the owner on GitHub, the project on Azure DevOps, and empty on
	// GitLab, where name is the whole path.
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
	case is("dev.azure.com", "ssh.dev.azure.com"), strings.HasSuffix(r.host, ".visualstudio.com"), is(h.AzureDevOps):
		return azureRepo(r)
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

func azureRepo(r remote) (Forge, repo, bool) {
	var site, project, name string
	path := r.path
	org, visualStudio := strings.CutSuffix(r.host, ".visualstudio.com")
	switch {
	case r.host == "ssh.dev.azure.com" || visualStudio && (org == "vs-ssh" || r.scheme == ""):
		if len(path) != 4 || path[0] != "v3" {
			return "", repo{}, false
		}
		site, project, name = "https://dev.azure.com/"+url.PathEscape(path[1]), path[2], path[3]
	default:
		// The name comes after _git, and the project before it, unless the two
		// have one name.
		at := slices.Index(path, "_git")
		if at < 0 || at != len(path)-2 {
			return "", repo{}, false
		}
		name, path = path[at+1], path[:at]
		if visualStudio && len(path) > 0 && strings.EqualFold(path[0], "DefaultCollection") {
			path = path[1:]
		}
		above := 1 // the organization
		if visualStudio {
			above = 0 // it is in the host
		}
		if project = name; len(path) > above {
			project, path = path[len(path)-1], path[:len(path)-1]
		}
		if len(path) < above {
			return "", repo{}, false
		}
		site = "https://" + r.host
		// Only a server of the user may have no TLS or a port of its own.
		if own := !visualStudio && r.host != "dev.azure.com"; own && strings.HasPrefix(r.scheme, "http") {
			site = r.scheme + "://" + r.host
			if r.port != "" {
				site += ":" + r.port
			}
		}
		for _, p := range path {
			site += "/" + url.PathEscape(p)
		}
	}
	// az reads a file for a value that begins with @.
	if strings.HasPrefix(project, "@") || strings.HasPrefix(name, "@") {
		return "", repo{}, false
	}
	return AzureDevOps, repo{site, project, name}, true
}
