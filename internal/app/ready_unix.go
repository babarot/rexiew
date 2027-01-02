//go:build unix

package app

import "github.com/babarot/rexiew/internal/xdg"

// ready is why rexiew does not run on this system, if it does not.
func ready(xdg.Env) error { return nil }
