package main

import (
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/app"
)

// Until rexiew keeps every comment on Windows, it must not start there unless
// it is asked to, whatever it is to do.
func TestNotReady(t *testing.T) {
	for _, args := range [][]string{nil, {"install"}, {"reply", "K7QM2XRA.2"}} {
		var out, errs strings.Builder
		if code := app.Run(args, nil, &out, &errs); code == 0 || !strings.Contains(errs.String(), "REXIEW_WINDOWS_PREVIEW=1") {
			t.Errorf("%q: exit %d, %q", args, code, errs.String())
		}
	}
	var out, errs strings.Builder
	if code := app.Run([]string{"-version"}, nil, &out, &errs); code != 0 {
		t.Errorf("-version: exit %d, %q", code, errs.String())
	}
}
