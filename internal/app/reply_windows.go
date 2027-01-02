package app

const replyUsage = `Usage:
  rexiew reply --file <path> <ID>

reply is for a coding agent. It saves the answer to a review comment that rexiew
sent, for the user to read beside the comment. ID is what the review names the
comment by, such as K7QM2XRA.2. The text is in the file at path, as UTF-8.
Without --file it comes from standard input, in which PowerShell can lose what is
not ASCII.

It works in the pane that the review was sent to, and in the worktree that the
review names.
`

const howReply = "Write the text to a file as UTF-8 and give its path, as in: rexiew reply --file reply.md K7QM2XRA.2"
