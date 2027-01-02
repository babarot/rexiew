package git

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/run"
)

// brief is a File without the IDs and with the rest in one line, to compare.
func brief(f File) string {
	side := func(v Version) string {
		if v == (Version{}) {
			return "none"
		}
		return fmt.Sprintf("%s %q %d/%d", v.Mode, v.Text, v.Size, v.Lines)
	}
	s := f.Status.String() + " "
	if f.OldPath != "" {
		s += f.OldPath + " -> "
	}
	s += f.Path + ": " + side(f.Old) + " | " + side(f.New)
	if f.Skip != NotSkipped {
		s += fmt.Sprintf(" skip %d", f.Skip)
	}
	return s
}

func TestDiffKindsOfFiles(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	same := "one\ntwo\nthree\nfour\nfive\n"
	gittest.Write(t, dir, "mode.sh", "echo\n")
	gittest.Write(t, dir, "dir", "a file\n")
	gittest.Write(t, dir, "type", "a file\n")
	gittest.Write(t, dir, "moved.txt", same)
	gittest.Write(t, dir, "moved-edited.txt", same+"six\n")
	gittest.Commit(t, dir, "files")

	outside := filepath.ToSlash(t.TempDir())
	symlink(t, outside, filepath.Join(dir, "link"))
	if err := os.Chmod(filepath.Join(dir, "mode.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	remove(t, filepath.Join(dir, "dir"))
	gittest.Write(t, dir, "dir/in", "in\n")
	remove(t, filepath.Join(dir, "type"))
	symlink(t, "a.txt", filepath.Join(dir, "type"))
	remove(t, filepath.Join(dir, "moved.txt"))
	gittest.Write(t, dir, "to/moved.txt", same)
	remove(t, filepath.Join(dir, "moved-edited.txt"))
	gittest.Write(t, dir, "to/edited.txt", same+"seven\n")
	gittest.Write(t, dir, "crlf", "a\r\nb\r\n")
	gittest.Write(t, dir, "empty", "")
	gittest.Write(t, dir, "no-newline", "x\nend")

	var got []string
	for _, f := range diff(t, r, head(t, r), snapshot(t, r)) {
		got = append(got, brief(f))
	}
	want := []string{
		`A crlf: none | 100644 "a\r\nb\r\n" 6/2`,
		`D dir: 100644 "a file\n" 7/1 | none`,
		`A dir/in: none | 100644 "in\n" 3/1`,
		`A empty: none | 100644 "" 0/0`,
		fmt.Sprintf(`A link: none | 120000 %q %d/1`, outside, len(outside)),
		`M mode.sh: 100644 "echo\n" 5/1 | 100755 "echo\n" 5/1`,
		`A no-newline: none | 100644 "x\nend" 5/2`,
		fmt.Sprintf(`R moved-edited.txt -> to/edited.txt: 100644 %q 28/6 | 100644 %q 30/6`, same+"six\n", same+"seven\n"),
		fmt.Sprintf(`R moved.txt -> to/moved.txt: 100644 %q 24/5 | 100644 %q 24/5`, same, same),
		`M type: 100644 "a file\n" 7/1 | 120000 "a.txt" 5/1`,
	}
	if runtime.GOOS == "windows" { // a file has no such mode there
		want = slices.DeleteFunc(want, func(s string) bool { return strings.HasPrefix(s, "M mode.sh") })
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDiffSubmodule(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	one, two := strings.Repeat("1", 40), strings.Repeat("2", 40)
	set := func(id string) Tree {
		t.Helper()
		gittest.Git(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+id+",sub")
		return Tree(strings.TrimSpace(gittest.Git(t, dir, "write-tree")))
	}
	got := diff(t, r, set(one), set(two))
	if len(got) != 1 || brief(got[0]) != fmt.Sprintf(`M sub: 160000 "Subproject commit %s\n" 59/1 | 160000 "Subproject commit %s\n" 59/1`, one, two) {
		t.Errorf("got %+v, want sub from %s to %s", got, one, two)
	}
}

func TestDiffHostilePaths(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	want := map[string]string{}
	for i, p := range []string{
		"-n", "--output=x", "-", ":(glob)x", ":100644", "tab\tname", "new\nline", "end\n",
		`say "hi"`, `back\slash`, "ünï cödé", " spaces ", "*", "[a]", "esc\x1b[31m", "zero\u200bwidth", "\xff\xfe",
	} {
		if runtime.GOOS == "windows" && (strings.HasSuffix(p, " ") || !utf8.ValidString(p)) {
			continue // it makes another name of it
		}
		text := fmt.Sprintf("%d\n", i)
		if err := os.WriteFile(filepath.Join(dir, p), []byte(text), 0o644); err != nil {
			t.Logf("this file system has no %q: %v", p, err) // macOS wants UTF-8
			continue
		}
		want[p] = text
	}
	got := map[string]string{}
	for p, f := range uncommitted(t, r) {
		got[p] = f.New.Text
		if c, _, err := r.ReadFile(p); c.Text != f.New.Text || err != nil {
			t.Errorf("ReadFile(%q) = %q, %v; want %q", p, c.Text, err, f.New.Text)
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

// The limits are for each version of a file, and are met exactly.
func TestLimitsOfOneFile(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	bytesOK := strings.Repeat("x", MaxFileBytes-1) + "\n"
	linesOK := strings.Repeat("x\n", MaxFileLines)
	for _, p := range []string{"bytes-grow", "bytes-shrink"} {
		gittest.Write(t, dir, p, map[string]string{"bytes-grow": bytesOK, "bytes-shrink": bytesOK + "x"}[p])
	}
	gittest.Write(t, dir, "lines-grow", linesOK)
	gittest.Write(t, dir, "was-binary", "a\x00b")
	gittest.Commit(t, dir, "base")

	gittest.Write(t, dir, "bytes-grow", bytesOK+"x")
	gittest.Write(t, dir, "bytes-shrink", bytesOK)
	gittest.Write(t, dir, "lines-grow", linesOK+"x")
	gittest.Write(t, dir, "was-binary", "text\n")
	gittest.Write(t, dir, "bytes-ok", bytesOK)
	gittest.Write(t, dir, "lines-ok", linesOK)
	gittest.Write(t, dir, "binary", "a\x00b")
	// Git itself looks for a NUL in the first 8,000 bytes only.
	gittest.Write(t, dir, "binary-late", strings.Repeat("x", 9000)+"\x00")
	gittest.Write(t, dir, "small", "after\n")

	for range 2 { // the second time from what the first has read
		got := uncommitted(t, r)
		for _, tt := range []struct {
			path             string
			skip             Skip
			oldSize, newSize int64
			oldLine, newLine int
		}{
			{"bytes-grow", TooManyBytes, MaxFileBytes, MaxFileBytes + 1, 0, 0},
			{"bytes-shrink", TooManyBytes, MaxFileBytes + 1, MaxFileBytes, 0, 0},
			{"lines-grow", TooManyLines, 2 * MaxFileLines, 2*MaxFileLines + 1, MaxFileLines, MaxFileLines + 1},
			{"was-binary", Binary, 3, 5, 1, 1},
			{"bytes-ok", NotSkipped, 0, MaxFileBytes, 0, 1},
			{"lines-ok", NotSkipped, 0, 2 * MaxFileLines, 0, MaxFileLines},
			{"binary", Binary, 0, 3, 0, 1},
			{"binary-late", Binary, 0, 9001, 0, 1},
			{"small", NotSkipped, 0, 6, 0, 1},
		} {
			f := got[tt.path]
			if f.Skip != tt.skip || f.Old.Size != tt.oldSize || f.New.Size != tt.newSize || f.Old.Lines != tt.oldLine || f.New.Lines != tt.newLine {
				t.Errorf("%s: skip %d, sizes %d and %d, lines %d and %d; want %+v",
					tt.path, f.Skip, f.Old.Size, f.New.Size, f.Old.Lines, f.New.Lines, tt)
			}
			if shown := f.Old.Text != "" || f.New.Text != ""; shown != (tt.skip == NotSkipped) {
				t.Errorf("%s: has a text is %v with skip %d", tt.path, shown, f.Skip)
			}
			c, skip, err := r.ReadFile(tt.path)
			wantSkip := tt.skip
			if tt.path == "bytes-shrink" || tt.path == "was-binary" {
				wantSkip = NotSkipped // only the old version is over
			}
			if skip != wantSkip || c.Size != tt.newSize || err != nil || (c.Text == "") != (wantSkip != NotSkipped) {
				t.Errorf("ReadFile(%s) = %d bytes of %d, skip %d, %v; want skip %d and size %d",
					tt.path, len(c.Text), c.Size, skip, err, wantSkip, tt.newSize)
			}
		}
	}
}

// The files left out for the whole of a diff are the same each time, whatever
// was read before, and a smaller one after them still fits.
func TestLimitOfTheWholeDiff(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	big := strings.Repeat("x", 999) + "\n"
	for _, p := range []string{"big1", "big2", "big3"} {
		gittest.Write(t, dir, p, big)
	}
	gittest.Write(t, dir, "small", "s\n")
	r.limits.diffBytes = 2100
	check := func(want map[string]Skip) {
		t.Helper()
		got := map[string]Skip{}
		for p, f := range uncommitted(t, r) {
			got[p] = f.Skip
			if (f.New.Text == "") != (f.Skip != NotSkipped) || f.New.Size == 0 {
				t.Errorf("%s: %d bytes of text, size %d, skip %d", p, len(f.New.Text), f.New.Size, f.Skip)
			}
		}
		if !maps.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	// All three have the same content, but each takes its room.
	for range 2 {
		check(map[string]Skip{"big1": NotSkipped, "big2": NotSkipped, "big3": NoRoom, "small": NotSkipped})
	}
	gittest.Write(t, dir, "big3", "y"+big)
	check(map[string]Skip{"big1": NotSkipped, "big2": NotSkipped, "big3": NoRoom, "small": NotSkipped})
	remove(t, filepath.Join(dir, "big1"))
	check(map[string]Skip{"big2": NotSkipped, "big3": NotSkipped, "small": NotSkipped})
	gittest.Write(t, dir, "big1", "z"+big)
	check(map[string]Skip{"big1": NotSkipped, "big2": NotSkipped, "big3": NoRoom, "small": NotSkipped})
	for id, b := range r.blobs {
		if !b.wanted && b.Text != "" {
			t.Errorf("the text of %s stays in memory though no file shows it", id)
		}
	}
}

// Over the limit only the number is known, and it is the right one with
// renames too, which have two paths.
func TestTooManyFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gittest.Init(t, dir)
	const renamed, added = 5, MaxFiles
	colon := ":"
	if runtime.GOOS == "windows" {
		colon = "" // git takes none in a name there
	}
	var b strings.Builder
	b.WriteString("blob\nmark :1\ndata 2\nx\n\n")
	for i := range renamed {
		text := fmt.Sprintf("file %d\nwith some text\n", i)
		fmt.Fprintf(&b, "blob\nmark :%d\ndata %d\n%s\n", i+2, len(text), text)
	}
	b.WriteString("commit refs/heads/main\ncommitter a <a@example.com> 0 +0000\ndata 4\nold\n")
	for i := range renamed {
		fmt.Fprintf(&b, "M 100644 :%d old/%d\n", i+2, i)
	}
	b.WriteString("commit refs/heads/main\ncommitter a <a@example.com> 1 +0000\ndata 4\nnew\n")
	for i := range renamed {
		fmt.Fprintf(&b, "R old/%d %s%d\n", i, colon+"new", i)
	}
	for i := range added {
		fmt.Fprintf(&b, "M 100644 :1 %s%d\n", colon+"added", i)
	}
	gittest.GitInput(t, dir, b.String(), "fast-import", "--quiet")
	r := open(t, dir)
	from, err := r.ParentTree(t.Context(), "main")
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Diff(t.Context(), from, head(t, r))
	if e, ok := errors.AsType[*TooManyFilesError](err); !ok || e.Count != renamed+added {
		t.Errorf("got %v, want a TooManyFilesError with %d", err, renamed+added)
	}
	r.limits.files = renamed + added
	if files := diff(t, r, from, head(t, r)); len(files) != renamed+added {
		t.Errorf("%d files at the limit, want %d", len(files), renamed+added)
	}
}

// Many files are read by several gits, and each text must land in its file.
func TestDiffManyFiles(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	const n = 600
	name := func(i int) string { return fmt.Sprintf("many/%03d", i) }
	text := func(v string, i int) string { return strings.Repeat(fmt.Sprintf("%s %d\n", v, i), i%50+1) }
	for i := range n {
		gittest.Write(t, dir, name(i), text("old", i))
	}
	gittest.Commit(t, dir, "many")
	for i := range n {
		gittest.Write(t, dir, name(i), text("new", i))
	}
	got := uncommitted(t, r)
	for i := range n {
		if f := got[name(i)]; f.Old.Text != text("old", i) || f.New.Text != text("new", i) {
			t.Fatalf("%s: got %q and %q", name(i), f.Old.Text, f.New.Text)
		}
	}
}

// counted is a git that writes the objects it is asked to read to the file
// read, and counts its cat-file runs.
func counted(t *testing.T) (r *Repo, dir string, read func() []string) {
	t.Helper()
	env, bin := fakeGit(t, `case "$*" in "cat-file --batch "*) tee -a "$D/read" | "$GIT" "$@"; exit ;; esac
exec "$GIT" "$@"
`)
	r, dir = repoEnv(t, env)
	log := filepath.Join(bin, "read")
	return r, dir, func() []string {
		t.Helper()
		b, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.WriteFile(log, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return strings.Fields(string(b))
	}
}

func TestDiffReadsOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	r, dir, read := counted(t)
	gittest.Write(t, dir, "a.txt", "one\ntwo\n")
	gittest.Write(t, dir, "b.txt", "bee\nbuzz\n")
	gittest.Write(t, dir, "copy.txt", "bee\nbuzz\n")
	gittest.Write(t, dir, "bin", "\x00")
	gittest.Write(t, dir, "large", strings.Repeat("x", MaxFileBytes+1))

	first := uncommitted(t, r)
	if got := read(); len(got) != 5 || slices.Contains(got, first["large"].New.ID) {
		t.Errorf("the first Diff read %q, want 5 objects, each once and none too large", got)
	}
	uncommitted(t, r)
	if got := read(); len(got) != 0 {
		t.Errorf("the same Diff again read %q, want nothing", got)
	}
	gittest.Write(t, dir, "a.txt", "one\ntwo\nthree\n")
	f := uncommitted(t, r)["a.txt"]
	if got := read(); !slices.Equal(got, []string{f.New.ID}) || f.Old.Text != "one\n" || f.New.Text != "one\ntwo\nthree\n" {
		t.Errorf("after an edit Diff read %q and gives %+v, want only the new a.txt read", got, f)
	}
}

// A text that cannot be read must not be shown as an empty one.
func TestDiffMissingObject(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	id := revParse(t, dir, "HEAD:b.txt")
	gittest.Write(t, dir, "b.txt", "changed\n")
	from, to := head(t, r), snapshot(t, r)
	remove(t, filepath.Join(dir, ".git", "objects", id[:2], id[2:]))
	if files, err := r.Diff(t.Context(), from, to); err == nil || !strings.Contains(err.Error(), id) {
		t.Errorf("got %+v, %v; want an error that names the object", files, err)
	}
}

func TestDiffStops(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"diff", "--batch-check", "--batch "} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			env, bin := fakeGit(t, `case "$*" in *"`+mode+`"*) echo > "$D/started"; exec sleep 20 ;; esac
exec "$GIT" "$@"
`)
			r, dir := repoEnv(t, env)
			gittest.Write(t, dir, "a.txt", "two\n")
			from, to := head(t, r), snapshot(t, r)
			errScope := errors.New("the scope changed")
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			done := make(chan error, 1)
			go func() {
				_, err := r.Diff(ctx, from, to)
				done <- err
			}()
			waitFor(t, filepath.Join(bin, "started"))
			cancel(errScope)
			err := <-done
			if _, exited := run.ExitCode(err); !errors.Is(err, errScope) || !strings.HasSuffix(err.Error(), ": stopped: the scope changed") || exited {
				t.Errorf("got %v, want why it was stopped", err)
			}
		})
	}
}

// Two at once, as when the scope changes while a reload runs.
func TestDiffAtTheSameTime(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "a.txt", "two\n")
	from, to := head(t, r), snapshot(t, r)
	base, err := r.MergeBaseTree(t.Context(), "main")
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error)
	for i := range 6 {
		go func() {
			f, want := from, "Ma.txt"
			if i%2 == 1 {
				f, want = base, "Ma.txt Ab.txt"
			}
			files, err := r.Diff(t.Context(), f, to)
			if err == nil && (names(files) != want || files[0].New.Text != "two\n") {
				err = fmt.Errorf("got %+v, want %s", files, want)
			}
			errs <- err
		}()
	}
	for range 6 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}
