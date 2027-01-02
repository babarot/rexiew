package app

import (
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/tui"
)

// drafts is the file of what is not saved yet. Windows ends the program without
// a word when its pane is closed.
func drafts(comments, sent *comment.Store) tui.Drafts { return comments.Drafts(sent) }
