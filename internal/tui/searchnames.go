package tui

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/babarot/rexiew/internal/match"
)

// namedFile is a file that was found by its name.
type namedFile struct {
	path string
	line int // that was written after the name, or 0
	// marks are the bytes of path with what was written.
	marks []int
}

// withLine is a name with a line after it, and maybe a column, as programs and
// agents write a place.
var withLine = regexp.MustCompile(`^(.+?):(\d*)(?::\d*)?$`)

// matchNames finds the files with words in their paths, the best first, and
// tells how many there are. Those of first come before names, which can have
// them as well: has tells which. It ends early with ctx.
//
// Words can end with the number of a line, unless a file is called that.
func matchNames(ctx context.Context, words string, first []string, has func(string) bool, names []string) ([]namedFile, int) {
	words = strings.TrimSpace(words)
	out, n := bestNames(ctx, words, first, has, names)
	m := withLine.FindStringSubmatch(words)
	if m == nil || n > 0 {
		return out, n
	}
	out, n = bestNames(ctx, m[1], first, has, names)
	line, _ := strconv.Atoi(m[2]) // one that is too large is the last line
	for i := range out {
		out[i].line = line
	}
	return out, n
}

func bestNames(ctx context.Context, words string, first []string, has func(string) bool, names []string) ([]namedFile, int) {
	type scored struct {
		path  string
		score int
	}
	var all []scored
	for i, list := range [][]string{first, names} {
		for j, path := range list {
			if j%1024 == 0 && ctx.Err() != nil {
				return nil, 0
			}
			if i == 1 && has(path) {
				continue
			}
			if s, ok := score(path, words); ok {
				all = append(all, scored{path, s})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b scored) int { return cmp.Compare(a.score, b.score) })
	out := make([]namedFile, min(len(all), namesMost))
	for i := range out {
		out[i] = namedFile{path: all[i].path, marks: marked(all[i].path, words)}
	}
	return out, len(all)
}

// score is how well words name a file, 0 being the best: at the start of its
// name, elsewhere in that, in its folders, or only letter by letter.
func score(path, words string) (int, bool) {
	if words == "" {
		return 0, true
	}
	base := strings.LastIndexByte(path, '/') + 1
	switch at := match.Index(path[base:], words); {
	case at == 0:
		return 0, true
	case at > 0:
		return 1, true
	case match.Index(path, words) >= 0:
		return 2, true
	}
	if at, ok := match.Letters(path, words); ok {
		return 3 + at[len(at)-1] - at[0], true
	}
	return 0, false
}

// marked are the bytes of path that score went by.
func marked(path, words string) []int {
	if words == "" {
		return nil
	}
	base := strings.LastIndexByte(path, '/') + 1
	at := match.Index(path[base:], words)
	if at >= 0 {
		at += base
	} else if at = match.Index(path, words); at < 0 {
		out, _ := match.Letters(path, words)
		return out
	}
	out := make([]int, len(words))
	for i := range out {
		out[i] = at + i
	}
	return out
}
