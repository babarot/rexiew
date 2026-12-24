// rexiew shows the diff of a coding agent in Rex to review it, and sends the
// comments back to the agent.
package main

import (
	"os"

	"github.com/babarot/rexiew/internal/app"
)

func main() {
	os.Exit(app.Run(os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
}
