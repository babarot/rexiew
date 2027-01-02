//go:build unix

package app

const replyUsage = `Usage:
  rexiew reply <ID> <<'EOF'
  what you have to say
  EOF
  rexiew reply --file <path> <ID>

reply is for a coding agent. It saves the answer to a review comment that rexiew
sent, for the user to read beside the comment. ID is what the review names the
comment by, such as K7QM2XRA.2. The text comes from standard input: in an
argument, the shell would take out what is between backquotes. --file reads it
from a file instead, which is to be UTF-8.

It works in the pane that the review was sent to, and in the worktree that the
review names.
`

const howReply = "Give the text on standard input, as in: rexiew reply K7QM2XRA.2 <<'EOF'"
