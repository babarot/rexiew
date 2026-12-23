package rex

import (
	"context"

	"github.com/babarot/rexiew/internal/run"
)

// Split opens a pane at the right of this one, which runs a command for sh in
// dir and closes when that ends. The pane has the focus then.
//
// Rex can have opened it though the answer never came: an error that wraps
// context.DeadlineExceeded tells that this is not known.
func (c *Client) Split(ctx context.Context, dir, script string) error {
	args := []string{"split", "--split=right", "--cwd=" + dir}
	if c.self != "" { // else it is beside the pane with the focus
		args = append(args, "--block="+c.self)
	}
	cmd := c.cmd(args...)
	// What follows is no flag any more.
	cmd.Args = append(cmd.Args, "--", "/bin/sh", "-c", script)
	cmd.What = "rex split"
	cmd.Timeout = c.limits.call
	cmd.OwnGroup = true
	_, err := run.Output(ctx, cmd)
	return err
}
