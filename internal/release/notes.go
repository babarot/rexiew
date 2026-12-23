package release

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/text"
)

const (
	// maxNotes is how much of the release notes is read, some thousand pull
	// requests.
	maxNotes = 256 << 10
	// maxTitle is how much of a title is shown, in characters.
	maxTitle = 500
)

// Notes are the release notes.
type Notes struct {
	// At is the release they were read at, which is the newest in them.
	At Version
	// Releases are the newest first.
	Releases []Release
}

// Release is what changed in one version.
type Release struct {
	Version Version
	// Date is the day it was released, 2026-12-20, and empty when the notes do
	// not tell.
	Date   text.Line
	Groups []Group
}

// Group are the changes of one kind, such as the bug fixes.
type Group struct {
	Name    text.Line
	Changes []Change
}

// Change is one pull request.
type Change struct {
	Title text.Line
	// Number is that of the pull request, 0 when the notes do not tell.
	Number int
}

// URL is the address of the pull request, empty when there is none. It is made
// of the number alone, so it leads nowhere else whatever the notes say.
func (c Change) URL() string {
	if c.Number == 0 {
		return ""
	}
	return "https://github.com/" + repository + "/pull/" + strconv.Itoa(c.Number)
}

// Markdown is what changed as Markdown, for package markdown: the name of
// each group in bold, and an item for each change. The version and its date are not in
// it, as what stands beside them depends on what is installed.
//
// A title is text that anyone could write who opened a pull request. All of it
// is shown as it is written, but for `code`: it makes no link, no image and no
// HTML.
func (r Release) Markdown() text.Prose {
	var b strings.Builder
	for i, g := range r.Groups {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "**%s**\n\n", literal(g.Name.String()))
		for _, c := range g.Changes {
			b.WriteString("- " + literal(c.Title.String()))
			if c.Number != 0 {
				fmt.Fprintf(&b, " (#%d)", c.Number)
			}
			b.WriteByte('\n')
		}
	}
	return text.Clean(b.String())
}

// literal is s as Markdown that is shown as s. Only what is between two
// backquotes stays code, as on GitHub, when they come in pairs.
func literal(s string) string {
	parts := strings.Split(s, "`")
	pairs := len(parts)%2 == 1
	for i := 1; i < len(parts); i += 2 {
		pairs = pairs && strings.TrimSpace(parts[i]) != ""
	}
	// Two backquotes in a row would be the start of another kind of code.
	for i := 2; i < len(parts)-1; i += 2 {
		pairs = pairs && parts[i] != ""
	}
	if !pairs {
		return escape(s)
	}
	for i := range parts {
		if i%2 == 0 {
			parts[i] = escape(parts[i])
		}
	}
	return strings.Join(parts, "`")
}

// escape puts a backslash before each character that could mean something in
// Markdown, which is any punctuation of ASCII.
func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r > ' ' && r < utf8.RuneSelf && !isWord(r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isWord(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// ErrNoRelease is what Notes gives to a build that is no release. It may be of
// any commit, so there are no notes that would be its own.
var ErrNoRelease = errors.New("this build is no release, and has no release notes")

// Notes are the release notes as of the newest release known. They are read
// from the network when they are first asked for, whatever the settings say, as
// the user asked for them; after that they are kept, until a newer release is
// known. When they cannot be read, those read before are returned with the
// error, if there are any, and the next call tries again.
func (c *Client) Notes(ctx context.Context) (Notes, error) {
	if !c.takesPart() {
		return Notes{}, ErrNoRelease
	}
	at := c.running
	// What cannot be read of the files is not known, and no reason to fail.
	last, _ := c.readLast()
	r, _ := c.readRecord()
	for _, v := range []Version{last, r.latest} {
		if v.Compare(at) > 0 {
			at = v
		}
	}
	c.mu.Lock()
	was := c.notes
	c.mu.Unlock()
	if len(was.Releases) > 0 && was.At == at {
		return was, nil
	}
	src, err := c.changelog(ctx, at)
	if err != nil {
		return was, err
	}
	n := Notes{At: at, Releases: parseNotes(src)}
	if len(n.Releases) == 0 {
		return was, fmt.Errorf("the release notes of %s have no release in them", at)
	}
	c.mu.Lock()
	c.notes = n
	c.mu.Unlock()
	return n, nil
}

var (
	releaseLine = regexp.MustCompile(`^## \[?(v?[0-9.]+)\]?(?:\([^)]*\))?(?: - ([0-9]{4}-[0-9]{2}-[0-9]{2}))?$`)
	changeLine  = regexp.MustCompile(`^[-*] (.+?)(?: by @\S+ in https://github\.com/` + regexp.QuoteMeta(repository) + `/pull/([0-9]{1,9}))?$`)
	// authorOf is what stays of a change in another repository.
	authorOf = regexp.MustCompile(` by @\S+ in https?://\S+$`)
)

const (
	// noGroup is for changes that stand under no heading.
	noGroup = "Changes"
	// newcomers is a list of people that GitHub adds, and not of changes.
	newcomers = "New Contributors"
)

// parseNotes reads a CHANGELOG.md as the release tooling writes it:
//
//	## [v0.5.0](https://github.com/…/compare/v0.4.0...v0.5.0) - 2026-12-20
//	### Bug fixes
//	- Keep the box on the screen by @someone in https://github.com/…/pull/60
//
// A line of another shape is left out, so an edit by hand does no harm. So is
// a section whose heading is no version, a pre-release too.
func parseNotes(src string) []Release {
	var out []Release
	in, skip := false, false // in a release, and in a group to leave out
	for line := range strings.Lines(src) {
		line = strings.TrimRight(line, " \t\r\n")
		if strings.HasPrefix(line, "## ") {
			in, skip = false, false
			if m := releaseLine.FindStringSubmatch(line); m != nil {
				if v, err := ParseVersion(m[1]); err == nil && !slices.ContainsFunc(out, func(r Release) bool { return r.Version == v }) {
					out = append(out, Release{Version: v, Date: text.Clean(m[2]).Line()})
					in = true
				}
			}
			continue
		}
		if !in {
			continue
		}
		r := &out[len(out)-1]
		if name, ok := strings.CutPrefix(line, "### "); ok {
			g := Group{Name: title(name)}
			if skip = g.Name.String() == "" || g.Name.String() == newcomers; !skip {
				r.Groups = append(r.Groups, g)
			}
			continue
		}
		m := changeLine.FindStringSubmatch(line)
		if skip || m == nil {
			continue
		}
		number, _ := strconv.Atoi(m[2]) // 0 when there is none
		t := title(authorOf.ReplaceAllString(m[1], ""))
		if t.String() == "" {
			continue
		}
		if len(r.Groups) == 0 {
			r.Groups = append(r.Groups, Group{Name: text.Const(noGroup)})
		}
		g := &r.Groups[len(r.Groups)-1]
		g.Changes = append(g.Changes, Change{Title: t, Number: number})
	}
	for i := range out {
		out[i].Groups = slices.DeleteFunc(out[i].Groups, func(g Group) bool { return len(g.Changes) == 0 })
	}
	// A fix of an older version can stand above a newer one.
	slices.SortStableFunc(out, func(a, b Release) int { return b.Version.Compare(a.Version) })
	return out
}

// title is one line of text from the notes, fit to draw, and cut when it is
// longer than any title should be.
func title(s string) text.Line {
	l := text.Clean(s).Line()
	if utf8.RuneCountInString(l.String()) <= maxTitle {
		return l
	}
	return text.Clean(string([]rune(l.String())[:maxTitle-1]) + "…").Line()
}
