//go:build unix

package send

// replyCommand is how to reply. The end of the text is quoted, so that the shell
// leaves what is in it alone.
const replyCommand = `rexiew reply <reply ID> <<'EOF'
your reply
EOF`
