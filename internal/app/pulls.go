package app

import (
	"context"
	"log/slog"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/tui/prpane"
	"github.com/babarot/rexiew/internal/watch"
)

// pulls reads the pull request of the branch, for the screen.
type pulls struct {
	*forge.Client
	*git.Repo
	refs *watch.Refs
}

func newPulls(environ []string, repo *git.Repo, hosts func() config.Forge, log *slog.Logger) *pulls {
	return &pulls{
		Client: forge.New(environ, log, repo.Root(), func() forge.Hosts { return forge.Hosts(hosts()) }),
		Repo:   repo,
		refs:   watch.NewRefs(func() []string { return append(repo.RefFiles(), repo.PushFiles()...) }),
	}
}

func (p *pulls) Changed(ctx context.Context) error { return p.refs.Next(ctx) }

// colorer finds the colors of the code in what is written on a forge.
func colorer(h *highlight.Highlighter) prpane.Colorer {
	return func(ctx context.Context, lang, code string) highlight.Lines {
		lines, _ := h.Code(ctx, lang, code) // without them it is still to be read
		return lines
	}
}
