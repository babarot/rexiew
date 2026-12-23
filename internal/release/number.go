package release

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/babarot/rexiew/internal/text"
)

// Version is the number of a release. The zero value is no version: 0.0.0 is
// what a rexiew says that was built before the first release.
type Version struct{ major, minor, patch int }

// ParseVersion reads a version of three numbers, with or without a v before
// them. Any other form is an error, that of a pre-release too: nobody is to be
// sent to one.
func ParseVersion(s string) (Version, error) {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("%.40q is not a version", s)
	}
	var n [3]int
	for i, p := range parts {
		var err error
		if n[i], err = strconv.Atoi(p); err != nil || strings.Trim(p, "0123456789") != "" {
			return Version{}, fmt.Errorf("%.40q is not a version", s)
		}
	}
	return Version{n[0], n[1], n[2]}, nil
}

// IsZero reports whether v is no version.
func (v Version) IsZero() bool { return v == Version{} }

// Compare is negative when v is older than o, positive when it is newer, and 0
// when they are the same.
func (v Version) Compare(o Version) int {
	return cmp.Or(cmp.Compare(v.major, o.major), cmp.Compare(v.minor, o.minor), cmp.Compare(v.patch, o.patch))
}

// String is the version as its tag is called, v0.5.0.
func (v Version) String() string { return "v" + v.plain() }

// Line is String, for drawing it.
func (v Version) Line() text.Line { return text.Code(v.String()) }

// plain is the version as the files of the state directory have it, 0.5.0.
func (v Version) plain() string { return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch) }
