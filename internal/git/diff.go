package git

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/run"
)

// Status is what happened to a file, as the letter git uses for it.
type Status byte

// The statuses a File can have. A file that became another kind, such as a
// link, is Modified.
const (
	Added    Status = 'A'
	Modified Status = 'M'
	Deleted  Status = 'D'
	Renamed  Status = 'R'
)

func (s Status) String() string { return string(rune(s)) }

// Skip is why the texts of a file are left out.
type Skip int

// The reasons to leave out the texts. A file over a limit is not read, so
// whether it is binary is not known.
const (
	NotSkipped   Skip = iota
	Binary            // it has a NUL
	TooManyBytes      // it is over MaxFileBytes
	TooManyLines      // it is over MaxFileLines
	NoRoom            // the files before it took up MaxDiffBytes
)

// The limits that keep a large change from filling the memory.
const (
	MaxFileBytes = 2_000_000 // of one version of a file
	MaxFileLines = 50_000    // of one version of a file
	MaxDiffBytes = 128 << 20 // of both versions of all files
	MaxFiles     = 20_000    // that differ
)

// limits are the limits a Repo works with, which a test can lower.
type limits struct {
	diffBytes int64
	files     int
}

var defaultLimits = limits{diffBytes: MaxDiffBytes, files: MaxFiles}

// Content is what a file has in it. When the text is left out, it is empty
// and the rest tells about it what is known.
type Content struct {
	Text  string
	Size  int64 // in bytes
	Lines int   // 0 when the file was not read
}

// Version is a file in one of the two trees. It is the zero Version in the
// tree that does not have the file.
type Version struct {
	Content
	Mode string // as git writes it, such as 100644
	// ID changes with the content. Two files with the same IDs in the old and
	// the new tree have the same difference.
	ID string
}

// File is a file that differs between two trees. A submodule has the one line
// "Subproject commit <ID>" as its text, and a symbolic link its target.
type File struct {
	Path     string
	OldPath  string // of a renamed file only
	Status   Status
	Old, New Version
	// Skip is why both texts are left out, even when only one of them is
	// the reason.
	Skip Skip
}

// TooManyFilesError tells that more files differ than can be shown.
type TooManyFilesError struct {
	Count int
}

func (e *TooManyFilesError) Error() string {
	return fmt.Sprintf("%d files changed: too many to show", e.Count)
}

const (
	gitlink  = "160000" // the mode of a submodule
	modeNone = "000000" // the mode in the tree that does not have the file

	typeChanged = 'T'
)

// Diff is the files that differ between two trees, sorted by path, with the
// full texts of both versions. The error is a *TooManyFilesError when more
// than MaxFiles do. A version that the last Diff has read is not read again.
func (r *Repo) Diff(ctx context.Context, from, to Tree) ([]File, error) {
	var files []File
	count := 0
	c := r.cmd("diff", "--raw", "-z", "--no-abbrev", "--find-renames",
		// The user's settings could leave these out.
		"--ignore-submodules=none", "--no-relative",
		"--end-of-options", string(from), string(to), "--")
	err := run.Stream(ctx, c, func(out io.Reader) error {
		br := bufio.NewReader(out)
		for {
			f, err := readRaw(br)
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			if count++; count <= r.limits.files {
				files = append(files, f)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if count > r.limits.files {
		return nil, &TooManyFilesError{Count: count}
	}
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	if err := r.fill(ctx, files); err != nil {
		return nil, err
	}
	return files, nil
}

// readRaw reads one file of git diff --raw -z: ":<old mode> <new mode> <old
// ID> <new ID> <status>" and its path, each ending with a NUL. A renamed file
// has the old path and the new one. The error is io.EOF after the last.
func readRaw(br *bufio.Reader) (File, error) {
	head, err := br.ReadString(0)
	if err != nil {
		if head == "" && errors.Is(err, io.EOF) {
			return File{}, io.EOF
		}
		return File{}, errCut(err)
	}
	m := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(head, ":"), "\x00"))
	if len(m) != 5 {
		return File{}, fmt.Errorf("unexpected output %q", head)
	}
	f := File{Status: Status(m[4][0]), Old: version(m[0], m[2]), New: version(m[1], m[3])}
	if f.Status == typeChanged {
		f.Status = Modified
	}
	if f.Status == Renamed {
		if f.OldPath, err = br.ReadString(0); err != nil {
			return File{}, errCut(err)
		}
		f.OldPath = strings.TrimSuffix(f.OldPath, "\x00")
	}
	if f.Path, err = br.ReadString(0); err != nil {
		return File{}, errCut(err)
	}
	f.Path = strings.TrimSuffix(f.Path, "\x00")
	return f, nil
}

func version(mode, id string) Version {
	if mode == modeNone {
		return Version{}
	}
	v := Version{Mode: mode, ID: id}
	if mode == gitlink {
		v.Text = "Subproject commit " + id + "\n"
		v.Size, v.Lines = int64(len(v.Text)), 1
	}
	return v
}

// errCut is the error of output that ends in the middle.
func errCut(err error) error {
	if errors.Is(err, io.EOF) {
		return errors.New("its output was cut short")
	}
	return err
}
