package forge

import (
	"fmt"
	"image/color"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/text"
)

// PR is a pull request, or a merge request of GitLab.
type PR struct {
	Forge  Forge
	Number int
	Title  text.Line
	State  State
	URL    Link
	Author text.Line
	// Head is the branch it is from, and Base the one it goes into.
	Head, Base text.Line
	Created    time.Time
	Body       Body
	Merge      Merge
	Info       Info

	Decision Decision
	Reviews  []Review // newest first, as the threads and comments are

	// Checks are at most MaxChecks: the failed ones first in line, then those
	// that run. Tally counts all.
	Checks []Check
	Tally  Tally

	// Threads are the comments on lines and files, and Comments the others.
	// Each has the newest MaxComments.
	Threads  []Thread
	Comments []Comment
	// More are how many of them there are beside those here: older ones, and
	// ones the forge did not show.
	More More

	// Unread are the parts that this forge is not asked for, or did not give.
	// That one of them is empty here says nothing.
	Unread []Part

	// HeadCommit is the ID of the last commit of the pull request, and empty
	// when the forge gave none. HeadHere is whether the repository has it.
	HeadCommit string
	HeadHere   bool
	// Unpushed is how many commits of the branch the pull request does not
	// have yet. UnpushedKnown is false when that could not be counted, as when
	// HeadHere is false.
	Unpushed      int
	UnpushedKnown bool

	baseRef string // Base as the forge writes it
}

const (
	// MaxChecks is how many checks a PR has at most.
	MaxChecks = 100
	// MaxComments is how many comments, threads and reviews it has at most,
	// each.
	MaxComments = 100
	// MaxBody is the most bytes of one text.
	MaxBody = 16 << 10
	// MaxCode is how many lines of code a Thread has at most.
	MaxCode = 3
)

// More counts what is left out of a PR, at most: some of it can be what a PR
// never has, such as a review without a word.
type More struct{ Reviews, Comments, Threads int }

// Part is a part of a PR that can be missing.
type Part string

const (
	PartChecks   Part = "checks"
	PartThreads  Part = "threads"
	PartComments Part = "comments"
	PartReviews  Part = "reviews"
	PartInfo     Part = "info"
)

// State is how a pull request is.
type State string

const (
	Open   State = "open"
	Draft  State = "draft" // open, but not ready for review
	Merged State = "merged"
	Closed State = "closed" // without a merge
)

// Merge is whether a pull request can be merged as far as the files go.
type Merge int

const (
	// MergeUnknown is also while the forge works it out.
	MergeUnknown Merge = iota
	MergeClean
	MergeConflicts
)

// Decision is what the reviews come to, by the rules of the forge.
type Decision string

const (
	NoDecision       Decision = ""
	Approved         Decision = "approved"
	ChangesRequested Decision = "changes requested"
	ReviewRequired   Decision = "review required"
)

// Info is what the forge keeps about a pull request beside what people wrote.
type Info struct {
	Updated   time.Time // when anything of it changed last
	Reviewers []Reviewer
	Assignees []Person
	Labels    []Label
	Milestone Milestone
	// Closes are the issues that are closed when it is merged.
	Closes []Issue
	Size   Size
}

// Person is an account, or a team.
type Person struct {
	Name text.Line
	URL  Link
}

// Reviewer is one who reviewed, or was asked to.
type Reviewer struct {
	Person
	// Says is what counts of the reviews: Approved or ChangesRequested, and
	// NoDecision for comments alone.
	Says Decision
	// Waiting is that a review was asked for and is not there yet. One who
	// is asked again has what the last review said in Says.
	Waiting bool
}

// Label is a label with its color, which is that of the forge. Without one its
// alpha is 0.
type Label struct {
	Name  text.Line
	Color color.RGBA
}

// Milestone is zero for none.
type Milestone struct {
	Title text.Line
	Due   time.Time // zero for no date
	URL   Link
}

// Issue is an issue by the name that leads to it from the pull request, such as
// #38 or owner/repo#38.
type Issue struct {
	Name  text.Line
	Title text.Line
	URL   Link
}

// Size is how much a pull request changes. All are zero when the forge does not
// tell.
type Size struct{ Files, Added, Deleted, Commits int }

// Review is what one reviewer said of the whole.
type Review struct {
	Author text.Line
	// Says is Approved or ChangesRequested, and NoDecision for a comment
	// alone.
	Says    Decision
	Created time.Time // zero when the forge does not tell
	URL     Link
	Body    Body
}

// Check is one check of the last commit.
type Check struct {
	Name     text.Line
	Workflow text.Line // what it is a part of, if anything
	Result   Result
	// Started and Finished are zero while they are not known.
	Started, Finished time.Time
	URL               Link
	// Summary is what a failed check says of itself. Many say nothing.
	Summary Body
}

// Took is how long c took, or runs by now. ok is false when that is not known.
func (c Check) Took(now time.Time) (took time.Duration, ok bool) {
	end := c.Finished
	if c.Result == Pending {
		end = now
	}
	if c.Started.IsZero() || end.Before(c.Started) {
		return 0, false
	}
	return end.Sub(c.Started), true
}

// Result is how a check ended.
type Result string

const (
	Passed Result = "passed"
	// Failed is also one that was canceled, ran out of time or could not start.
	Failed Result = "failed"
	// Pending is one that runs or waits, and one with a result that is not
	// known here.
	Pending Result = "pending"
	// Skipped is also one that is neither good nor bad.
	Skipped Result = "skipped"
)

// Tally counts checks.
type Tally struct {
	Passed, Failed, Pending, Skipped int
	// Unread are those that are known only by their number.
	Unread int
}

// Total is the number of all checks.
func (t Tally) Total() int { return t.Passed + t.Failed + t.Pending + t.Skipped + t.Unread }

func (t *Tally) add(r Result) {
	switch r {
	case Passed:
		t.Passed++
	case Failed:
		t.Failed++
	case Skipped:
		t.Skipped++
	default:
		t.Pending++
	}
}

// setChecks gives pr the checks, which are in the order of the forge. When
// there are too many, the ones that need a look stay: the failed, then those
// that run.
func (pr *PR) setChecks(checks []Check, unread int) {
	pr.Tally = Tally{Unread: unread}
	for _, c := range checks {
		pr.Tally.add(c.Result)
	}
	if len(checks) <= MaxChecks {
		pr.Checks = checks
		return
	}
	rank := func(r Result) int {
		switch r {
		case Failed:
			return 0
		case Pending:
			return 1
		}
		return 2
	}
	room, kept := MaxChecks, map[int]bool{}
	for want := range 3 {
		for i, c := range checks {
			if room > 0 && rank(c.Result) == want {
				kept[i] = true
				room--
			}
		}
	}
	for i, c := range checks {
		if kept[i] {
			pr.Checks = append(pr.Checks, c)
		}
	}
}

// Comment is one comment.
type Comment struct {
	Author  text.Line
	Created time.Time
	URL     Link
	Body    Body
	// Hidden is that the forge folds it away, such as spam.
	Hidden bool
}

// Thread is a comment on a file, with the answers to it.
type Thread struct {
	// Path is the file. It is zero when the forge gave one that leads out of
	// the repository.
	Path Path
	// Line is the last line it is on, and Start the first, which is the same
	// for one line. They count from 1 in the file as Removed and Outdated say,
	// and are zero for a comment on the whole file.
	Start, Line int
	// Removed is that the lines are of the base, where they were taken out.
	Removed bool
	// Outdated is that the lines changed since, and the numbers are of the
	// commit it was written on.
	Outdated bool
	Resolved bool
	// Code are the lines it was written on, up to the last one. They are at
	// most MaxCode.
	Code []Code
	// Comments are the comment and the answers, oldest first, and at least
	// one. More are those left out.
	Comments []Comment
	More     int
}

// OnLine tells whether t is on lines that the last commit of the pull request
// has. Only such a one can be put on a line of the file as it is now.
func (t Thread) OnLine() bool { return t.Path != Path{} && t.Line > 0 && !t.Removed && !t.Outdated }

// Code is a line of a diff.
type Code struct {
	Mark byte // '+', '-' or ' '
	Text text.Line
}

// Body is a text in Markdown.
type Body struct {
	Text text.Prose
	// Cut is that it goes on, after MaxBody bytes.
	Cut bool
}

func body(s string) Body {
	var b Body
	if len(s) > MaxBody {
		b.Cut = true
		s = s[:MaxBody]
		if i := strings.LastIndexByte(s, '\n'); i > MaxBody/2 {
			s = s[:i]
		}
		// Half a character may be left at the end.
		s = strings.ToValidUTF8(s, "")
	}
	b.Text = text.Clean(s)
	return b
}

// Path is the path of a file in the repository. Only this package makes one.
type Path struct{ path string }

// Slash is the path as it is, with slashes, for finding the file. It is not
// absolute and has no .. that leads out of the repository, but a link in there
// still can. It can have any character, so it is not for the screen.
func (p Path) Slash() string { return p.path }

// Line is the path for the screen, quoted when it has to be.
func (p Path) Line() text.Line { return text.Name(p.path) }

// String is the text of Line, so that one that is printed by mistake does no
// harm.
func (p Path) String() string { return p.Line().String() }

// Link is an address on the web: http or https, with no name or password in
// it. Only this package makes one. The zero value is none.
//
// It has printable ASCII only, and no space, quote, backslash, dollar sign,
// backquote, semicolon, bracket, bar or other character by which a shell would
// end the word or run something, so it is one word in single or in double
// quotes. Without quotes it is not safe: ? and &, which a shell reads too, part
// the address and its values, and another address would come of escaping them.
type Link struct{ url string }

// String is the address, for opening it.
func (l Link) String() string { return l.url }

// Line is the address, for drawing it.
func (l Link) Line() text.Line { return line(l.url) }

// Parts are the address up to the end of its host, with the port, and what comes
// after that.
func (l Link) Parts() (host, rest string) {
	at := strings.Index(l.url, "://")
	if at < 0 {
		return "", ""
	}
	at += len("://")
	if n := strings.IndexAny(l.url[at:], "/?#"); n >= 0 {
		return l.url[:at+n], l.url[at+n:]
	}
	return l.url, ""
}

// ParseLink is the address s, and the zero Link when it is none that is fit to
// be opened.
func ParseLink(s string) Link { return link(s) }

func link(s string) Link {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil {
		return Link{}
	}
	const special = "'\"`$;()<>|*!\\{}[]^"
	s = u.String()
	host := strings.Index(s, "://") + len("://")
	path := len(s)
	if i := strings.IndexAny(s[host:], "/?#"); i >= 0 {
		path = host + i
	}
	// Brackets are around the address of IPv6 there, and nothing else is.
	if strings.ContainsAny(s[host:path], strings.NewReplacer("[", "", "]", "").Replace(special)+"&") {
		return Link{}
	}
	var b strings.Builder
	b.WriteString(s[:path])
	inPath := true
	for i := path; i < len(s); i++ {
		ch := s[i]
		inPath = inPath && ch != '?' && ch != '#'
		switch {
		case ch <= ' ' || ch > '~':
			return Link{}
		case strings.IndexByte(special, ch) >= 0, ch == '&' && inPath:
			fmt.Fprintf(&b, "%%%02X", ch)
		default:
			b.WriteByte(ch)
		}
	}
	return Link{b.String()}
}

func line(s string) text.Line { return text.Clean(s).Line() }

// when is a time as the forges write it, and zero for anything else.
func when(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// sort puts the newest first, and counts those there is no room for.
func (pr *PR) sort() {
	slices.SortStableFunc(pr.Reviews, func(a, b Review) int { return b.Created.Compare(a.Created) })
	slices.SortStableFunc(pr.Comments, func(a, b Comment) int { return b.Created.Compare(a.Created) })
	slices.SortStableFunc(pr.Threads, func(a, b Thread) int { return b.Comments[0].Created.Compare(a.Comments[0].Created) })
	pr.Reviews = newest(pr.Reviews, &pr.More.Reviews)
	pr.Comments = newest(pr.Comments, &pr.More.Comments)
	pr.Threads = newest(pr.Threads, &pr.More.Threads)
}

func newest[T any](all []T, more *int) []T {
	n := min(len(all), MaxComments)
	*more += len(all) - n
	return all[:n]
}

// ParsePath is path, with slashes, as that of a file of the repository, and zero
// for one that leads out of it.
func ParsePath(path string) Path { return inside(path) }

// inside is a path of the repository, and zero for one that leads out of it.
func inside(path string) Path {
	if !filepath.IsLocal(filepath.FromSlash(path)) {
		return Path{}
	}
	return Path{path}
}

// code are the last lines of a hunk.
func code(hunk string) []Code {
	lines := strings.Split(strings.TrimSuffix(hunk, "\n"), "\n")
	var out []Code
	for _, l := range lines[max(len(lines)-MaxCode, 0):] {
		if l == "" || !strings.ContainsRune("+- ", rune(l[0])) {
			continue // the header, or the note that there is no newline
		}
		l = strings.TrimSuffix(l, "\r")
		if len(l) > maxCodeLine {
			l = strings.ToValidUTF8(l[:maxCodeLine], "")
		}
		out = append(out, Code{Mark: l[0], Text: text.Code(l[1:])})
	}
	return out
}

const maxCodeLine = 1 << 10 // bytes
