// rexiew reviews diffs in a Rex pane and sends the comments written on them
// to the coding agent beside it.
package main

import (
	"os"

	"github.com/babarot/rexiew/internal/app"
)

func main() {
	os.Exit(app.Run(os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
}
