//go:build unix

package install

import "github.com/babarot/rexiew/internal/xdg"

const programName = "rexiew"

// Key is the key that opens rexiew, unless the user sets another.
const Key = "shift+cmd+r"

// rexHome is where Rex has the folder with its settings.
func rexHome(env xdg.Env) (string, error) { return xdg.ConfigHome(env) }

// samePath tells whether two paths without links in them are of one file.
func samePath(a, b string) bool { return a == b }
