package rex

import "context"

// shellKnowsDir is false, as PowerShell stays in the folder it began in, whatever
// its prompt says. An agent that was started after a cd would be taken for one of
// another worktree, and get comments nobody meant for it.
const shellKnowsDir = false

// look finds nothing out: Rex tells of the agent itself here, also of one that a
// script started. When it tells of a shell, the agent has ended.
func (c *Client) look(_ context.Context, shells []shell) ([]shell, error) { return shells, nil }
