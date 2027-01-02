//go:build unix

package rex

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/gittest"
)

func TestSplitPane(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	split := func(script, self string, limit time.Duration) (string, error) {
		t.Helper()
		gittest.Program(t, filepath.Join(dir, "rex"), fmt.Sprintf(script, dir))
		c, err := New([]string{"PATH=/usr/bin:/bin", "REX_BIN_DIR=" + dir, "REX_SESSION=s1", "REX_BLOCK=" + self}, slog.New(slog.DiscardHandler), nil)
		if err != nil {
			t.Fatal(err)
		}
		c.limits.call = limit
		err = c.Split(t.Context(), "/r/-a b", "vi +3 '--focus=false\n$(x)'")
		got, _ := os.ReadFile(filepath.Join(dir, "args"))
		return string(got), err
	}
	const tell = "#!/bin/sh\nfor a; do printf '[%%s]' \"$a\"; done > '%s/args'\n"
	const command = "[--][/bin/sh][-c][vi +3 '--focus=false\n$(x)']"
	if got, err := split(tell, "b1", time.Minute); got != "[split][--split=right][--cwd=/r/-a b][--block=b1][--autostart=false][--session=b1]"+command || err != nil {
		t.Errorf("rex was run with %q, %v", got, err)
	}
	if got, err := split(tell, "", time.Minute); got != "[split][--split=right][--cwd=/r/-a b][--autostart=false][--session=s1]"+command || err != nil {
		t.Errorf("without a block rex was run with %q, %v", got, err)
	}
	if _, err := split("#!/bin/sh\necho 'Error: no room' >&2; exit 1 # %s\n", "b1", time.Minute); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a split that failed gives %v", err)
	}
	if _, err := split("#!/bin/sh\nexec sleep 60 # %s\n", "b1", 50*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a split without an answer gives %v", err)
	}
}
