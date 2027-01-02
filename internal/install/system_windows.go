package install

import (
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/xdg"
)

const programName = "rexiew.exe"

// Key is the key that opens rexiew, unless the user sets another. That of the
// other systems starts a recording of the screen here.
const Key = "alt+shift+r"

// rexHome is where Rex has the folder with its settings. It does not look at
// XDG_CONFIG_HOME here, as rexiew does for its own.
func rexHome(env xdg.Env) (string, error) {
	return xdg.ConfigHome(slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return xdg.SameName(name, "XDG_CONFIG_HOME")
	}))
}

// samePath tells whether two paths without links in them are of one file. PATH
// can have them in other letters than the folders have.
func samePath(a, b string) bool { return strings.EqualFold(a, b) }
