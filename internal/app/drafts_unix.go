//go:build unix

package app

import (
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/tui"
)

// drafts is nil: a signal tells of the end, and the comments are saved then.
func drafts(*comment.Store, *comment.Store) tui.Drafts { return nil }
