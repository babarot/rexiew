package git

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/babarot/rexiew/internal/run"
)

// Places are the paths to look at to find out that the working tree changed.
// All are absolute.
type Places struct {
	// Files are the files a snapshot takes, tracked or not, each once. A
	// repository inside this one is a single entry, its folder.
	Files []string
	// Dirs are the folders a new file could appear in: the root, those with a
	// file of Files, the empty ones and those with only ignored files. The
	// ignored ones are left out.
	Dirs []string
	// Rules are the files besides Files that decide what is in Files: the
	// index and the lists of what to ignore. Some may not exist.
	Rules []string
}

// Places asks git which files and folders there are now.
func (r *Repo) Places(ctx context.Context) (Places, error) {
	// A file in conflict is in the index up to three times.
	paths, err := r.lsFiles(ctx, "--cached", "--others", "--exclude-standard", "--deduplicate")
	if err != nil {
		return Places{}, err
	}
	untracked, err := r.untrackedDirs(ctx)
	if err != nil {
		return Places{}, err
	}
	p := Places{
		Files: make([]string, 0, len(paths)),
		Dirs:  []string{r.root},
		Rules: []string{r.index, filepath.Join(r.common, "info", "exclude")},
	}
	seen := map[string]bool{r.root: true}
	addDir := func(dir string) {
		for ; !seen[dir]; dir = filepath.Dir(dir) {
			seen[dir] = true
			p.Dirs = append(p.Dirs, dir)
		}
	}
	listed := map[string]bool{}
	for _, name := range paths {
		if name == ".gitignore" || strings.HasSuffix(name, "/.gitignore") {
			listed[filepath.Join(r.root, name)] = true
		}
		path := filepath.Join(r.root, name) // drops the slash after a nested repository
		p.Files = append(p.Files, path)
		addDir(filepath.Dir(path))
	}
	for _, name := range untracked {
		addDir(filepath.Join(r.root, name))
	}
	// A .gitignore can be ignored itself, and still counts.
	for _, dir := range p.Dirs {
		path := filepath.Join(dir, ".gitignore")
		if listed[path] {
			continue
		}
		if _, err := os.Lstat(path); err == nil {
			p.Rules = append(p.Rules, path)
		}
	}
	return p, nil
}

// untrackedDirs are the folders with no tracked file that are not ignored,
// relative to the root. Git lists no file for one that is empty or has only
// ignored files.
func (r *Repo) untrackedDirs(ctx context.Context) ([]string, error) {
	// This gives only the topmost ones.
	top, err := r.lsFiles(ctx, "--others", "--directory", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var level, dirs []string
	for _, name := range top {
		if dir, ok := strings.CutSuffix(name, "/"); ok {
			level = append(level, dir)
		}
	}
	for len(level) > 0 {
		dirs = append(dirs, level...)
		var below []string
		for _, dir := range level {
			path := filepath.Join(r.root, dir)
			if isRepository(path) {
				continue
			}
			// One that cannot be read, or is gone by now, has nothing to add.
			entries, _ := os.ReadDir(path)
			for _, e := range entries {
				if e.IsDir() && e.Name() != ".git" {
					below = append(below, dir+"/"+e.Name())
				}
			}
		}
		// Asked at each level, so that nothing in an ignored folder is read.
		if level, err = r.notIgnored(ctx, below); err != nil {
			return nil, err
		}
	}
	return dirs, nil
}

// isRepository tells whether dir is the top of a repository of its own. A
// folder that is only called .git does not make it one for git.
func isRepository(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil || !fi.IsDir() {
		return err == nil
	}
	_, err = os.Lstat(filepath.Join(dir, ".git", "HEAD"))
	return err == nil
}

// notIgnored is paths, relative to the root, without the ignored ones.
func (r *Repo) notIgnored(ctx context.Context, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	// Without the ./ a name that starts with a colon would be a pattern.
	c := r.cmd("check-ignore", "-z", "--stdin")
	c.Stdin = strings.NewReader("./" + strings.Join(paths, "\x00./"))
	out, err := run.Output(ctx, c)
	if exitedWith(err, 1) {
		return paths, nil // none is ignored
	}
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for p := range strings.SplitSeq(string(out), "\x00") {
		ignored[p] = true
	}
	var kept []string
	for _, p := range paths {
		if !ignored["./"+p] {
			kept = append(kept, p)
		}
	}
	return kept, nil
}

func (r *Repo) lsFiles(ctx context.Context, args ...string) ([]string, error) {
	out, err := r.git(ctx, append([]string{"ls-files", "-z"}, args...)...)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), nil
}

// RefFiles are the files git writes when HEAD, the branch it is on or the
// settings of the repository change, and when it fetches. They are absolute,
// and some may not exist. It does not run git, and is to be called again each
// time, since HEAD can be on another branch by then. revs are names of other
// commits, as "origin/main", which files are given for as well.
func (r *Repo) RefFiles(revs ...string) []string {
	files := append(headFiles(r.gitDir, r.common),
		filepath.Join(r.common, "config"),
		filepath.Join(r.gitDir, "config.worktree"),
		// Each worktree has its own, for the fetches made in it. The refs a
		// fetch in the main one brings are shared.
		filepath.Join(r.gitDir, "FETCH_HEAD"),
		filepath.Join(r.common, "FETCH_HEAD"),
	)
	for _, rev := range revs {
		// What comes after it, as in "main~2", is counted from there.
		if i := strings.IndexAny(rev, "~^@:"); i >= 0 {
			rev = rev[:i]
		}
		// A name that leads out of the folder is no ref.
		name, err := filepath.Localize(rev)
		if err != nil {
			continue
		}
		// Those git looks for. Refs in the other formats are in files that
		// are among the ones above.
		for _, dir := range []string{"", "refs", "refs/tags", "refs/heads", "refs/remotes"} {
			files = append(files, filepath.Join(r.common, dir, name))
		}
	}
	return files
}

// PushFiles are what git writes when the branch that is checked out is pushed, or
// when what is known of the remotes changes: the folders of their branches, and
// the file of the branch in each. As RefFiles they are to be asked for each time.
func (r *Repo) PushFiles() []string {
	remotes := filepath.Join(r.common, "refs", "remotes")
	files := []string{remotes}
	name := ""
	if ref, ok := strings.CutPrefix(readLine(filepath.Join(r.gitDir, "HEAD")), "ref: refs/heads/"); ok {
		if n, err := filepath.Localize(ref); err == nil {
			name = n
		}
	}
	dirs, _ := os.ReadDir(remotes) // there is none before the first fetch
	for _, d := range dirs {
		dir := filepath.Join(remotes, d.Name())
		// A push under another name leaves its mark in the time of the folder.
		files = append(files, dir)
		if name != "" {
			files = append(files, filepath.Join(dir, name))
		}
	}
	return files
}

// NestedRefFiles are the files git writes when the commit checked out changes
// in the repository whose working tree is dir. There are none when dir is not
// the top of one. It is for a repository inside another, which takes only
// that commit into account, and runs no git, as there can be many.
func NestedRefFiles(dir string) []string {
	gitDir := filepath.Join(dir, ".git")
	fi, err := os.Stat(gitDir)
	if err != nil {
		return nil
	}
	if !fi.IsDir() {
		// A submodule or a linked worktree has a file that says where it is.
		to, ok := strings.CutPrefix(readLine(gitDir), "gitdir: ")
		if !ok {
			return nil
		}
		gitDir = absoluteFrom(dir, to)
	}
	common := gitDir
	if to := readLine(filepath.Join(gitDir, "commondir")); to != "" {
		common = absoluteFrom(gitDir, to)
	}
	return headFiles(gitDir, common)
}

// headFiles are the files that tell which commit is checked out. gitDir is
// that of the worktree, and common the one its repository shares.
func headFiles(gitDir, common string) []string {
	head := filepath.Join(gitDir, "HEAD")
	files := []string{
		head,
		filepath.Join(gitDir, "logs", "HEAD"),
		filepath.Join(common, "packed-refs"),
		// With the reftable format, all refs are in tables, and each worktree
		// has one for its own HEAD.
		filepath.Join(common, "reftable", "tables.list"),
	}
	if gitDir != common {
		files = append(files, filepath.Join(gitDir, "reftable", "tables.list"))
	}
	if ref, ok := strings.CutPrefix(readLine(head), "ref: "); ok {
		// A name that leads out of the folder is no ref.
		if ref, err := filepath.Localize(ref); err == nil {
			files = append(files, filepath.Join(common, ref))
		}
	}
	return files
}

// readLine is what a small file of git has, without the final newline, or
// nothing when it cannot be read.
func readLine(path string) string {
	line, _ := readSmall(path)
	return line
}

var errNotRegular = errors.New("not a regular file")

// smallFile is how much of a small file is read.
const smallFile = 64 << 10

// readSmall is readLine with the reason. The path can come from a repository
// that someone else made, so it can be something that hangs or never ends.
func readSmall(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|run.NonBlock, 0)
	if err != nil {
		return "", err
	}
	return readRegular(f)
}

// readRegular reads the start of f, when it is a regular file, and closes it.
func readRegular(f *os.File) (string, error) {
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err != nil {
		return "", err
	} else if !fi.Mode().IsRegular() {
		return "", errNotRegular
	}
	b, err := io.ReadAll(io.LimitReader(f, smallFile))
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(b), "\r\n"), nil
}

func absoluteFrom(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}
