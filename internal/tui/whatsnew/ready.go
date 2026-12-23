package whatsnew

import (
	"context"

	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/release"
)

// Ready are release notes made ready to be laid out.
type Ready struct{ releases []readyRelease }

type readyRelease struct {
	release.Release
	doc *markdown.Doc
	// numbers are the pull requests of the blocks of doc, by their place in it.
	// A block that is the name of a group has none.
	numbers []release.Change
}

// Read makes notes ready. It takes a while for long ones, so it is not to be
// called where a screen is drawn.
func Read(ctx context.Context, n release.Notes) (*Ready, error) {
	r := &Ready{releases: make([]readyRelease, 0, len(n.Releases))}
	for _, one := range n.Releases {
		doc, err := markdown.ParseMessage(ctx, one.Markdown())
		if err != nil {
			return nil, err
		}
		var numbers []release.Change
		for _, g := range one.Groups {
			numbers = append(append(numbers, release.Change{}), g.Changes...)
		}
		r.releases = append(r.releases, readyRelease{one, doc, numbers})
	}
	return r, nil
}
