package send

// replyCommand is how to reply. An agent can have any of three shells here, which
// have no way in common to write a text of several lines, and PowerShell can lose
// what is not ASCII in a pipe. So the text goes through a file.
const replyCommand = `rexiew reply --file <path> <reply ID>

Write the reply to that file first, as UTF-8, with your tool for editing files and not with the shell. ` +
	`Put the file in the folder for temporary files, not in the worktree, and use a new one for each reply.`
