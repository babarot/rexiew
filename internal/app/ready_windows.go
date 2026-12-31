package app

import (
	"errors"

	"github.com/babarot/rexiew/internal/xdg"
)

// previewEnv names the environment variable that lets rexiew run on Windows.
const previewEnv = "REXIEW_WINDOWS_PREVIEW"

// ready is why rexiew does not run on this system, if it does not. It builds
// for Windows, so go install gives one, but it can still lose comments there.
func ready(env xdg.Env) error {
	if env.Get(previewEnv) == "1" {
		return nil
	}
	return errors.New("not ready for Windows yet, where it could lose comments; to try it all the same, set " + previewEnv + "=1")
}
