package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/gittest"
)

func search(t *testing.T, r *Repo, words string, most int) (hits []Hit, more bool) {
	t.Helper()
	how, err := r.Search(t.Context(), words, most, time.Minute, func(h []Hit) { hits = append(hits, h...) })
	if err != nil {
		t.Fatalf("Search(%q): %v", words, err)
	}
	return hits, how != SearchedAll
}

func foundAt(hits []Hit) string {
	var out []string
	for _, h := range hits {
		out = append(out, fmt.Sprintf("%s:%d", h.Path, h.Line))
	}
	return strings.Join(out, " ")
}

// The words are text: neither a pattern, nor an option, nor a path.
func TestSearchTakesWordsLiterally(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "x.txt", "a.c\nabc\n--help\n-e x\n$(id)\nTotal\ntotal\n日本語 Total\n\\n\n:(top)\n")
	for words, want := range map[string]string{
		"a.c": "x.txt:1", "--help": "x.txt:3", "-e x": "x.txt:4", "$(id)": "x.txt:5",
		"total": "x.txt:6 x.txt:7 x.txt:8", "Total": "x.txt:6 x.txt:8", "語 t": "x.txt:8", `\n`: "x.txt:9", ":(top)": "x.txt:10",
		"gone": "", " ": "", "": "", "a.c\nabc": "", "a\x00": "",
	} {
		if hits, _ := search(t, r, words, 100); foundAt(hits) != want {
			t.Errorf("%q is at %q, want %q", words, foundAt(hits), want)
		}
	}
}

func TestSearchFiles(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	odd := "a\nb"
	if runtime.GOOS == "windows" {
		odd = "a b" // no name has a new line there
	}
	for _, name := range []string{"tracked", "gone", "ignored", "new/one", odd, "-c", "+!sh", "日本"} {
		gittest.Write(t, dir, name, "needle\n")
	}
	gittest.Write(t, dir, "binary", "needle\x00\n")
	gittest.Write(t, dir, ".gitignore", "ignored\n")
	gittest.Git(t, dir, "add", "tracked", "gone")
	gittest.Git(t, dir, "commit", "-qm", "x")
	if err := os.Remove(filepath.Join(dir, "gone")); err != nil {
		t.Fatal(err)
	}
	gittest.Write(t, dir, "tracked", "\nneedle\n") // as it is now, not as it was
	gittest.Init(t, filepath.Join(dir, "nested"))
	gittest.Write(t, dir, "nested/x", "needle\n")
	// What the repository sets for git grep changes nothing.
	for _, kv := range [][2]string{{"grep.column", "true"}, {"grep.patternType", "perl"}, {"color.ui", "always"},
		{"submodule.recurse", "true"}, {"grep.fullName", "false"}, {"grep.lineNumber", "false"}} {
		gittest.Git(t, dir, "config", kv[0], kv[1])
	}
	hits, more := search(t, r, "needle", 100)
	got := strings.Split(foundAt(hits), " ")
	slices.Sort(got)
	if want := []string{"+!sh:1", "-c:1", odd + ":1", "new/one:1", "tracked:2", "日本:1"}; !slices.Equal(got, want) || more {
		t.Errorf("found in %q (more: %v), want %q", got, more, want)
	}
}

// TestSearchCouldNotRead does not say that there is nothing when a file was not
// looked at.
func TestSearchCouldNotRead(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "closed", "needle\n")
	if err := os.Chmod(filepath.Join(dir, "closed"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(filepath.Join(dir, "closed")); err == nil {
		t.Skip("this user can read every file")
	}
	how, err := r.Search(t.Context(), "needle", 10, time.Minute, func(h []Hit) { t.Errorf("found %v", h) })
	if how != CouldNotReadAll || err != nil {
		t.Errorf("it ended by %v, %v; want %v", how, err, CouldNotReadAll)
	}
	gittest.Write(t, dir, "open", "needle\n")
	var hits []Hit
	how, err = r.Search(t.Context(), "needle", 10, time.Minute, func(h []Hit) { hits = append(hits, h...) })
	if how != CouldNotReadAll || err != nil || foundAt(hits) != "open:1" {
		t.Errorf("with a hit it ended by %v, %v at %q; want %v", how, err, foundAt(hits), CouldNotReadAll)
	}
}

func TestSearchLimits(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "many", strings.Repeat("needle\n", 300))
	if hits, more := search(t, r, "needle", 200); len(hits) != 200 || !more {
		t.Errorf("%d hits, more: %v; want 200 and more", len(hits), more)
	}
	if hits, more := search(t, r, "needle", 300); len(hits) != 300 || more {
		t.Errorf("%d hits, more: %v; want all 300", len(hits), more)
	}
	// Patience that is over at once still gives the first one.
	var hits []Hit
	how, err := r.Search(t.Context(), "needle", 200, 0, func(h []Hit) { hits = append(hits, h...) })
	if len(hits) != 1 || how != RanOutOfTime || err != nil {
		t.Errorf("without patience %d hits, ended by %v, %v; want the first one", len(hits), how, err)
	}
	why := errors.New("closed")
	ctx, end := context.WithCancelCause(t.Context())
	end(why)
	if _, err := r.Search(ctx, "needle", 200, time.Minute, func([]Hit) {}); !errors.Is(err, why) {
		t.Errorf("a search that was ended gives %v, want its cause", err)
	}
}

// Of a line as long as its file only the part with the words is kept.
func TestSearchLongLines(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	far := strings.Repeat("あ", 100_000)
	gittest.Write(t, dir, "long", far+"needle"+far+"\nneedle"+far+"\r\nshort needle\r\n")
	gittest.Write(t, dir, "zz-edge", strings.Repeat("x", 64<<10-len("zz-edge")-1-2-3)+"needle\n") // over the end of a read
	hits, _ := search(t, r, "needle", 100)
	if foundAt(hits) != "long:1 long:2 long:3 zz-edge:1" {
		t.Fatalf("found at %q", foundAt(hits))
	}
	for i, h := range hits {
		if len(h.Text) > maxHitBytes || !utf8.ValidString(h.Text) || !strings.Contains(h.Text, "needle") {
			t.Errorf("hit %d is %d bytes, valid: %v: %q", i, len(h.Text), utf8.ValidString(h.Text), h.Text)
		}
	}
	if !hits[0].Cut || hits[1].Cut || hits[2].Cut || !hits[3].Cut || hits[2].Text != "short needle" {
		t.Errorf("got %+v", hits[2])
	}
}

func TestLocate(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, filepath.Dir(dir), "secret", "secret\n")
	symlink(t, "../secret", filepath.Join(dir, "out"))
	symlink(t, "a.txt", filepath.Join(dir, "in"))
	for path, ok := range map[string]bool{"a.txt": true, "in": true, "out": false, "../secret": false, ".": false, "gone": false} {
		full, err := r.Locate(path)
		if (err == nil) != ok || ok && full != filepath.Join(r.Root(), path) {
			t.Errorf("Locate(%q) = %q, %v", path, full, err)
		}
	}
	if _, err := r.Locate("gone"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file that is gone gives %v", err)
	}
}

// The repository under review must not choose what runs.
func TestUserEditorIsNotOfTheRepository(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Git(t, dir, "config", "core.editor", "evil")
	gittest.Git(t, dir, "config", "extensions.worktreeConfig", "true")
	gittest.Git(t, dir, "config", "--worktree", "core.editor", "evil")
	if e, err := r.UserEditor(t.Context()); e != "" || err != nil {
		t.Errorf("the editor is %q, %v; want none", e, err)
	}
	mine := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(mine, []byte("[core]\n\teditor = hx -v\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.env = append(slices.Clone(r.env), "GIT_CONFIG_GLOBAL="+mine)
	if e, err := r.UserEditor(t.Context()); e != "hx -v" || err != nil {
		t.Errorf("the editor is %q, %v; want that of the user", e, err)
	}
}

func TestReadAroundKeepsShortLines(t *testing.T) {
	t.Parallel()
	r, dir := repo(t)
	gittest.Write(t, dir, "x", "\t  needle and more\n")
	hits, _ := search(t, r, "needle", 10)
	if want := []Hit{{Path: "x", Line: 1, Text: "\t  needle and more"}}; !reflect.DeepEqual(hits, want) {
		t.Errorf("got %+v, want %+v", hits, want)
	}
}
