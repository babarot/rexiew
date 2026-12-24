package release

import (
	"path/filepath"
	"strings"

	"github.com/babarot/rexiew/internal/text"
)

// nixStore is where Nix has everything it installs.
const nixStore = "/nix/store/"

// cellar is in the path of everything Homebrew installs, under its prefix.
const cellar = "/Cellar/rexiew/"

// UpdateHint tells in a few words how to update the rexiew that runs from exe:
// with Nix when it is in its store, with Homebrew when it is in its cellar,
// else from the page of the releases. Call it when rexiew starts, as an update
// may remove the file later.
func UpdateHint(exe string) text.Line {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		real = exe
	}
	return hint(real)
}

func hint(real string) text.Line {
	if strings.HasPrefix(real, nixStore) {
		return text.Const("update with Nix")
	}
	if strings.Contains(real, cellar) {
		return text.Const("brew upgrade rexiew")
	}
	return text.Const("github.com/" + repository + "/releases")
}
