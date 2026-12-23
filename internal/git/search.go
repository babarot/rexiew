package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/match"
	"github.com/babarot/rexiew/internal/run"
)

// Hit is a line of a file of the working tree in which words were found.
type Hit struct {
	Path string
	Line int
	// Text is the line, or of a long one the part with the words in it. Cut
	// tells that something stands before that part.
	Text string
	Cut  bool
}

// Ended is why a search ended.
type Ended uint8

// A search that ended in another way than SearchedAll can have missed lines.
const (
	SearchedAll     Ended = iota
	FoundMost             // as many lines as were asked for
	RanOutOfTime          // with some lines found
	CouldNotReadAll       // some files could not be read
)

const (
	// maxHitBytes is the most that is kept of a line.
	maxHitBytes = 512
	// hitLead is how much of a line is kept before the words, when its start is
	// left out.
	hitLead = 160
)

// errEnough ends the reading of a search that found as much as was asked for.
var errEnough = errors.New("found enough")

// Search finds the lines that have words in them, taken literally and as match
// tells, in the files as they are now: the tracked ones and the others, but
// neither those that are ignored nor binary ones. It gives them to found as
// they come, in the order of the files.
//
// It ends with the most lines asked for, and once patience is over with those
// it has. When it has none by then it goes on to the first one, as nothing else
// would be of use.
func (r *Repo) Search(ctx context.Context, words string, most int, patience time.Duration, found func([]Hit)) (Ended, error) {
	// Several lines would be several searches to git.
	if strings.TrimSpace(words) == "" || strings.ContainsAny(words, "\n\x00") || most <= 0 {
		return SearchedAll, nil
	}
	args := []string{"grep", "-n", "-z", "-I", "-F", "--untracked", "--exclude-standard",
		// These would be as the settings of the user or of the repository have
		// them: a column is one more field, and submodules cannot be searched
		// together with files that are not tracked.
		"--no-column", "--no-color", "--no-recurse-submodules", "--no-textconv", "--full-name"}
	if !match.CaseCounts(words) {
		args = append(args, "-i")
	}
	c := r.cmd(append(args, "-e", words)...)
	// The case of letters other than those of ASCII depends on the language.
	c.Env = append(slices.Clone(c.Env), "LC_ALL=C")
	var unread string // what git says of files
	c.Stderr = &unread

	search, end := context.WithCancel(ctx)
	defer end()
	var any, late atomic.Bool
	full := false
	start := time.Now()
	defer time.AfterFunc(patience, func() {
		if any.Load() {
			late.Store(true)
			end()
		}
	}).Stop()
	err := run.Stream(search, c, func(stdout io.Reader) error {
		in, batch := bufio.NewReaderSize(stdout, 64<<10), []Hit(nil)
		tell := func() {
			if len(batch) > 0 {
				found(batch)
				batch = nil
			}
		}
		defer tell()
		for n := 0; ; {
			if in.Buffered() == 0 { // the next can take its time
				tell()
			}
			h, err := readHit(in, words)
			if err != nil {
				// What was cut off is no hit, and git tells why it ended.
				return nil
			}
			batch = append(batch, h)
			any.Store(true)
			if n++; n < most && time.Since(start) < patience {
				continue
			}
			tell()
			if _, err := in.Peek(1); err != nil {
				return nil
			}
			if n < most {
				late.Store(true)
			}
			full = true
			end()
			return errEnough
		}
	})
	switch {
	case ctx.Err() != nil:
		return SearchedAll, context.Cause(ctx)
	case late.Load():
		return RanOutOfTime, nil
	case full:
		return FoundMost, nil
	case err != nil && !exitedWith(err, 1): // which is that nothing was found
		return SearchedAll, err
	case unread != "":
		return CouldNotReadAll, nil
	}
	return SearchedAll, nil
}

// readHit reads one line of git grep: the path, the number and the line, which
// alone ends with a newline, as a path can have one in it.
func readHit(in *bufio.Reader, words string) (Hit, error) {
	path, err := in.ReadString(0)
	if err != nil {
		return Hit{}, err
	}
	number, err := in.ReadString(0)
	if err != nil {
		return Hit{}, err
	}
	n, err := strconv.Atoi(strings.TrimSuffix(number, "\x00"))
	if err != nil {
		return Hit{}, err
	}
	h := Hit{Path: strings.TrimSuffix(path, "\x00"), Line: n}
	h.Text, h.Cut, err = readAround(in, words)
	return h, err
}

// readAround reads a line to its end, and gives the part of it with words. A
// line can be as long as its file, so what is before that part is let go as it
// is read.
func readAround(in *bufio.Reader, words string) (part string, cut bool, err error) {
	var kept []byte
	seen := false
	for {
		chunk, rerr := in.ReadSlice('\n')
		ended := rerr == nil
		if rerr != nil && !errors.Is(rerr, bufio.ErrBufferFull) {
			return "", false, rerr
		}
		if len(kept) < maxHitBytes || !seen {
			kept = append(kept, chunk...)
		}
		if !seen {
			if at := match.Index(string(kept), words); at >= 0 {
				seen = true
				from := 0 // where the part starts in kept
				if at+len(words) > maxHitBytes || cut {
					from = max(at-hitLead, 0)
				}
				cut = cut || from > 0
				kept = kept[from:]
			} else if !ended {
				// The words can begin at the end of what was read.
				if drop := len(kept) - hitLead - len(words); drop > 0 {
					kept, cut = append([]byte(nil), kept[drop:]...), true
				}
			}
		}
		if ended {
			break
		}
	}
	kept = bytes.TrimRight(kept, "\r\n")
	if len(kept) > maxHitBytes {
		kept = kept[:maxHitBytes]
		// No half of a character at the end.
		for i := len(kept) - 1; i >= 0 && i >= len(kept)-utf8.UTFMax; i-- {
			if utf8.RuneStart(kept[i]) {
				if !utf8.FullRune(kept[i:]) {
					kept = kept[:i]
				}
				break
			}
		}
	}
	if cut { // nor at the start
		for i := 0; i < utf8.UTFMax-1 && len(kept) > 0 && !utf8.RuneStart(kept[0]); i++ {
			kept = kept[1:]
		}
	}
	return string(kept), cut, nil
}

// Locate is the full path of a file of the working tree, for another program to
// open. path is relative to the root. It fails for what is no regular file and,
// as ReadFile does, for a link that leads out of the repository. The error is
// fs.ErrNotExist when there is nothing.
func (r *Repo) Locate(path string) (string, error) {
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	fi, err := root.Stat(path)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", notRegular(path)
	}
	return filepath.Join(r.root, path), nil
}

// UserEditor is the editor that the settings of the user or of the system name
// for git, and empty when they name none. The settings of the repository are
// not looked at: what it names would run as the user.
func (r *Repo) UserEditor(ctx context.Context) (string, error) {
	for _, whose := range []string{"--global", "--system"} {
		out, err := r.git(ctx, "config", whose, "--includes", "--get", "core.editor")
		if e := strings.TrimSpace(out); e != "" && err == nil {
			return e, nil
		}
		if _, exited := run.ExitCode(err); err != nil && !exited {
			return "", err
		}
	}
	return "", nil
}
