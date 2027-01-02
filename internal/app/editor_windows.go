package app

import "errors"

// errNoEditor is why no editor can be opened. The command of the user is written for
// sh, and with the quotes of sh the name of a file could be a command to another
// shell.
var errNoEditor = errors.New("rexiew cannot open an editor on Windows yet")
